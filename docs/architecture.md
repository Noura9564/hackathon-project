# GhostWalllet MVP architecture

## Services

```text
Angular browser (4200)
        |
        | REST / JSON
        v
Go API (8080) ------------------------> Stripe Checkout API
  |      |                                    |
  |      | HTTP / JSON                        | signed webhook
  |      v                                    v
  |   Python AI service (8000) <--------- Go webhook endpoint
  |
  v
SQLite (provider product cache, intents, messages,
purchases, price watches, notifications)
```

## Ownership boundaries

**Go owns:** provider orchestration and product-cache provenance, product IDs and prices, purchase intent state, conversation persistence, budget and policy enforcement, purchase records, approval state, Stripe Session creation, webhook signature verification, payment state and notifications.

**Python owns:** natural-language interpretation proposals, extracting preference/constraint candidates, product ranking and explanations. Python receives products from Go and must only reference their supplied IDs. It does not own the database and has no Stripe credentials.

**Angular owns:** presentation, user input and navigation. It calls Go only and never sends payment credentials to the application backend.

## Purchase lifecycle

- User picks a product and requests purchase.
- Go loads the product and compares the authoritative catalog price to the demo policy.
- Above €500: reject.
- Above €200 and at or below €500: persist as `awaiting_approval`.
- At or below €200: require a configured Stripe test secret, create a Checkout Session server-side, persist `pending_payment` and return the Checkout URL.
- Approved purchase: Go creates its Checkout Session and changes it to `pending_payment`.
- On `checkout.session.completed` (or `checkout.session.async_payment_succeeded`), Go verifies `Stripe-Signature`, requires Stripe's `payment_status` to be `paid`, and atomically matches the session ID, amount and currency before changing the purchase to `paid`. Repeated webhook deliveries do not create repeated payment notifications.

The prototype does not consider a browser redirect proof of payment. Only a verified webhook changes the state to `paid`.

## Price-watch lifecycle

A watch contains a product ID, EUR target price and `notify` action. A manual check may query the configured provider for the latest matching live result. When the target is reached, the watch becomes `triggered` and a notification is stored. Background scheduling and price history are not active.

## LLM integration

The Go API calls the Python service through `POST /api/v1/interpret` and `POST /api/v1/evaluate-products`, with bounded HTTP/provider timeouts. Python adapts the existing `interpret_request.py` output and runs `final_stage.py` over the supplied model rankings and Go-provided policy values. Both LLM operations use `LLM_API_URL`, `LLM_MODEL`, and (when needed) `LLM_API_KEY` from the Python service environment. Missing configuration, rate limits, timeouts, malformed JSON, and invalid product IDs are reported as errors; the Go client does not fabricate fallback interpretations or recommendations. The schemas under `contracts/llm/` define the service boundary. Go validates proposals and remains authoritative for product data, purchase limits, approval state, and checkout.

## Prototype security boundaries

- Stripe test secret and webhook signing secret stay in `backend/.env`.
- The backend checks the Stripe signature with a five-minute timestamp tolerance.
- Purchase status is updated only after the verified Checkout completion event.
- Automatic off-session purchases are disabled.
- Authentication/authorization and per-user data isolation are not implemented. Do not expose this service publicly or use it for real payments.
