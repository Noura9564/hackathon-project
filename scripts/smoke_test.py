#!/usr/bin/env python3
"""Standard-library smoke test for the GhostWalllet Go API."""

from __future__ import annotations

import json
import os
import sys
import urllib.error
import urllib.request

BASE = os.environ.get("GHOSTWALLLET_API", "http://127.0.0.1:8080").rstrip("/")


def request(method: str, path: str, payload: dict | None = None):
    body = None if payload is None else json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(
        BASE + path,
        data=body,
        method=method,
        headers={"Content-Type": "application/json"} if body is not None else {},
    )
    try:
        with urllib.request.urlopen(req, timeout=8) as response:
            raw = response.read()
            return response.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as error:
        raw = error.read()
        try:
            data = json.loads(raw) if raw else None
        except json.JSONDecodeError:
            data = raw.decode("utf-8", "replace")
        return error.code, data


def check(condition: bool, message: str) -> None:
    if not condition:
        raise AssertionError(message)
    print(f"[OK] {message}")


def main() -> int:
    status, health = request("GET", "/api/v1/health")
    check(status == 200 and health.get("status") == "ok", "Go API health endpoint")

    status, policy = request("GET", "/api/v1/policies")
    check(status == 200 and policy.get("max_purchase_cents") == 50000 and policy.get("approval_required_above_cents") == 20000 and policy.get("automatic_purchases_enabled") is False, "demo spending policy is available and unattended payments are disabled")

    status, catalog = request("GET", "/api/v1/products")
    products = catalog.get("products", []) if isinstance(catalog, dict) else []
    check(status == 200 and len(products) >= 10, "seeded demo catalog is available")

    status, clarification = request("POST", "/api/v1/intents", {"message": "Find something useful"})
    check(status == 201 and clarification.get("intent", {}).get("status") == "needs_clarification" and not clarification.get("products"), "ambiguous requests ask for clarification instead of showing unrelated products")

    status, result = request("POST", "/api/v1/intents", {"message": "Find wireless headphones"})
    check(status == 201 and result.get("intent", {}).get("category") == "headphones", "create shopping intent")
    intent_id = result["intent"]["id"]
    check(len(result.get("products", [])) > 0, "intent returns matching products")

    status, refined = request("POST", f"/api/v1/intents/{intent_id}/messages", {"message": "Prefer Sony"})
    check(status == 200 and refined.get("intent", {}).get("brand", "").lower() == "sony", "refine existing intent")
    check(bool(refined.get("products")) and refined["products"][0].get("brand", "").lower() == "sony", "brand preference influences recommendation ranking while retaining alternatives")

    product = products[0]
    status, unsupported_auto_watch = request("POST", "/api/v1/price-watches", {
        "product_id": product["id"],
        "target_price_cents": product["price_cents"],
        "action": "auto_purchase",
    })
    check(status == 400, "unattended auto-purchase watch action is disabled")

    status, watch = request("POST", "/api/v1/price-watches", {
        "product_id": product["id"],
        "target_price_cents": product["price_cents"],
        "action": "notify",
    })
    check(status == 201 and watch.get("price_watch", {}).get("status") == "triggered", "price target can trigger an in-app alert")

    status, notes = request("GET", "/api/v1/notifications")
    notifications = notes.get("notifications", []) if isinstance(notes, dict) else []
    check(status == 200 and len(notifications) > 0, "notification is persisted")
    note_id = notifications[0]["id"]
    status, _ = request("POST", f"/api/v1/notifications/{note_id}/read", {})
    check(status == 204, "notification can be marked as read")
    status, notes_after_read = request("GET", "/api/v1/notifications")
    note_after_read = next((item for item in notes_after_read["notifications"] if item["id"] == note_id), None)
    check(status == 200 and note_after_read is not None and note_after_read["read"], "read state is persisted")

    status, budget_intent = request("POST", "/api/v1/intents", {"message": "Find headphones under €200"})
    check(status == 201, "create a budget-constrained intent")
    expensive_headphone = next((p for p in products if p["category"] == "headphones" and p["price_cents"] > 20000), None)
    check(expensive_headphone is not None, "catalog contains an out-of-budget headphone")
    status, _ = request("POST", "/api/v1/purchases", {
        "product_id": expensive_headphone["id"],
        "intent_id": budget_intent["intent"]["id"],
    })
    check(status == 403, "purchase cannot bypass the shopping intent budget")

    approval_product = next((p for p in products if p["category"] == "headphones" and p["brand"].lower() == "sony" and 20000 < p["price_cents"] <= 50000), None)
    check(approval_product is not None, "catalog contains an intent-compatible item for approval-flow testing")
    status, purchase = request("POST", "/api/v1/purchases", {"product_id": approval_product["id"], "intent_id": intent_id})
    check(status == 202 and purchase.get("purchase", {}).get("status") == "awaiting_approval", "purchase above €200 is held for approval")

    over_limit = next((p for p in products if p["price_cents"] > 50000), None)
    check(over_limit is not None, "catalog contains an item above the policy cap")
    status, rejected = request("POST", "/api/v1/purchases", {"product_id": over_limit["id"]})
    check(status == 403 and "exceeds" in rejected.get("error", ""), "purchase above €500 is rejected")

    print("\nSmoke test passed. Stripe checkout itself still needs your test key and webhook secret.")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (AssertionError, KeyError, TypeError, urllib.error.URLError) as exc:
        print(f"[FAIL] {exc}", file=sys.stderr)
        raise SystemExit(1)
