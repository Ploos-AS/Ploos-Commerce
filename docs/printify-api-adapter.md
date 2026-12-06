# Printify API adapter

Proposed architecture, not implementation. Verify current official API documentation at https://developers.printify.com/ and actual account capabilities before implementation. Commercial feasibility and Norwegian merchant obligations remain gates.

## Scope and priorities
P0: read-only shops, catalogue, print providers, variants, observed costs and listing reconciliation. P1: approved artwork upload, draft product creation and explicit publication. P2: order submission, shipment tracking and webhooks. These are candidate capabilities, not verified endpoint contracts.

## Architecture
Go adapter behind provider-neutral interfaces; context-aware HTTP client, configurable base URL restricted to approved endpoints, bounded timeouts, pagination, rate-limit handling, redacted structured logs and typed errors. Map external identifiers to shared catalogue IDs scoped by shop. Preserve provenance, currency, timestamps and unknown fields. Separate desired from observed state.

## Safety
Default mock mode; explicit read-only mode for live discovery; writes disabled unless individually authorized. Secrets outside Git, least available privilege, rotation and redaction. Never send customer data in test fixtures. Retry safe reads with bounded exponential backoff and jitter; do not blindly retry non-idempotent writes. Persist operation intent and reconcile ambiguous outcomes before retry. Validate webhook authenticity using documented provider mechanism; deduplicate events and reconcile against API. No assumption of sandbox or provider idempotency support.

## Implementation sequence
1. Verify API contracts, authentication, limits, shop types and commercial eligibility.
2. Implement interfaces and synthetic HTTP fixtures with no external network.
3. Implement read-only catalogue import and mapping with pagination/error tests.
4. Verify live reads only with owner approval and secure credentials.
5. Add gated artwork and draft workflows with rights and cost validation.
6. Add publication and order workflows only after explicit approval, checkout and fulfillment feasibility.
7. Add reconciliation and operational monitoring.

## Acceptance
Mock tests cover pagination, rate limits, authentication errors, malformed responses, unknown costs, duplicate identifiers, ambiguous writes and disabled mutation paths. No production orders, uploads, publication, account changes or spending in this PR. Actual API contract verification is outstanding.
