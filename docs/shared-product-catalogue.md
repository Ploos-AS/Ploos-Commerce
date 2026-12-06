# Shared product catalogue

Proposed internal catalogue architecture. Documentation only.

## Domain model
Brand (stable ID, locale, status); Collection (brand, season, status); Design (approved asset version reference); Product (brand, product type, design placements); Variant (product, attributes, stable internal SKU); Provider (capabilities); Listing (provider, shop, external product ID, status, URL); ListingVariant (internal variant, external variant ID); Price (market, currency, amount in minor units, tax basis, effective date); Cost (source, currency, effective date, known/unknown); DistributionRecord (channel, listing, external ID, diagnostics). Collections may contain multiple products. A design can be reused only where brand and rights approvals permit. Keep tenth brand slot inactive.

## Identity and authority
Internal IDs are immutable and independent of provider IDs. External IDs scoped to provider and shop; enforce uniqueness within scope. Provider is authoritative for observed listing availability, checkout prices and fulfillment capabilities; internal catalogue is authoritative for intended design, brand and collection metadata. Store desired and observed state separately with timestamps and provenance. Unknown is distinct from zero or unavailable. Do not invent GTINs or assume identical variants across providers.

## Lifecycle
Draft -> reviewed -> approved -> exported -> published -> verified -> retired. Publication status belongs to each listing, not the global product. Rights and quality gates apply to exact design version and destination. Preserve history; retirement does not delete financial records. Manual publication first; no automatic live writes.

## Integration
Spreadshop and Fourthwall: import permitted native feeds or manual exports, map identifiers, record unsupported fields explicitly. Printify: future adapter after feasibility approval. Google Merchant Center: prefer native feeds, map diagnostics to listing IDs; no duplicate submissions. Storefront consumes approved public projection only. Economics consumes effective-dated prices and costs without double-counting platform deductions. Design Studio supplies asset IDs, not private source files. Lyzey remains separate pending explicit shared-model evaluation.

## Implementation proposal
Start with versioned JSON schema and synthetic fixtures, CLI validation and deterministic export. Later evaluate Go service and PostgreSQL with migrations, transactional constraints and audit history. Private operational records outside public Git. Public projection excludes costs, rights evidence, credentials and customer data. No customer/order data required for catalogue MVP.

## Acceptance
Synthetic fixtures demonstrate one design across multiple products/providers, stable SKU mapping, currency handling, missing cost handling, invalid reference rejection, duplicate external ID detection, listing-specific status and public projection privacy. Validate provider capabilities and actual feeds before live integration. No account changes, publishing or spending.
