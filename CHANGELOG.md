# Changelog

## v0.2 — Merchant Readiness

- Added store-specific seller, shipping, returns, purchase terms and support links to the brand directory, customer information pages and product detail pages. AIExhibition remains excluded.
- Published the registered Ploos AS identity and company website. Added readiness findings for missing commerce, privacy and portal support information.
- Extended the merchant readiness CLI with Pinterest CSV validation, duplicate and variant checks, and a Pinterest source freshness cap. Existing commands and the readiness JSON schema remain compatible.
- Pinned CI and the Alpine builder to Go 1.26.12 for the standard-library security fixes.
- Automatic imports and public merchant feeds remain disabled by default. Pinterest catalog eligibility is pending for the Spreadshop seller and checkout arrangement.

See the [v0.2 readiness review](docs/merchant-readiness-v0.2.md) for verification findings and the [production runbook](docs/production-launch.md#upgrade-from-v01-to-merchant-readiness-v02) for upgrade and rollback.
