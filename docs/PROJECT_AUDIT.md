# GhostWalllet Project Audit

## Scope and verification

This audit reflects the source code and verification run on 2026-12-05. The backend, Python service, and Angular source were inspected, and the native suites were run:

- Go: `go test ./...` passes.
- Python: 10 AI adapter and contract tests pass.
- Angular: `npm run build` passes.
- No SerpAPI, OpenAI-compatible LLM, Stripe, or banking credentials were available in the environment.

## Current architecture

- Angular standalone frontend on port 4200.
- Go HTTP API on port 8080; owns intents, product cache, purchase state, policy enforcement, Stripe, watches, and notifications.
- Python HTTP AI service on port 8000; adapts the existing interpretation and final-stage scripts to a configurable OpenAI-compatible provider.
- SQLite persistence for intents, messages, product search cache, purchases, watches, notifications, and audit records.
- SerpAPI/Google Shopping is the first replaceable live-product provider adapter.

## Implemented features and status

| Area | Status | Evidence |
|---|---|---|
| Angular discovery and conversation UI | Implemented | `frontend/src/app/app.component.*`, API service and models |
| Go REST API | Implemented | `backend/internal/httpapi/server.go` |
| Intent persistence and refinement | Implemented | SQLite intent/message methods and intent routes |
| Structured AI interpretation | Implemented; live provider not verified | Python adapter invokes `interpret_request.py`; model configuration remains environment-only |
| Final product checks | Implemented; live provider not verified | `final_stage.py` filters model-ranked products against Go intent and wallet policy |
| Product discovery | Partial | SerpAPI adapter exists and cache is provider-backed; external credentials and live commercial validation remain required |
| Product fact protection | Implemented at boundary | Go validates provider fields and only sends provider products to AI; AI ranking is filtered by supplied IDs |
| Purchase lifecycle | Implemented/partial | Approval and Stripe session creation exist; live-price revalidation and account isolation are incomplete |
| Spending controls | Partial | EUR 500 limit and EUR 200 approval threshold are hard-coded |
| Stripe Checkout | Implemented for test mode | Server-side session creation and signed webhook verification |
| Stripe purchase status | Implemented/partial | Verified paid transition exists; idempotency and reconciliation test coverage need expansion |
| Price watches | Partial | Manual live-provider check exists; no scheduler or price history |
| Notifications | Implemented | SQLite notifications and mark-as-read UI |
| Open Bank Project | Missing | No account, consent, or banking package |
| Authentication | Missing | No identity or per-user isolation |

## Bugs and technical debt

1. Some policy values and provider behavior remain hard-coded instead of being database/config owned.
2. The original 13-product seed function was removed, but existing SQLite databases are cleaned by source provenance at startup.
3. `GET /api/v1/products` now fails closed when no provider is configured instead of returning mock products.
4. Price-watch current data is refreshed during manual checks but still is not persisted as price history.
5. AI processing now fails explicitly when the model is missing, times out, is rate-limited, or returns malformed data; no deterministic fallback is used for intent or rankings.
6. Audit events exist in schema but are not consistently written for every state transition.
7. The frontend lacks component/unit/E2E tests.
8. The Bash startup script is not a native Windows launcher.
9. No real provider terms, commercial-use approval, or EU coverage certification has been added.

## Security and reliability gaps

- No authentication, per-user authorization, or tenant isolation.
- CORS is local-origin-oriented but permits all localhost/127.0.0.1 origins.
- Stripe secrets remain environment-only, and `.env` files must stay uncommitted.
- No provider retry/circuit breaker/cache freshness policy.
- Webhooks validate signatures and purchase/session/amount/currency state, but reconciliation and replay coverage need work.
- No security headers, production TLS setup, rate limiting, or structured audit logging.
- SQLite is suitable for MVP use only until backup, migration, locking, and multi-process requirements are addressed.
- Product URLs, images, descriptions, and merchant fields from providers are untrusted display data and must not drive HTML or payment instructions unsanitized.

## Dependencies and setup

- Backend: Go 1.23+, modernc SQLite driver.
- Python: Python 3.10+, Pydantic 2.14.4 (pinned in `ai-service/requirements.txt`).
- Frontend: Angular 20 dependencies.
- Optional live discovery: SerpAPI key and permitted Google Shopping usage.
- Optional real AI: OpenAI-compatible API URL and model, plus a provider key when authentication is required. The provider has not been live-tested in this environment.
- Optional checkout: Stripe test secret and webhook signing secret.

## Missing integrations

- Commercial/open official retailer provider legal approval.
- Background price scheduler and price-history table.
- Availability/release monitoring and notifications.
- Open Bank Project account and consent integration.
- Automatic purchase remains intentionally disabled.
- Authentication, email/SMS/push notifications, and per-user secrets.

## Prioritized remaining work

1. P0: externalize spending policy, add health/dependency status, improve migrations and structured logs.
2. P1: acquire approved provider credentials and verify live Europe/EUR coverage and terms.
3. P1: configure credentials and perform a live OpenAI-compatible LLM integration check.
4. P2: revalidate live prices and availability at checkout, expand Stripe and audit tests.
5. P3: implement scheduler, price history, notification delivery, and watch deduplication.
6. P4: evaluate Open Bank Project; implement only actual supported consent/account capabilities.
7. P5/P6: add frontend component/E2E tests, Windows startup, security review, and delivery documentation.
