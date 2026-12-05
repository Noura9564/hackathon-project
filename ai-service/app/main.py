"""GhostWalllet AI contract service.

This is a deterministic contract-compatible stub so the rest of the MVP can run
without an LLM API key. Replace the functions in this module with the team's
provider/model calls; keep the HTTP request and response schemas unchanged.
"""

from __future__ import annotations

import json
import os
import re
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any

CATEGORIES = {
    "headphones": ("headphones", "headphone", "earbuds", "earphones"),
    "laptops": ("laptops", "laptop", "notebook", "computer"),
    "robot vacuums": ("robot vacuum", "robot vacuums", "vacuum robot", "roborock"),
    "smartwatches": ("smartwatch", "smart watch", "watch"),
    "computer accessories": ("mouse", "keyboard", "computer accessory", "accessories"),
    "coffee machines": ("coffee machine", "espresso machine", "coffee maker", "espresso"),
}
REQUIREMENTS = (
    "noise cancelling", "wireless", "over-ear", "portable", "programming",
    "oled", "pet hair", "self emptying", "ergonomic", "automatic", "bluetooth",
)
BRANDS = ("sony", "bose", "apple", "jbl", "lenovo", "asus", "samsung", "logitech", "roborock", "irobot")
STOP_WORDS = {
    "find", "under", "below", "less", "than", "with", "that", "this", "for", "and",
    "the", "from", "please", "want", "need", "buy", "looking", "show", "price", "budget",
}


def llm_json(system_prompt: str, payload: dict[str, Any]) -> dict[str, Any] | None:
    api_key = os.getenv("LLM_API_KEY", "").strip()
    model = os.getenv("LLM_MODEL", "").strip()
    base_url = os.getenv("LLM_API_URL", "https://api.openai.com/v1").rstrip("/")
    if not api_key or not model:
        return None
    body = json.dumps({
        "model": model,
        "temperature": 0,
        "response_format": {"type": "json_object"},
        "messages": [
            {"role": "system", "content": system_prompt},
            {"role": "user", "content": json.dumps(payload)},
        ],
    }).encode("utf-8")
    request = urllib.request.Request(
        base_url + "/chat/completions",
        data=body,
        headers={"Authorization": "Bearer " + api_key, "Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=12) as response:
            envelope = json.loads(response.read().decode("utf-8"))
        content = envelope["choices"][0]["message"]["content"]
        parsed = json.loads(content)
        return parsed if isinstance(parsed, dict) else None
    except Exception as exc:
        print(f"[AI] LLM provider failed: {exc}")
        return None


def parse_eur_cents(raw: str) -> int:
    """Parse common EUR formats: 1.000, 1,000, 200,50 and 1,000.50."""
    value = raw.strip().replace(" ", "")
    if not value:
        return 0
    last_comma = value.rfind(",")
    last_dot = value.rfind(".")
    decimal_separator = ""
    if last_comma >= 0 and last_dot >= 0:
        decimal_separator = "," if last_comma > last_dot else "."
    elif last_comma >= 0 or last_dot >= 0:
        index = last_comma if last_comma >= 0 else last_dot
        separator = "," if last_comma >= 0 else "."
        trailing = len(value) - index - 1
        if trailing in (1, 2):
            decimal_separator = separator
    normalized = []
    decimal_seen = False
    for character in value:
        if character in ",.":
            if character == decimal_separator and not decimal_seen:
                normalized.append(".")
                decimal_seen = True
            continue
        if not character.isdigit():
            return 0
        normalized.append(character)
    amount = "".join(normalized)
    try:
        whole, separator, fraction = amount.partition(".")
        if not whole:
            return 0
        if len(fraction) > 2:
            return 0
        return int(whole) * 100 + int(fraction.ljust(2, "0") or "0")
    except ValueError:
        return 0


def interpret(payload: dict[str, Any]) -> dict[str, Any]:
    llm_result = llm_json(
        "You interpret shopping requests. Return only a JSON object matching this shape: "
        '{"status":"ready_to_search|needs_clarification|ready_to_monitor|no_action",'
        '"intent_proposal":{"category":"","keywords":[],"requirements":[],"brand":"","max_price_cents":0,"currency":"EUR"},'
        '"assistant_message":""}. Never invent products, prices, IDs, merchants, links, availability, or specifications.',
        payload,
    )
    if llm_result:
        proposal = llm_result.get("intent_proposal")
        status = llm_result.get("status")
        assistant = llm_result.get("assistant_message")
        if isinstance(proposal, dict) and status in {"ready_to_search", "needs_clarification", "ready_to_monitor", "no_action"} and isinstance(assistant, str):
            proposal.setdefault("category", "")
            proposal.setdefault("keywords", [])
            proposal.setdefault("requirements", [])
            proposal.setdefault("brand", "")
            proposal.setdefault("max_price_cents", 0)
            proposal.setdefault("currency", "EUR")
            if proposal["currency"] != "EUR" or not isinstance(proposal["max_price_cents"], int) or proposal["max_price_cents"] < 0:
                llm_result = None
            else:
                llm_result["engine"] = "openai_compatible"
                return llm_result
    message = str(payload.get("user_message", "")).strip()
    text = message.lower()
    normalized_text = text.replace("-", " ")
    current = payload.get("current_intent") or {}
    category = next((name for name, aliases in CATEGORIES.items() if any(alias in text for alias in aliases)), current.get("category", ""))

    budget_cents = current.get("max_price_cents", 0) or 0
    budget_match = re.search(
        r"(?:under|below|less than|no more than|not more than|at most|up to|max(?:imum)?|budget(?:\s+(?:of|to|at))?|€|eur)\s*€?\s*([\d.,]+)",
        message,
        flags=re.IGNORECASE,
    )
    if budget_match:
        budget_cents = parse_eur_cents(budget_match.group(1))

    requirements = list(current.get("requirements") or [])
    for requirement in REQUIREMENTS:
        if requirement.replace("-", " ") in normalized_text and requirement not in requirements:
            requirements.append(requirement)

    brand = current.get("brand", "")
    for known_brand in BRANDS:
        if known_brand in text:
            brand = known_brand.title()
            break

    keywords = list(current.get("keywords") or [])
    for word in re.findall(r"[a-zA-Z0-9-]{4,}", text):
        if word not in STOP_WORDS and word not in keywords and word not in {"headphones", "laptop", "robot", "vacuum", "smartwatch"}:
            keywords.append(word)

    ready = bool(category)
    assistant_message = (
        "I understood your requirements and refreshed the matching products."
        if payload.get("current_intent")
        else "I translated your request into product filters."
    )
    if not ready:
        assistant_message = "Which product category are you shopping for? Try headphones, laptops, robot vacuums, smartwatches or coffee machines."

    return {
        "engine": "deterministic_stub",
        "status": "ready_to_search" if ready else "needs_clarification",
        "intent_proposal": {
            "category": category,
            "keywords": keywords,
            "requirements": requirements,
            "brand": brand,
            "max_price_cents": budget_cents,
            "currency": "EUR",
        },
        "search_plan": {
            "category": category,
            "max_price_cents": budget_cents,
            "brand": brand,
            "requirements": requirements,
        },
        "monitoring_plan": {"conditions": [], "action": "notify"},
        "assistant_message": assistant_message,
    }


def evaluate_products(payload: dict[str, Any]) -> dict[str, Any]:
    llm_result = llm_json(
        "Rank only the supplied products. Return only JSON with recommendations containing product_id, score, reason, pros, cons "
        "and best_match_product_id. Never add product IDs or facts. Use only fields and IDs supplied in the request.",
        payload,
    )
    if llm_result:
        allowed = {str(product.get("id")) for product in payload.get("products") or []}
        recommendations = llm_result.get("recommendations")
        if isinstance(recommendations, list):
            valid = []
            for item in recommendations:
                if not isinstance(item, dict) or str(item.get("product_id")) not in allowed:
                    continue
                try:
                    score = max(0, min(100, int(item.get("score", 0))))
                except (TypeError, ValueError):
                    continue
                item["score"] = score
                item.setdefault("reason", "")
                item.setdefault("pros", [])
                item.setdefault("cons", [])
                valid.append(item)
            if valid:
                valid.sort(key=lambda item: item["score"], reverse=True)
                llm_result["recommendations"] = valid
                llm_result.setdefault("best_match_product_id", valid[0]["product_id"])
                llm_result.setdefault("assistant_message", "Products ranked against your supplied requirements.")
                llm_result["engine"] = "openai_compatible"
                return llm_result
    intent = payload.get("intent") or {}
    recommendations: list[dict[str, Any]] = []
    for product in payload.get("products") or []:
        score = 50
        pros: list[str] = []
        cons: list[str] = []
        if intent.get("category") and product.get("category", "").lower() == intent["category"].lower():
            score += 25
            pros.append("Matches the requested category")
        if intent.get("brand") and product.get("brand", "").lower() == intent["brand"].lower():
            score += 15
            pros.append("Matches your preferred brand")
        max_price = int(intent.get("max_price_cents") or 0)
        price = int(product.get("price_cents") or 0)
        if max_price:
            if price <= max_price:
                score += 10
                pros.append("Within your stated budget")
            else:
                score -= 30
                cons.append("Above your stated budget")
        searchable = " ".join([
            str(product.get("name", "")), str(product.get("description", "")),
            " ".join(product.get("tags") or []),
        ]).lower().replace("-", " ")
        for requirement in intent.get("requirements") or []:
            normalized_requirement = str(requirement).lower().replace("-", " ")
            if normalized_requirement in searchable:
                score += 4
                pros.append(f"Matches: {requirement}")
            else:
                cons.append(f"No clear evidence for: {requirement}")
        score = max(0, min(100, score))
        reason = "Strong match for your requirements" if score >= 85 else (
            "Good match with a few trade-offs" if score >= 65 else "Possible alternative — review the details"
        )
        recommendations.append({
            "product_id": product.get("id"), "score": score, "reason": reason,
            "pros": pros, "cons": cons,
            "hard_constraint_results": {"budget": "pass" if not max_price or price <= max_price else "fail"},
        })
    recommendations.sort(key=lambda item: item["score"], reverse=True)
    return {
        "engine": "deterministic_stub",
        "recommendations": recommendations,
        "best_match_product_id": recommendations[0]["product_id"] if recommendations else "",
        "assistant_message": "Products ranked against your stated requirements.",
    }


class Handler(BaseHTTPRequestHandler):
    server_version = "GhostWallletAI/0.1"

    def _send(self, status: int, data: dict[str, Any]) -> None:
        raw = json.dumps(data).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.send_header("Access-Control-Allow-Origin", "http://localhost:4200")
        self.send_header("Access-Control-Allow-Headers", "Content-Type")
        self.send_header("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
        self.end_headers()
        self.wfile.write(raw)

    def do_OPTIONS(self) -> None:
        self._send(204, {})

    def do_GET(self) -> None:
        if self.path == "/health":
            self._send(200, {"status": "ok", "service": "ghostwalllet-ai", "mode": "deterministic_stub"})
        else:
            self._send(404, {"error": "not found"})

    def do_POST(self) -> None:
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if length <= 0 or length > 1_048_576:
                self._send(400, {"error": "invalid request body size"})
                return
            payload = json.loads(self.rfile.read(length))
            if not isinstance(payload, dict):
                self._send(400, {"error": "request body must be a JSON object"})
                return
            if self.path == "/api/v1/interpret":
                if payload.get("operation") not in (None, "interpret_request"):
                    self._send(400, {"error": "invalid operation for interpret endpoint"})
                    return
                self._send(200, interpret(payload))
            elif self.path == "/api/v1/evaluate-products":
                if payload.get("operation") not in (None, "evaluate_products"):
                    self._send(400, {"error": "invalid operation for evaluate endpoint"})
                    return
                self._send(200, evaluate_products(payload))
            else:
                self._send(404, {"error": "not found"})
        except (json.JSONDecodeError, TypeError, ValueError) as exc:
            self._send(400, {"error": f"invalid request: {exc}"})

    def log_message(self, fmt: str, *args: Any) -> None:
        print(f"[AI] {self.address_string()} - {fmt % args}")


def load_dotenv() -> None:
    """Load simple KEY=VALUE entries from ai-service/.env without overriding shell values."""
    try:
        with open(".env", "r", encoding="utf-8") as env_file:
            lines = env_file.read().splitlines()
    except FileNotFoundError:
        return
    for raw_line in lines:
        line = raw_line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        key = key.strip()
        value = value.strip().strip("\"'")
        if key and key.replace("_", "").isalnum():
            os.environ.setdefault(key, value)


def main() -> None:
    load_dotenv()
    port = int(os.getenv("PORT", "8000"))
    server = ThreadingHTTPServer(("127.0.0.1", port), Handler)
    print(f"GhostWalllet AI contract service listening on http://127.0.0.1:{port}")
    print("NOTE: deterministic stub active; replace with the team's LLM implementation.")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
