import os
import json
import io
import threading
import urllib.error
import urllib.request
import unittest
from unittest.mock import patch
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from app.main import (
    AIServiceError,
    FINAL_STAGE,
    Handler,
    INTERPRET_STAGE,
    evaluate_products,
    interpret,
    llm_json,
)


class InterpretTests(unittest.TestCase):
    def test_existing_interpreter_stage_accepts_injected_llm_and_preserves_contract(self):
        request = {
            "contract_version": "1.0",
            "operation": "interpret_request",
            "request_id": "test-request",
            "context": {
                "user_message": "Find a laptop under €1,000",
                "current_intent": None,
                "conversation": [],
                "supported_capabilities": {"product_search": True},
            },
        }

        def fake_extract(context):
            return INTERPRET_STAGE.Turn.model_validate({
                "mode": "search",
                "language": "en",
                "new_request": True,
                "category": "laptop",
                "budget": {"max_total_amount_minor": 100000, "currency": "EUR"},
                "message": "I found your laptop criteria.",
            })

        result = INTERPRET_STAGE.interpret_request(request, extract=fake_extract)
        self.assertEqual(result["status"], "ready_to_search")
        self.assertEqual(result["intent_proposal"]["budget"]["max_total_amount_minor"], 100000)
        self.assertEqual(result["request_id"], "test-request")

    @patch("app.main.llm_json")
    def test_http_interpreter_adapter_preserves_structured_intent(self, provider):
        provider.return_value = {
            "mode": "search",
            "language": "en",
            "new_request": True,
            "category": "laptop",
            "budget": {"max_total_amount_minor": 120000, "currency": "EUR"},
            "constraints": [{"attribute": "ram_gb", "operator": "greater_than_or_equal", "value": 32}],
            "message": "I found your laptop criteria.",
        }
        result = interpret({
            "request_id": "req-1",
            "user_message": "Find a laptop with 32 GB RAM under €1,200",
            "current_intent": None,
            "conversation": [],
            "supported_capabilities": ["product_search"],
        })
        self.assertEqual(result["status"], "ready_to_search")
        self.assertEqual(result["intent_proposal"]["max_price_cents"], 120000)
        self.assertEqual(result["ai_intent"]["hard_constraints"][0]["attribute"], "ram_gb")
        provider.assert_called_once()

    def test_missing_model_configuration_is_explicit(self):
        with patch.dict(os.environ, {"LLM_MODEL": ""}):
            with self.assertRaisesRegex(AIServiceError, "LLM_MODEL"):
                llm_json("prompt", {})

    @patch("app.main.urllib.request.urlopen", side_effect=TimeoutError)
    def test_provider_timeout_is_explicit(self, _urlopen):
        with patch.dict(os.environ, {"LLM_MODEL": "test-model"}):
            with self.assertRaisesRegex(AIServiceError, "timed out"):
                llm_json("prompt", {})

    @patch("app.main.urllib.request.urlopen")
    def test_provider_rate_limit_is_explicit(self, urlopen):
        urlopen.side_effect = urllib.error.HTTPError("https://provider.test", 429, "limited", {}, None)
        with patch.dict(os.environ, {"LLM_MODEL": "test-model"}):
            with self.assertRaisesRegex(AIServiceError, "rate limit"):
                llm_json("prompt", {})

    @patch("app.main.urllib.request.urlopen")
    def test_provider_request_uses_configured_model_and_backend_secret(self, urlopen):
        urlopen.return_value = io.BytesIO(
            b'{"choices":[{"message":{"content":"{\\"ok\\":true}"}}]}'
        )
        with patch.dict(os.environ, {
            "LLM_MODEL": "configured-model",
            "LLM_API_KEY": "test-secret",
            "LLM_API_URL": "https://provider.test/v1",
        }):
            result = llm_json("test prompt", {"value": "test"})
        self.assertEqual(result, {"ok": True})
        request = urlopen.call_args.args[0]
        self.assertEqual(request.get_header("Authorization"), "Bearer test-secret")
        self.assertIn(b'"model": "configured-model"', request.data)

    def test_http_endpoint_returns_503_when_model_is_unconfigured(self):
        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        worker = threading.Thread(target=server.serve_forever)
        worker.start()
        try:
            request = urllib.request.Request(
                f"http://127.0.0.1:{server.server_port}/api/v1/interpret",
                data=json.dumps({"user_message": "Find a laptop"}).encode(),
                headers={"Content-Type": "application/json"},
                method="POST",
            )
            with patch.dict(os.environ, {"LLM_MODEL": ""}):
                with self.assertRaises(urllib.error.HTTPError) as response:
                    urllib.request.urlopen(request, timeout=2)
            self.assertEqual(response.exception.code, 503)
            self.assertIn("LLM_MODEL", response.exception.read().decode())
        finally:
            server.shutdown()
            server.server_close()
            worker.join(timeout=2)

    def test_http_workflow_calls_both_existing_stages_through_mock_provider(self):
        provider_results = [
            {
                "mode": "search",
                "language": "en",
                "new_request": True,
                "message": "What product are you looking for?",
            },
            {
                "recommendations": [{
                    "product_id": "catalog-1",
                    "score": 90,
                    "reason": "Matches the supplied criteria.",
                    "pros": ["Within budget"],
                    "cons": [],
                }],
                "assistant_message": "This is the best safe match.",
            },
        ]

        class MockProviderHandler(BaseHTTPRequestHandler):
            def do_POST(self):
                self.rfile.read(int(self.headers["Content-Length"]))
                result = provider_results.pop(0)
                response = json.dumps({
                    "choices": [{"message": {"content": json.dumps(result)}}],
                }).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(response)))
                self.end_headers()
                self.wfile.write(response)

            def log_message(self, _format, *_args):
                pass

        provider = ThreadingHTTPServer(("127.0.0.1", 0), MockProviderHandler)
        service = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        provider_thread = threading.Thread(target=provider.serve_forever)
        service_thread = threading.Thread(target=service.serve_forever)
        provider_thread.start()
        service_thread.start()
        try:
            with patch.dict(os.environ, {
                "LLM_MODEL": "mock-model",
                "LLM_API_KEY": "mock-key",
                "LLM_API_URL": f"http://127.0.0.1:{provider.server_port}/v1",
            }):
                interpret_request = urllib.request.Request(
                    f"http://127.0.0.1:{service.server_port}/api/v1/interpret",
                    data=json.dumps({
                        "contract_version": "1.0",
                        "operation": "interpret_request",
                        "request_id": "req-5",
                        "locale": "en",
                        "user_message": "Find something useful",
                        "conversation": [],
                        "current_intent": None,
                        "supported_capabilities": ["product_search"],
                    }).encode(),
                    headers={"Content-Type": "application/json"},
                    method="POST",
                )
                with urllib.request.urlopen(interpret_request, timeout=3) as response:
                    interpretation = json.load(response)
                self.assertEqual(interpretation["status"], "needs_clarification")
                self.assertIsNone(interpretation["ai_intent"].get("category"))

                evaluation_request = urllib.request.Request(
                    f"http://127.0.0.1:{service.server_port}/api/v1/evaluate-products",
                    data=json.dumps({
                        "contract_version": "1.0",
                        "operation": "evaluate_products",
                        "request_id": "req-6",
                        "intent": {
                            "category": "headphones",
                            "ai_intent": {
                                "category": "headphones",
                                "budget": {"max_total_amount_minor": 18000, "currency": "EUR"},
                                "hard_constraints": [],
                                "preferred_brands": [],
                                "excluded_brands": [],
                            },
                        },
                        "products": [{
                            "id": "catalog-1",
                            "name": "Headphones",
                            "brand": "Example",
                            "category": "headphones",
                            "merchant": "Example Store",
                            "price_cents": 16000,
                            "currency": "EUR",
                            "availability": "in_stock",
                            "specs": {},
                        }],
                        "policy": {
                            "currency": "EUR",
                            "max_purchase_cents": 50000,
                            "approval_required_above_cents": 20000,
                            "automatic_purchases_enabled": False,
                        },
                    }).encode(),
                    headers={"Content-Type": "application/json"},
                    method="POST",
                )
                with urllib.request.urlopen(evaluation_request, timeout=3) as response:
                    evaluation = json.load(response)
                self.assertEqual(evaluation["best_match_product_id"], "catalog-1")
                self.assertTrue(evaluation["recommendations"][0]["purchasable"])
                self.assertEqual(evaluation["final_status"], "ready_for_checkout")
            self.assertEqual(provider_results, [])
        finally:
            service.shutdown()
            provider.shutdown()
            service.server_close()
            provider.server_close()
            service_thread.join(timeout=2)
            provider_thread.join(timeout=2)


class FinalStageTests(unittest.TestCase):
    def test_final_stage_rejects_products_that_fail_backend_constraints(self):
        result = FINAL_STAGE.build_user_output(
            {
                "request_id": "req-2",
                "recommendations": [{
                    "product_id": "laptop-1",
                    "rank": 1,
                    "score": 95,
                    "pros": ["Good value"],
                    "cons": [],
                    "explanation": "A suitable laptop.",
                }],
                "assistant_message": "I evaluated the supplied laptop.",
            },
            {
                "category": "laptop",
                "budget": {"max_total_amount_minor": 120000, "currency": "EUR"},
                "hard_constraints": [{
                    "attribute": "ram_gb",
                    "operator": "greater_than_or_equal",
                    "value": 32,
                }],
                "preferred_brands": [],
                "excluded_brands": [],
            },
            [{
                "product_id": "laptop-1",
                "name": "Laptop",
                "brand": "Example",
                "category": "laptop",
                "merchant": "Example Store",
                "price_minor": 90000,
                "currency": "EUR",
                "availability": "in_stock",
                "specifications": {},
            }],
            {
                "max_single_purchase_minor": 150000,
                "require_human_approval_above_minor": 50000,
                "allowed_categories": ["laptop"],
                "blocked_merchants": [],
            },
        )
        self.assertEqual(result["status"], "no_purchasable_match")
        self.assertIn("Missing required attribute 'ram_gb'.", result["rejected_products_report"][0]["reasons"])

    @patch("app.main.llm_json")
    def test_evaluation_returns_only_valid_ids_and_final_stage_metadata(self, provider):
        provider.return_value = {
            "recommendations": [{
                "product_id": "catalog-1",
                "score": 90,
                "reason": "Matches the supplied request.",
                "pros": ["Within the user's budget"],
                "cons": [],
            }],
            "assistant_message": "This is the strongest match.",
        }
        result = evaluate_products({
            "request_id": "req-3",
            "intent": {
                "category": "headphones",
                "max_price_cents": 18000,
                "currency": "EUR",
                "ai_intent": {
                    "category": "headphones",
                    "budget": {"max_total_amount_minor": 18000, "currency": "EUR"},
                    "hard_constraints": [],
                    "preferred_brands": [],
                    "excluded_brands": [],
                },
            },
            "products": [{
                "id": "catalog-1",
                "name": "Headphones",
                "brand": "Example",
                "category": "headphones",
                "merchant": "Example Store",
                "price_cents": 16000,
                "currency": "EUR",
                "availability": "in_stock",
                "specs": {},
            }],
            "policy": {
                "max_purchase_cents": 50000,
                "approval_required_above_cents": 20000,
                "currency": "EUR",
                "automatic_purchases_enabled": False,
            },
        })
        self.assertEqual(result["final_status"], "ready_for_checkout")
        self.assertEqual(result["best_match_product_id"], "catalog-1")
        self.assertTrue(result["recommendations"][0]["purchasable"])
        self.assertEqual(result["recommendations"][0]["product_id"], "catalog-1")

    @patch("app.main.llm_json")
    def test_evaluation_rejects_an_invented_product_id(self, provider):
        provider.return_value = {
            "recommendations": [{
                "product_id": "not-in-catalog",
                "score": 90,
                "reason": "Invented match",
                "pros": [],
                "cons": [],
            }],
            "assistant_message": "Done.",
        }
        payload = {
            "request_id": "req-4",
            "intent": {"category": "headphones"},
            "products": [{"id": "catalog-1", "price_cents": 10000, "currency": "EUR"}],
            "policy": {
                "currency": "EUR",
                "max_purchase_cents": 50000,
                "approval_required_above_cents": 20000,
                "automatic_purchases_enabled": False,
            },
        }
        with self.assertRaisesRegex(AIServiceError, "unknown or duplicate"):
            evaluate_products(payload)


if __name__ == "__main__":
    unittest.main()
