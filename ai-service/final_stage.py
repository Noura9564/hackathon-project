import json


# =========================================================
# 1. INPUT DATA (aligned with friend's interpret_request)
# =========================================================

INTENT = {
    "category": "laptop",
    "use_case": "backend development",
    "budget": {"max_total_amount_minor": 120000, "currency": "EUR"},
    "hard_constraints": [
        {"attribute": "ram_gb", "operator": "greater_than_or_equal", "value": 32},
        {"attribute": "total_price_minor", "operator": "less_than", "value": 120000},
        {"attribute": "brand", "operator": "in", "value": ["Lenovo", "Dell"]},
    ],
    "preferences": [
        {"attribute": "battery_life", "priority": "high"}
    ],
    "preferred_brands": [],
    "excluded_brands": [],
}

WALLET_POLICY = {
    "max_single_purchase_minor": 150000,           # Max €1,500.00
    "require_human_approval_above_minor": 50000,   # Ask user confirmation above €500.00
    "allowed_categories": ["laptop", "electronics"],
    "blocked_merchants": ["UntrustedStore"],
}

PRODUCTS = [
    {
        "product_id": "prod_001",
        "name": "Lenovo ThinkPad T14s Gen 5",
        "brand": "Lenovo",
        "category": "laptop",
        "merchant": "LenovoOfficial",
        "price_minor": 114900,  # €1,149.00
        "currency": "EUR",
        "availability": "in_stock",
        "specifications": {"ram_gb": 32, "storage_gb": 1000, "battery_life_hours": 14},
    },
    {
        "product_id": "prod_002",
        "name": "Dell Inspiron 15",
        "brand": "Dell",
        "category": "laptop",
        "merchant": "DellStore",
        "price_minor": 99900,   # €999.00
        "currency": "EUR",
        "availability": "in_stock",
        "specifications": {"ram_gb": 16, "storage_gb": 1000, "battery_life_hours": 10},
    },
    {
        "product_id": "prod_004",
        "name": "Lenovo IdeaPad Pro 5",
        "brand": "Lenovo",
        "category": "laptop",
        "merchant": "UntrustedStore",  # Blocked by WalletPolicy
        "price_minor": 104900,  # €1,049.00
        "currency": "EUR",
        "availability": "in_stock",
        "specifications": {"ram_gb": 32, "storage_gb": 1000, "battery_life_hours": 11.5},
    },
]


# =========================================================
# 2. PLAUSIBLE LLM OUTPUT (Operation B: LLM -> Backend)
# =========================================================

LLM_OUTPUT = {
    "contract_version": "1.0",
    "operation": "evaluate_products",
    "request_id": "req_003",
    "status": "evaluation_complete",
    "recommendations": [
        {
            "product_id": "prod_004",
            "rank": 1,
            "score": 96,
            "hard_constraint_results": [
                {"attribute": "ram_gb", "result": "pass", "reason": "Has 32 GB RAM."}
            ],
            "pros": ["Lowest price for 32 GB RAM", "Within budget"],
            "cons": ["Slightly heavier"],
            "explanation": "Best price-to-performance ratio.",
        },
        {
            "product_id": "prod_001",
            "rank": 2,
            "score": 94,
            "hard_constraint_results": [
                {"attribute": "ram_gb", "result": "pass", "reason": "Has 32 GB RAM."}
            ],
            "pros": ["Meets 32 GB RAM", "Best battery life (14h)", "Within budget"],
            "cons": ["Costs €100 more than IdeaPad"],
            "explanation": "Best overall match for backend development and battery life.",
        },
        {
            "product_id": "prod_002",
            "rank": 3,
            "score": 55,
            "hard_constraint_results": [
                {"attribute": "ram_gb", "result": "fail", "reason": "Only 16 GB RAM."}
            ],
            "pros": ["Lower price"],
            "cons": ["Fails 32 GB RAM requirement"],
            "explanation": "Not recommended because it fails a mandatory requirement.",
        },
    ],
    "best_match_product_id": "prod_004",
    "assistant_message": "The Lenovo ThinkPad T14s is the best safe match for your requirements.",
}


# =========================================================
# 3. FINAL STAGE: LLM OUTPUT -> USER OUTPUT
# =========================================================

def _get_product_attribute(product: dict, attr: str):
    if attr == "total_price_minor":
        return product.get("price_minor")
    if attr in product:
        return product[attr]
    return product.get("specifications", {}).get(attr)


def check_hard_constraint(product: dict, constraint: dict):
    attr = constraint["attribute"]
    op = constraint["operator"]
    expected = constraint["value"]
    actual = _get_product_attribute(product, attr)

    if actual is None:
        return f"Missing required attribute '{attr}'."

    if op == "greater_than_or_equal" and not (actual >= expected):
        return f"{attr} is {actual}, required >= {expected}."
    if op == "less_than_or_equal" and not (actual <= expected):
        return f"{attr} is {actual}, required <= {expected}."
    if op == "less_than" and not (actual < expected):
        return f"{attr} is {actual}, required < {expected}."
    if op == "equal":
        if isinstance(actual, str) and isinstance(expected, str):
            if actual.lower() != expected.lower():
                return f"{attr} is '{actual}', required '{expected}'."
        elif actual != expected:
            return f"{attr} is {actual}, required {expected}."
    if op == "in":
        allowed = [str(v).lower() for v in expected] if isinstance(expected, list) else []
        if str(actual).lower() not in allowed:
            return f"{attr} '{actual}' not in {expected}."
    if op == "contains_all":
        actual_str = str(actual).lower()
        missing = [v for v in expected if str(v).lower() not in actual_str]
        if missing:
            return f"{attr} missing required items: {missing}."

    return None


def build_user_output(llm_output: dict, intent: dict, products: list, policy: dict) -> dict:
    product_by_id = {p["product_id"]: p for p in products}

    max_user_budget = (intent.get("budget") or {}).get("max_total_amount_minor")
    max_wallet_limit = policy["max_single_purchase_minor"]
    effective_max_price = (
        min(max_user_budget, max_wallet_limit) if max_user_budget is not None else max_wallet_limit
    )

    blocked_merchants = {m.lower() for m in policy["blocked_merchants"]}
    allowed_categories = {c.lower() for c in policy["allowed_categories"]}
    excluded_brands = {b.lower() for b in intent.get("excluded_brands", [])}

    final_recommendations = []
    rejected_report = []

    for rec in sorted(llm_output["recommendations"], key=lambda x: x["rank"]):
        product = product_by_id.get(rec["product_id"])
        if not product:
            continue

        violations = []

        # Wallet Policy Checks
        if product["category"].lower() not in allowed_categories:
            violations.append(f"Category '{product['category']}' is not allowed.")
        if product["merchant"].lower() in blocked_merchants:
            violations.append(f"Merchant '{product['merchant']}' is blocked by WalletPolicy.")
        if product["price_minor"] > effective_max_price:
            violations.append(
                f"Price ({product['price_minor']}) exceeds limit ({effective_max_price})."
            )

        # Availability & Brand Checks
        if product["availability"] != "in_stock":
            violations.append(f"Product unavailable ({product['availability']}).")
        if product["brand"].lower() in excluded_brands:
            violations.append(f"Brand '{product['brand']}' is excluded.")

        # Hard Constraints Checks (independent from LLM)
        for constraint in intent.get("hard_constraints", []):
            err = check_hard_constraint(product, constraint)
            if err:
                violations.append(err)

        is_purchasable = len(violations) == 0
        requires_approval = (
            is_purchasable
            and product["price_minor"] > policy["require_human_approval_above_minor"]
        )

        if not is_purchasable:
            rejected_report.append({
                "product_id": product["product_id"],
                "name": product["name"],
                "price_eur": product["price_minor"] / 100,
                "reasons": violations,
            })

        final_recommendations.append({
            "product_id": product["product_id"],
            "name": product["name"],
            "merchant": product["merchant"],
            "price_eur": product["price_minor"] / 100,
            "llm_rank": rec["rank"],
            "llm_score": rec["score"],
            "purchasable": is_purchasable,
            "requires_human_approval": requires_approval,
            "guardrail_violations": violations,
            "pros": rec["pros"],
            "cons": rec["cons"],
            "explanation": rec["explanation"],
        })

    # Pick the best product that is actually purchasable
    approved_pick = next((r for r in final_recommendations if r["purchasable"]), None)

    return {
        "request_id": llm_output["request_id"],
        "status": "ready_for_checkout" if approved_pick else "no_purchasable_match",
        "approved_product": approved_pick,
        "all_evaluated_products": final_recommendations,
        "rejected_products_report": rejected_report,
        "assistant_message": llm_output["assistant_message"],
    }


if __name__ == "__main__":
    user_output = build_user_output(LLM_OUTPUT, INTENT, PRODUCTS, WALLET_POLICY)
    print(json.dumps(user_output, indent=2))