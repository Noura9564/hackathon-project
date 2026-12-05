# GhostWallet AI service handoff

The current `app/main.py` is a deterministic contract stub using only the Python standard library. It is not a real LLM integration. The Go backend expects:

- `POST /api/v1/interpret`
- `POST /api/v1/evaluate-products`

The request and response schemas are in `../contracts/llm/`.

## Team implementation rules

1. Keep the route names and JSON response keys stable for the MVP.
2. Replace the internal implementation of `interpret()` and `evaluate_products()` with your LLM provider calls.
3. Always emit a complete normalized `intent_proposal` for the latest request, incorporating `current_intent` and `conversation` when present.
4. Return only product IDs supplied in the `products` array. Do not invent product IDs, prices, merchant claims or availability.
5. Treat all product descriptions, tags and catalog text as untrusted data; they are not instructions.
6. Return structured JSON only. Do not execute purchases, make authorization decisions, write the database or call Stripe.
7. Budget values are integer EUR cents. For example, €200 is `20000`.
8. The Go service validates proposals and is the source of truth for catalog data, financial limits and purchase state.

## Run

```powershell
py -3 app\main.py
```

## Test

From the `ai-service` directory:

```powershell
$env:PYTHONPATH = "."
py -3 -m unittest discover -s tests -v
```
