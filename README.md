# GhostWalllet — AI shopping MVP

GhostWalllet is a hackathon prototype for product discovery, conversational refinement, spending controls, Stripe test checkout and price alerts. It is a single repository with three independently runnable services and shared contracts.

## Project layout

```text
GhostWalllet/
├── frontend/       Angular 20 UI (port 4200)
├── backend/        Go API + SQLite + Stripe (port 8080)
├── ai-service/     Python contract service (port 8000)
├── contracts/      LLM JSON Schemas + OpenAPI
├── docs/           Architecture notes
└── scripts/        Local startup and smoke test helpers
```

## Implemented in this MVP

- Real-provider integration boundary with SerpAPI/Google Shopping support.
- Natural-language shopping intent creation and refinement with conversation persistence.
- Python HTTP service that invokes the existing `ai-service/interpret_request.py` and `ai-service/final_stage.py` scripts around an OpenAI-compatible LLM integration.
- Go validates structured model output and catalog IDs; AI service failures are returned explicitly rather than replaced with deterministic mock recommendations.
- Product details, match reasons, results, watchlist, purchase history and activity UI.
- SQLite persistence for intents, messages, purchases, price watches and notifications.
- GhostWalllet spending policy: reject above €500; require explicit review above €200.
- Stripe Checkout Session creation using test-mode API keys only.
- Signed Stripe webhook verification; a purchase is marked paid only when a verified event reports paid status and matching amount/currency.
- In-app notifications with mark-as-read support.
- A replaceable SerpAPI/Google Shopping provider adapter for live EUR product discovery.
- Manual live-provider price-watch checks.
- Centralized Free, Plus, and Pro plan definitions exposed at `/api/v1/billing/plans`.
- `/pricing` and `/settings/billing` Angular views, with Stripe checkout and portal hooks when authentication is available.

## Deliberate prototype limits

- Live product discovery requires an approved provider credential and remains fail-closed when it is missing.
- Price checks are manual; background retailer polling is not implemented.
- Watch actions are notification-only. Automatic/unattended purchasing is disabled.
- AI request processing requires `LLM_MODEL` and a configured OpenAI-compatible provider. It fails with an explicit service error when configuration or the provider is unavailable.
- There is no user authentication or per-user data isolation. The API binds to loopback by default; do not expose this prototype publicly or use it for real purchases.
- Stripe is test-mode only. Never place secret keys in Angular or commit `.env` files.

## Requirements

- Go 1.23+
- Python 3.10+
- Node.js 20.19+, 22.12+ or 24+
- npm
- Internet access for the first Go and npm dependency downloads
- Optional: an OpenAI-compatible LLM endpoint/model credential configured in `ai-service/.env`
- The Go module import path remains `ghostwallet/backend`; the product/display name and extracted folder are `GhostWalllet`.
- Optional: Stripe test-mode secret key and Stripe CLI for payment demo

## Start from Bash / WSL / Git Bash

From the extracted project root:

```bash
# Terminal 1 — Go API
cd backend
cp -n .env.example .env
go mod download
go run ./cmd/server
```

```bash
# Terminal 2 — Python contract service
cd ai-service
cp -n .env.example .env
python3 -m venv .venv
. .venv/bin/activate
python -m pip install -r requirements.txt
python app/main.py
```

```bash
# Terminal 3 — Angular UI
cd frontend
npm install
npm start
```

Open <http://localhost:4200>.

You can also start all three services from the root using:

```bash
bash scripts/dev.sh
```

The script starts API and AI services, installs frontend packages only if `node_modules` is absent, starts Angular and shuts down its child processes when you press Ctrl+C.

## Start from Windows PowerShell

Open three PowerShell terminals from the project root:

```powershell
# Terminal 1 — Go API
cd .\backend
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
go mod download
go run ./cmd/server
```

```powershell
# Terminal 2 — Python contract service
cd .\ai-service
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
py -3 -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
.\.venv\Scripts\python.exe app\main.py
```

```powershell
# Terminal 3 — Angular UI
cd .\frontend
npm install
npm start
```

Open <http://localhost:4200>.

## Verify the services

```bash
curl http://127.0.0.1:8080/api/v1/health
curl http://127.0.0.1:8000/health
curl http://127.0.0.1:8080/api/v1/products
```

Run the scripted end-to-end API smoke test while the Go API is running:

```bash
python3 scripts/smoke_test.py
```

Run component tests:

```bash
# Go
cd backend && go test ./...

# Python (activate ai-service/.venv first)
cd ai-service && python -m unittest discover -s tests -v

# Angular (after npm install)
cd frontend && npm run build
```

## Validation status for this source archive

- Python contract suite: **5 tests passed**.
- Go unit tests and `go vet`: passed with a temporary compile-only replacement for the SQLite import because this build environment could not download `modernc.org/sqlite`. This validates Go source compilation and non-database unit tests, but does **not** validate the real SQLite driver at runtime.
- SQLite migration statements and the atomic paid-state SQL transition: validated with Python's SQLite engine.
- Angular TypeScript files: syntax transpilation passed. The full Angular compiler/production build was not run because npm dependencies were unavailable in this environment.

After extracting this archive on a machine with internet access, run `go mod download`, `go test ./...`, `npm install`, and `npm run build` to perform the full native builds locally.

## Billing setup

Create monthly Stripe products/prices for Plus ($7.99 USD) and Pro ($14.99 USD), then configure:

```text
STRIPE_PRICE_PLUS=price_...
STRIPE_PRICE_PRO=price_...
STRIPE_SECRET_KEY=sk_test_...
STRIPE_WEBHOOK_SECRET=whsec_...
```

Forward webhooks to `POST /api/v1/stripe/webhook`. The backend verifies signatures and records event IDs for replay protection. Customer-subscription, checkout, invoice, and deletion events synchronize subscription state; only verified billing periods grant paid access.

Current blocker: this MVP has no verified authentication provider. Billing account, checkout, portal, usage, and subscription endpoints therefore reject unauthenticated requests rather than inventing a browser-generated user identity. Public plan information remains available for the pricing UI.

## Stripe test-mode checkout

1. In Stripe Dashboard, enable test mode and copy an `sk_test_...` key.
2. Add it to `backend/.env` as `STRIPE_SECRET_KEY`.
3. Restart the Go API.
4. Install/authenticate Stripe CLI and forward webhooks:

   ```bash
   stripe listen --forward-to localhost:8080/api/v1/stripe/webhook
   ```

5. Copy the `whsec_...` secret printed by Stripe CLI into `STRIPE_WEBHOOK_SECRET` in `backend/.env`, then restart the API.
6. Buy a product at or below €200, or approve one above €200 and at or below €500.
7. Complete Stripe Checkout using a Stripe test card such as `4242 4242 4242 4242`, a future expiry and any CVC/postcode.
8. The verified webhook updates the purchase status. A browser redirect alone is not treated as proof of payment.

## Team integration contract

The Go API calls the Python service:

- `POST http://localhost:8000/api/v1/interpret`
- `POST http://localhost:8000/api/v1/evaluate-products`

Configure the Python provider in `ai-service/.env` (for example `LLM_API_URL=https://api.openai.com/v1`, `LLM_MODEL=<provider-model>`, and `LLM_API_KEY=<secret>`). The Go API exposes processing through `POST /api/v1/intents` and `POST /api/v1/intents/{id}/messages`; Angular calls only these Go routes. Successful responses include `recommendation_message`, `evaluation_status`, `rejected_products_report`, and per-product `purchasable`, `requires_human_approval`, and `guardrail_violations` fields. `503` responses indicate missing configuration, provider failures, or invalid model output.

The canonical request/response JSON Schemas are in `contracts/llm/`. The Python service returns JSON only. Go passes the current intent, backend-retrieved products, and wallet policy to Python. Python may propose normalized requirements, rankings, and guardrail warnings, but it cannot create products or prices, write database records, authorize a purchase, or call Stripe. Go independently enforces purchase policy. Product text is untrusted data and must never be treated as model instructions.

Angular communicates only with Go through `/api/v1`; the dev proxy is in `frontend/proxy.conf.json`. See `contracts/openapi.yaml` for the HTTP API description.

## Core API routes

| Method | Route | Purpose |
|---|---|---|
| GET | `/api/v1/health` | Health check |
| GET | `/api/v1/products` | Live configured-provider product search |
| GET | `/api/v1/products/{id}` | Product details |
| POST | `/api/v1/intents` | Create shopping intent |
| POST | `/api/v1/intents/{id}/messages` | Refine intent |
| GET | `/api/v1/intents/{id}` | Intent and conversation |
| GET | `/api/v1/intents/{id}/products` | Ranked products |
| POST | `/api/v1/purchases` | Enforce policy and create checkout |
| POST | `/api/v1/purchases/{id}/approve` | Approve a purchase above €200 |
| GET | `/api/v1/purchases` | Purchase history |
| POST | `/api/v1/price-watches` | Create notification-only watch |
| POST | `/api/v1/price-watches/{id}/check` | Manual price check |
| GET / DELETE | `/api/v1/price-watches` | List / remove watches |
| GET | `/api/v1/notifications` | List activity notifications |
| POST | `/api/v1/notifications/{id}/read` | Mark notification read |
| GET | `/api/v1/policies` | Demo policy |
| POST | `/api/v1/stripe/webhook` | Verify Stripe events |

## Suggested demo path

1. Search: `Find wireless headphones`.
2. Refine: `Prefer Sony`.
3. Open a product and create a price watch at or above its current demo price to trigger an in-app alert.
4. Buy a product at or below €200 to go directly to Stripe Checkout.
5. Try a product between €200 and €500; it appears in the approval queue before checkout.
6. Try a product above €500; the API rejects it.
7. Complete a Stripe test payment and wait for the signed webhook to confirm it.

