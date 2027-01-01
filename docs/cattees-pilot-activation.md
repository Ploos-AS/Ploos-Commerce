# CatTees pilot activation — v0.5

Status: pending operator qualification. This procedure does not activate production.

## Recorded evidence

The [v0.3 pilot](live-product-catalog-v0.3.md#cattees-pilot) observed 3,730 variants and 386 groups on 2026-12-11. These are historical reference counts, not required current counts. The feed was cached for about 65 hours; sampled product and image requests returned 403. Do not infer current stock, checkout eligibility or seller identity.

Known source: https://cattees.myspreadshop.no/1351016/products.rss?pushState=false&targetPlatform=google

## Acceptance gates

| Gate | Required evidence | Status |
| --- | --- | --- |
| Deployment | Approved image/revision, host preflight, backup verification, isolated restore, external smoke report | Pending |
| Source | Account-side shop ID, official feed URL, market, authorized hosts and freshness | Pending |
| Snapshot | SHA-256, validation result, counts, currencies, freshness and explicit approval | Pending |
| Catalog | Successful import, integrity check, stats matching approved snapshot, representative search and product pages | Pending |
| Storefront | Actual seller, applicable terms, shipping, returns, support and checkout destination verified by operator | Pending |
| Offer parity | Representative product/variant prices, currency, availability, images and checkout compared with storefront | Pending |
| Publication | Operator sign-off, private merchant routes and disabled scheduler confirmed | Pending |

## Procedure

1. Complete the [production readiness gates](production-readiness-v0.5.md) and [upgrade procedure](production-upgrade-v0.4.md). Retain the pre-change baseline and verified backup. Do not overwrite the existing catalog to rehearse.
2. Confirm the source in the authorized Spreadshop account. Follow [store onboarding](store-onboarding.md) and [import management](import-management.md) in an isolated restored instance first. Preserve the supplied URL; never guess shop IDs or redirect hosts.
3. Validate the snapshot and record its checksum, timestamp, variants, groups and currency distribution. Investigate unexpected count changes and stale data before approval. Do not require the historical counts to remain unchanged.
4. Approve only the reviewed SHA-256 snapshot. Run `ploos-commerce products integrity` and `ploos-commerce products stats` using the reviewed instance. Compare the results with the approved snapshot. Check search, group pages and variant selections.
5. In an authorized ordinary browser, sample at least five distinct groups (or all groups if fewer), covering different product types where available. Record source IDs, variant, currency, feed price, storefront price, availability, image result and checkout destination. Do not place orders. Treat inaccessible pages, discrepancies and stale offers as unresolved; do not bypass access restrictions.
6. Confirm seller, terms, shipping, returns and support for the actual market. Record a dated operator reference before enabling purchase links. Do not infer seller from the feed.
7. Repeat the approved procedure on production only after explicit change-window approval. Retain the prior catalog and configuration. Confirm public product pages, health/readiness and private Pinterest route; leave scheduled imports and public merchant feeds disabled.
8. If any gate fails, stop activation and retain the evidence. If production changed, follow the approved rollback procedure; preserve the candidate volume.

## Private evidence record

Keep this record outside Git, in the approved private operations directory:

- UTC date, operator, release revision and image ID
- Host preflight, backup/restore and smoke report references
- Official source confirmation, snapshot checksum, freshness evidence and validation/import results
- Baseline and candidate counts, integrity result and representative product comparisons
- Seller and policy review references, unresolved discrepancies
- Decision: pending / rejected / approved; operator and date
- Rollback reference and confirmation that scheduler and public exports remain disabled

No credentials, session cookies or customer information belong in the record. CatTees pilot approval is not merchant-platform approval and does not activate any other store.
