"""GhostWallet AI contract service.

This is a deterministic contract-compatible stub so the rest of the MVP can run
without an LLM API key. Replace the functions in this module with the team's
provider/model calls; keep the HTTP request and response schemas unchanged.
"""

from __future__ import annotations

import json
import os
import re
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


def interpret(payload: dict[str, Any]) -> dict[str, Any]:
    message = str(payload.get("user_message", "")).strip()
    text = message.lower()
    normalized_text = text.replace("-", " ")
    current = payload.get("current_intent") or {}
    category = next((name for name, aliases in CATEGORIES.items() if any(alias in text for alias in aliases)), current.get("category", ""))

    budget_cents = current.get("max_price_cents", 0) or 0
    budget_match = re.search(
        r"(?:under|below|less than|max(?:imum)?|budget(?: of)?|€|eur\s*)\s*€?\s*(\d{2,5})(?:[,.](\d{1,2}))?",
        message,
        flags=re.IGNORECASE,
    )
    if budget_match:
        whole = int(budget_match.group(1))
        decimals = (budget_match.group(2) or "00").ljust(2, "0")[:2]
        budget_cents = whole * 100 + int(decimals)

    requirements = list(current.get("requirements") or [])
    for requirement in REQUIREMENTS:
        if requirement in normalized_text and requirement not in requirements:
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
        else "I translated your request into product filters. Here are the closest matches in the demo catalog."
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
            if str(requirement).lower() in searchable:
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
    server_version = "GhostWalletAI/0.1"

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
            self._send(200, {"status": "ok", "service": "ghostwallet-ai", "mode": "deterministic_stub"})
        else:
            self._send(404, {"error": "not found"})

    def do_POST(self) -> None:
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if length <= 0 or length > 1_048_576:
                self._send(400, {"error": "invalid request body size"})
                return
            payload = json.loads(self.rfile.read(length))
            if self.path == "/api/v1/interpret":
                self._send(200, interpret(payload))
            elif self.path == "/api/v1/evaluate-products":
                self._send(200, evaluate_products(payload))
            else:
                self._send(404, {"error": "not found"})
        except (json.JSONDecodeError, TypeError, ValueError) as exc:
            self._send(400, {"error": f"invalid request: {exc}"})

    def log_message(self, fmt: str, *args: Any) -> None:
        print(f"[AI] {self.address_string()} - {fmt % args}")


def main() -> None:
    port = int(os.getenv("PORT", "8000"))
    server = ThreadingHTTPServer(("0.0.0.0", port), Handler)
    print(f"GhostWallet AI contract service listening on http://localhost:{port}")
    print("NOTE: deterministic stub active; replace with the team's LLM implementation.")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
