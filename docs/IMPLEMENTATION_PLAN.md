# GhostWalllet Implementation Plan

## Overall verified status

Approximately 40% of the MVP is implementation-complete. Foundation, purchase authorization, and frontend shell are substantial. Live provider access, real hosted AI, monitoring, banking, authentication, and end-to-end quality remain incomplete.

## P0 - Application foundation

**Status:** In progress

Tasks:

- Externalize spending limits and policy configuration.
- Add provider/AI/Stripe dependency health reporting.
- Add consistent JSON error and structured logging behavior.
- Add migration/version and source-provenance safeguards.
- Provide reproducible Bash and Windows startup.

Dependencies: none.

Acceptance:

- Clean startup with explicit missing-provider and missing-Stripe states.
- Migrations rerun safely.
- Health and API errors are consistent and secret-free.
- Existing Go/Python/Angular baseline suites pass.

Relevant files:

- `backend/internal/config/config.go`
- `backend/cmd/server/main.go`
- `backend/internal/store/sqlite.go`
- `backend/internal/httpapi/server.go`
- `scripts/dev.sh`
- backend and AI `.env.example` files

Test requirements:

- Config parsing and fallback tests.
- Store migration tests using temporary SQLite databases.
- API startup/error/health tests.

## P1 - Real AI and product discovery

**Status:** Adapter implemented; live verification still requires provider credentials

Tasks:

- Verify an official or affiliate provider's EU coverage and commercial terms.
- Configure SerpAPI or another approved provider in Go.
- Normalize and validate every provider result.
- Add provider freshness/source/provenance fields.
- Configure the OpenAI-compatible model through the Python service environment.
- Invoke the existing interpretation and final-stage scripts through the Python HTTP adapter.
- Return explicit errors when AI configuration or provider calls fail; do not generate fallback model responses.
- Remove all runtime demo catalog behavior.

Dependencies: P0 and external credential/terms decisions.

Acceptance:

- No normal execution path returns seeded product facts.
- Missing provider credentials return 503-style explicit configuration errors.
- Every product has ID, price, currency, merchant/source, link, availability, and fetched timestamp.
- Model output may only rank supplied IDs, and final-stage checks validate recommendations against backend-provided intent and policy.
- Brand preference remains soft and never removes alternatives.

Relevant files:

- `backend/internal/products/provider.go`
- `backend/internal/httpapi/server.go`
- `backend/internal/store/sqlite.go`
- `backend/internal/llm/client.go`
- `ai-service/app/main.py`
- `contracts/llm/*`

Test requirements:

- Provider fixture tests for malformed/empty/expired/error responses.
- Anti-fabrication tests for model IDs, prices, and links.
- Live credential-gated integration test.
- Intent category/budget/brand hard and soft constraint tests.

## P2 - Purchase and financial authorization

**Status:** In progress

Tasks:

- Persist and load policy from the database/config.
- Revalidate live product price and availability at purchase initiation.
- Record source, fetched time, and audit transitions.
- Harden Stripe duplicate event and session reconciliation.
- Complete failure/cancellation states and test cards.
- Document authentication/per-user isolation as a production prerequisite.

Dependencies: P0 and P1.

Acceptance:

- Stale, unavailable, wrong-currency, over-limit, or mismatched intent products cannot enter checkout.
- Each purchase transition has an audit record.
- Duplicate Stripe webhooks do not duplicate notifications or reverse state.
- Approval state is recalculated against current policy and product.

Relevant files:

- `backend/internal/httpapi/server.go`
- `backend/internal/store/sqlite.go`
- `backend/internal/payments/stripe.go`
- `backend/internal/domain/models.go`

Test requirements:

- Purchase state table tests.
- Stripe signature fixtures and replay tests.
- Live-price mismatch tests.
- Approval threshold boundary tests.

## P3 - Monitoring and notifications

**Status:** Not started

Tasks:

- Add scheduled provider refresh.
- Add price-history rows.
- Support target-price, availability, release-date, and percentage-decrease conditions.
- Generate one notification per qualifying transition.
- Add notification delivery abstraction.
- Keep automatic purchases disabled by default.

Dependencies: P1 and P2.

Acceptance:

- Scheduled watches use real provider data.
- Stale provider data is skipped or reported.
- Notification delivery and watch state are deduplicated.
- Automatic purchase cannot execute without explicit provider, consent, and Stripe authorization.

Relevant files:

- `backend/internal/httpapi/server.go`
- `backend/internal/store/sqlite.go`
- domain and provider packages

Test requirements:

- Scheduler and condition tests.
- Price-history and deduplication tests.
- Provider stale/error tests.

## P4 - Banking integration

**Status:** Not started

Tasks:

- Evaluate an approved Open Bank Project deployment.
- Define account connection and consent lifecycle.
- Implement read-only account information if useful.
- Implement payment initiation only if the provider and jurisdiction support it.

Dependencies: P0 and P2.

Acceptance:

- Any account or payment capability is consent-bound and per-user.
- Unsupported initiation is clearly unavailable.
- No credentials or consent tokens are logged or committed.

Test requirements:

- Sandbox consent and account tests.
- Expired/revoked authorization tests.
- Rejected initiation tests.

## P5 - Frontend and design completion

**Status:** In progress

Tasks:

- Display provider name and freshness.
- Add provider-unconfigured/loading/no-results/error states.
- Preserve the Stitch-aligned responsive shell.
- Improve dialog focus, keyboard behavior, labels, and status announcements.
- Remove misleading demo/prototype wording from live flows.

Dependencies: P1 and P2.

Acceptance:

- Every API state has an accessible UI state.
- Product source/link/freshness is visible.
- Desktop/mobile layouts preserve navigation and dialogs.
- Authorization and payment states are explicit.

Relevant files:

- `frontend/src/app/app.component.*`
- `frontend/src/app/core/*`

Test requirements:

- Angular component tests.
- Playwright or equivalent E2E tests.
- Responsive and accessibility smoke tests.

## P6 - Quality and delivery

**Status:** In progress

Tasks:

- Add unit, integration, contract, provider, webhook, UI, and E2E tests.
- Add CI commands and security review.
- Document Windows and Bash startup.
- Separate live and demo mode terminology.
- Record provider terms and credential setup.

Dependencies: P0-P5.

Acceptance:

- Documented setup starts all services and passes baseline tests.
- Live mode never displays fabricated product data.
- Secrets and PII are absent from source/history.
- Demo scenario uses only real or explicitly fixture-labeled data.

Relevant files:

- `README.md`
- `docs/*`
- `scripts/*`
- all test suites and CI configuration

Test requirements:

- Full Go/Python/Angular suite.
- API smoke test.
- Live credential-gated test when credentials exist.
- Security/replay/stale-data test pass.
