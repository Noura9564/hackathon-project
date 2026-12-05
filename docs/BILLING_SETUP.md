# Billing setup

## Stripe configuration

Create two recurring USD monthly prices in Stripe test mode:

- Plus: `$7.99/month`
- Pro: `$14.99/month`

Set these environment variables in `backend/.env`:

```text
STRIPE_SECRET_KEY=sk_test_...
STRIPE_WEBHOOK_SECRET=whsec_...
STRIPE_PRICE_PLUS=price_...
STRIPE_PRICE_PRO=price_...
```

## Webhooks

Forward all relevant events to:

```text
POST http://localhost:8080/api/v1/stripe/webhook
```

Use Stripe CLI during local development:

```bash
stripe listen --forward-to localhost:8080/api/v1/stripe/webhook
```

The webhook validates the Stripe signature and stores event IDs so retries are not processed twice. Tested event families include checkout completion, subscription creation/update/deletion, invoice payment, and invoice failure.

## Local testing

Use test cards and test-mode Price IDs only. Start Go and Angular, open `/pricing`, and use `/settings/billing` for the current-plan view. A real subscription checkout requires authentication, which is not implemented in this MVP.

## Authentication blocker

Billing account endpoints return `401` until a verified identity provider is integrated. They do not accept a user ID from browser headers or form fields. Existing unauthenticated shopping operations retain the Free-plan server-side defaults.
