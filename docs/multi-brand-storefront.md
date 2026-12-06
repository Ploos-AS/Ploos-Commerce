# Multi-brand storefront

Proposed architecture; implementation and production deployment require separate approval.

## Architecture
Astro static output, TypeScript, validated JSON brand configuration, shared components and independent build artifacts per brand. No database for MVP. Alpine-based build/runtime where compatible. Serve static assets through a minimal web server behind Caddy; evaluate Bragi capacity and Ploos Deploy compatibility before deployment. Separate domain and TLS configuration per brand.

## Brand configuration
Stable brand ID, display name, locale, target market, canonical origin, logo, colors, typography, navigation, collections, provider type, public provider shop identifier, legal links and SEO metadata. Validate configuration at build time. No secrets in public configuration. Keep reserved tenth slot inactive.

## Provider integration
Use an adapter boundary for hosted checkout links and supported embeds. Divesite is first pilot: Norwegian Spreadshop, shop name divesite, locale no_NO. Obtain exact official embed snippet from owner account; do not invent script URL. Provide accessible fallback link. Verify checkout, consent, mobile behavior and seller identity. Do not enable external website redirect until tested; original shop URL may return 404. Fourthwall initially uses verified hosted links; embed only if supported. Printify deferred pending feasibility. No custom checkout or payment handling in MVP.

## SEO and distribution
Generate crawlable brand and collection pages, sitemap, robots policy, canonical URLs and unique localized metadata. Product structured data only when verified against actual visible product data. Native merchant feeds preferred; validate landing URLs and domain ownership separately. Do not claim embedded products are indexed automatically.

## Security and operations
Restrict third-party scripts with tested CSP, document cookies and consent, avoid unnecessary tracking, protect deployment credentials, use immutable artifacts and rollback. Separate staging from production; staging noindex. No customer data stored by storefront. Verify accessibility, responsive layout, broken links, build reproducibility and provider failure fallback.

## Pilot milestones
1. Scaffold shared Astro app and schema with synthetic fixture, no live changes.
2. Add Divesite configuration and approved assets; validate official integration snippet.
3. Build and test locally, including provider failure and checkout navigation.
4. Review staging deployment on Bragi, capacity and rollback.
5. Approve domain and production rollout separately; verify Merchant Center eligibility before submission.

## Acceptance
Two synthetic brand builds demonstrate isolation; invalid configs fail; no secrets; static output and tests pass. Divesite pilot is approved only after actual provider and checkout verification. No domains purchased, accounts changed or deployments performed by this PR.
