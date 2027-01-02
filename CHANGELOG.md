# Changelog

## v0.5.0 — Production Readiness & Store Activation

Release candidate; production deployment and merchant activation require separate approval.

- Added a private operational monitoring collector, Prometheus alert rules and deterministic rule tests for catalog freshness, import failures, backup verification, merchant publication and portal availability.
- Tightened initial host preflight to require the admin credential path inside the catalog volume and a disabled import interval.
- Added revision-bound Linux/amd64 image qualification and a checksummed CI image bundle for reviewed main-branch builds. See the [release qualification runbook](docs/release-qualification-v0.5.md).

- Added private onboarding and merchant publication evidence workflows for nine stores and four merchant platforms, with an offline candidate review that distinguishes publication authorization from platform acceptance.

- Added a checksum-, archive- and SQLite-aware offline backup verifier, including committed WAL frames, baseline catalog counts and admin-state validation. Wired it into disposable rollback and admin-enabled restore CI; documented the remaining operator gates.

- Added the read-only local-host qualification checker for Forseti: reviewed image and source revision, Docker/Caddy and worker state, loopback networking, catalog volume, admin/merchant settings, and runtime policy. Added synthetic inspection tests and an operator runbook.

- Added a read-only external portal smoke checker and deterministic HTTP fixtures for public routes, canonical URLs, sitemaps, health, readiness, admin access controls and the optional CatTees Pinterest route.
- Documented the production readiness and store activation milestone without changing the production deployment or authorizing merchant publication.

## v0.4 — Commerce Admin

- Added a private web console for the nine active stores, catalog management, collections, business settings, merchant readiness and audit history.
- Added source-scoped feed validation and explicit SHA-256 snapshot approval for asynchronous imports. Existing CatTees data remains compatible.
- Added persistent product visibility and featured ordering alongside the existing source records.
- Added private Pinterest CSV generation and kept the production scheduler and public merchant feeds disabled for admin activation.

See the [Commerce Admin guide](docs/commerce-admin-v0.4.md).

## v0.3 — Live Product Catalog

- Added local RSS and gzip validation and import using the existing store-scoped atomic replacement and import reports.
- Added a read-only SQLite integrity command and private merchant snapshot download and Pinterest CSV validation commands.
- Imported the public CatTees feed into a disposable catalog with 3,730 variants across 386 groups. Eight store feed URLs and all storefront details still require operator confirmation.
- Updated the scheduled worker example to 0.5 vCPU with a 512 MiB limit and 128 PIDs. Scheduled imports and public merchant feeds remain disabled by default.

See the [qualification results and operator procedure](docs/live-product-catalog-v0.3.md).

## v0.2 — Merchant Readiness

- Added store-specific seller, shipping, returns, purchase terms and support links to the brand directory, customer information pages and product detail pages. AIExhibition remains excluded.
- Published the registered Ploos AS identity and company website. Added readiness findings for missing commerce, privacy and portal support information.
- Extended the merchant readiness CLI with Pinterest CSV validation, duplicate and variant checks, and a Pinterest source freshness cap. Existing commands and the readiness JSON schema remain compatible.
- Pinned CI and the Alpine builder to Go 1.26.12 for the standard-library security fixes.
- Automatic imports and public merchant feeds remain disabled by default. Pinterest catalog eligibility is pending for the Spreadshop seller and checkout arrangement.

See the [v0.2 readiness review](docs/merchant-readiness-v0.2.md) for verification findings and the [production runbook](docs/production-launch.md#upgrade-from-v01-to-merchant-readiness-v02) for upgrade and rollback.
