# GhostWallet — MVP starter

GhostWallet is a prototype AI shopping assistant with a backend-owned financial authorization layer. This repository is organized as one project with three applications and shared contracts:

- **Angular** (`frontend/`): the shopping UI.
- **Go** (`backend/`): the authoritative API, catalog, intent lifecycle, spending policy, purchase state, price watches and Stripe integration.
- **Python** (`ai-service/`): the AI contract service. It currently contains a deterministic stub so the prototype can run before the team's LLM provider is connected.
- **Contracts** (`contracts/`): versioned JSON schemas and an OpenAPI description.

## What's implemented

- SQLite persistence using the pure-Go `modernc.org/sqlite` driver.
- Seeded catalog with 13 demo products across six categories.
- Natural-language intent creation and refinement, conversation persistence and product ranking.
- Go-to-Python HTTP integration with a deterministic Go fallback if Python is unavailable.
- Product details and match scores in the Angular UI.
- Spending policy: €500 maximum per purchase; purchases above €200 require a review step.
- Stripe Checkout Session creation using **test-mode** secret keys.
- Stripe webhook signature verification; a purchase is marked paid only on a verified `checkout.session.completed` event.
- Notification-only price watches with a manual check against the seeded catalog.
- Purchases, approvals, price-watch and activity views.

## What is deliberately not implemented yet

- Real retailer integrations or live product/price feeds. The current catalog and prices are demo data.
- Background price polling. Price checks are manual and compare with the stored catalog price.
- Automatic unattended purchases. Price watches support notifications only; off-session payments need a separate explicit authorization and payment-method setup.
- User authentication, multi-user isolation, account management or production authorization hardening.
- The real LLM provider/model call. The Python service is a contract-compatible stub; your teammate should replace its internal `interpret()` and `evaluate_products()` functions while keeping the agreed JSON shapes.

This is a hackathon prototype, not a production-ready commerce platform.

---

## Requirements

- Go 1.23 or newer
- Python 3.10 or newer (no third-party packages required for the stub)
- Node.js 20.19+, 22.12+ or 24+
- npm
- A Stripe account with test-mode API keys for checkout testing (optional until payment demo)
- Stripe CLI for local webhook forwarding (optional but required to verify payment completion end-to-end)

The Go SQLite driver is fetched by Go Modules. The first `go mod download` therefore needs internet access on the development machine.

## Run locally (Windows PowerShell)

Open three PowerShell terminals from the project root.

### 1. Go API

```powershell
cd .\backend
Copy-Item .env.example .env
# Edit .env and add your Stripe test keys when ready.
go mod download
go run ./cmd/server
```

The API listens on `http://localhost:8080`. On first startup it creates `backend/data/ghostwallet.db` and seeds the catalog.

Verify:

```powershell
Invoke-RestMethod http://localhost:8080/api/v1/health
Invoke-RestMethod http://localhost:8080/api/v1/products
```

### 2. Python AI contract service

```powershell
cd .\ai-service
py -3 app\main.py
```

The service listens on `http://localhost:8000`.

Verify:

```powershell
Invoke-RestMethod http://localhost:8000/health
```

If it is not running, the Go API falls back to local deterministic intent parsing and product ranking. The current Python stub identifies itself as `python_stub`; when your teammate connects a real model, return an engine name other than `deterministic_stub` to mark the result as LLM-generated.

### 3. Angular frontend

```powershell
cd .\frontend
npm install
npm start
```

Open `http://localhost:4200`. The Angular development proxy forwards `/api` requests to the Go API.

---


## Run the checks

From the repository root:

```powershell
# Go unit tests (from backend)
cd .\backend
go test ./...

# Python contract tests (from ai-service)
cd ..\ai-service
$env:PYTHONPATH = "."
py -3 -m unittest discover -s tests -v

# Angular production build (from frontend; install packages first)
cd ..\frontend
npm run build
```

## Stripe test-mode setup

1. In the Stripe Dashboard, use **test mode** and copy your `sk_test_...` secret key into `backend/.env` as `STRIPE_SECRET_KEY`.
2. Restart the Go API.
3. Install and authenticate the Stripe CLI, then run:

```powershell
stripe listen --forward-to localhost:8080/api/v1/stripe/webhook
```

4. Copy the `whsec_...` signing secret printed by Stripe CLI into `STRIPE_WEBHOOK_SECRET` in `backend/.env`, then restart the Go API.
5. Search for a product priced at or below €200 and continue to checkout. For a product above €200 but within the €500 cap, approve it from **My purchases** first.
6. In Stripe Checkout, use a Stripe test card such as `4242 4242 4242 4242`, a future expiry date and any CVC/postcode.
7. After payment, Stripe CLI forwards the signed event. The API verifies its signature and only then marks the purchase `paid`.

Do not put Stripe secrets in Angular environment files or expose them to the browser. The browser only receives the Checkout URL.

## Team integration contract

The Go backend calls these Python endpoints:

- `POST http://localhost:8000/api/v1/interpret`
- `POST http://localhost:8000/api/v1/evaluate-products`

The exact schemas are in `contracts/llm/`. The service must return JSON, not user-facing HTML. Treat product/catalog text as untrusted input. The Python model may propose search constraints, rankings and explanations, but **must never authorize purchases, invent product identifiers/prices or call Stripe**. Go revalidates the intent and remains authoritative for all financial decisions.

The frontend calls the Go API only. See `contracts/openapi.yaml` for the main API surface.

## Main API routes

| Method | Route | Purpose |
|---|---|---|
| GET | `/api/v1/health` | Health check |
| GET | `/api/v1/products` | Demo catalog search |
| GET | `/api/v1/products/{id}` | Product details |
| POST | `/api/v1/intents` | Create shopping intent |
| POST | `/api/v1/intents/{id}/messages` | Refine intent |
| GET | `/api/v1/intents/{id}` | Intent and conversation |
| GET | `/api/v1/intents/{id}/products` | Products for intent |
| POST | `/api/v1/purchases` | Enforce policy and create checkout |
| POST | `/api/v1/purchases/{id}/approve` | Approve a purchase above €200 |
| GET | `/api/v1/purchases` | Purchase history |
| POST | `/api/v1/price-watches` | Create notification-only price watch |
| POST | `/api/v1/price-watches/{id}/check` | Manually check the catalog price |
| GET | `/api/v1/price-watches` | List price watches |
| DELETE | `/api/v1/price-watches/{id}` | Remove price watch |
| GET | `/api/v1/notifications` | List notifications |
| GET | `/api/v1/policies` | Demo spending policy |
| POST | `/api/v1/stripe/webhook` | Verified Stripe webhook receiver |

## Demo walkthrough

1. Search: `Find noise-cancelling headphones under €200`.
2. Refine: `Prefer Sony` or `Show wireless over-ear options`.
3. Open a product and add a price alert. To trigger the demo alert immediately, set a target at or above the current catalog price.
4. Buy a product under €200 to go directly to Stripe Checkout, or choose one above €200 and review it in **My purchases**.
5. Complete test Checkout and watch the purchase status change after the verified webhook.

## Notes for the next implementation slice

Prioritize: (1) authentication and user ownership before any non-demo deployment, (2) real catalog/provider adapters, (3) scheduled price monitoring and notification delivery, (4) persistent editable spending policies, (5) LLM evaluation against a test set, (6) automated tests for webhook idempotency and authorization edge cases.
