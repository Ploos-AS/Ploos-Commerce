# Ploos Commerce Administration Platform

Proposed internal control plane. Documentation only; no production changes.

## Modules
Dashboard (observed metrics and data freshness), Brands (nine planned niches, tenth reserved), Design Studio (asset metadata and rights review), Catalogue (products, variants, listings), Providers (capabilities and sync status), Distribution (feed diagnostics), Campaigns (calendar and approvals), Finance (contribution and reconciliation), Settings (access and integrations). Lyzey remains separate.

## Architecture
Proposed Go modular monolith, SvelteKit admin UI, PostgreSQL metadata and private filesystem or S3-compatible asset storage. Start with local JSON fixtures and CLI validation, then migrate to persistent storage with explicit schema migrations. Keep public Astro storefront separate from private administration. Evaluate Ploos Identity integration later; require authentication before any network-accessible admin deployment. Alpine preferred where compatible, Caddy and Ploos Deploy for eventual deployment.

## Security and operations
Default local/mock mode. Read-only provider access before gated mutations. Role boundaries for owner, reviewer and operator; initially single-owner deployment. Audit approvals and mutations, redact secrets, protect private artwork and financial records, least privilege, backups and restore tests. No customer data in MVP. Never expose admin endpoints through public storefront. Explicit approval for publishing, orders, spending and account changes.

## Implementation roadmap
1. MVP foundation: inspect repository, establish Go module, CLI, versioned schemas, synthetic fixtures and tests.
2. CI and quality: formatting, tests, dependency/security checks, reproducible builds.
3. Divesite storefront pilot: Astro scaffold, synthetic brands, official embed verification and staging gates.
4. Asset library and catalogue CLI: import, validation, lineage, listing mapping and public projection.
5. Admin UI: local read-only dashboard and brand/catalogue views, then authenticated persistence.
6. Provider adapters: verified native feeds and Printify read-only discovery.
7. Campaigns, distribution and finance reporting after verified data.
8. Gated write workflows only after commercial and operational approval.

## Acceptance
Architecture boundaries documented; mock-first workflow and privacy constraints preserved; implementation roadmap separates tests from production rollout. Verify existing repository structure, provider contracts and deployment capacity before implementation. No live account changes, deployment or spending.
