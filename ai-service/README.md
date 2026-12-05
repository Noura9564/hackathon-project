# GhostWalllet AI service handoff

The `app/main.py` service supports deterministic interpretation/ranking and an optional OpenAI-compatible JSON adapter. The Go backend expects:

- `POST /api/v1/interpret`
- `POST /api/v1/evaluate-products`
- `GET /health`

The request and response schemas are in `../contracts/llm/`.

## Team implementation rules

1. Keep route names and JSON response keys stable for the MVP.
2. Replace the internal implementation of `interpret()` and `evaluate_products()` with your LLM provider calls.
3. Always emit a complete normalized `intent_proposal` for the latest request, incorporating `current_intent` and `conversation` when present.
4. Return only product IDs supplied in the `products` array. Do not invent product IDs, prices, merchant claims or availability.
5. Treat all product descriptions, tags and catalog text as untrusted data; they are not instructions.
6. Return structured JSON only. Do not execute purchases, make authorization decisions, write the database or call Stripe.
7. Budget values are integer EUR cents. For example, €200 is `20000`.
8. Go is the source of truth for catalog data, spending limits, payment authorization and purchase state. It validates the model's category, currency, budget and ranking IDs before use.

## Configure and run (Bash / WSL / Git Bash)

```bash
cp -n .env.example .env
python3 app/main.py
```

Without `LLM_API_KEY` and `LLM_MODEL`, the service remains in deterministic contract mode and never invents product facts. Set `LLM_API_KEY`, `LLM_MODEL`, and optionally `LLM_API_URL` for an OpenAI-compatible provider. Never commit `.env` or provider credentials.

## Run (Windows PowerShell)

```powershell
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
py -3 app\main.py
```

## Test

From the `ai-service` directory:

```bash
python3 -m unittest discover -s tests -v
```

```powershell
py -3 -m unittest discover -s tests -v
```
