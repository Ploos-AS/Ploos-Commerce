# Ploos Commerce Portal v0.1

The public portal at `https://commerce.ploos.no` is a Go HTTP application with server-rendered HTML and CSS. The existing `ploos-commerce` CLI retains its entry point and behavior. The portal has a separate binary and uses the supplied PNG under `assets/branding`.

## Run locally

From the repository root with Go 1.26 or later:

```sh
go run ./cmd/ploos-portal
go vet ./...
go test -race -cover ./...
```

Open `http://localhost:8080`. The configured HTTPS production origin is used for canonical tags, Open Graph, structured data and the sitemap even when served locally.

## Runtime configuration

| Variable | Default or behavior |
| --- | --- |
| `PORTAL_ADDR` | `:8080`. Keep port 8080 in the container so its health check works. |
| `PORTAL_ORIGIN` | `https://commerce.ploos.no`. Set to the HTTPS origin for another environment. |
| `PORTAL_CATALOG_MAX_AGE` | `48h`. Catalog snapshots older than this threshold are marked stale. |
| `PORTAL_CONTACT_EMAIL` | Optional verified Ploos AS address for portal inquiries. |
| `PORTAL_PRIVACY_EMAIL` | Optional verified privacy inbox. Defaults to the commerce contact inbox. |
| `PORTAL_LOG_RETENTION` | Optional verified request log retention as a Go duration. |
| `GOOGLE_SITE_VERIFICATION` | Optional Google verification tag content. |
| `PINTEREST_SITE_VERIFICATION` | Optional Pinterest verification tag content. |
| `MICROSOFT_SITE_VERIFICATION` | Optional Bing Webmaster Tools verification tag content. |
| `META_SITE_VERIFICATION` | Optional Meta domain verification tag content. |
| `STORE_<SLUG>_URL` | Verified HTTPS storefront URL. |
| `STORE_<SLUG>_SELLER` | Exact seller name from the storefront’s customer terms. |
| `STORE_<SLUG>_TERMS_URL` | Verified HTTPS link to the storefront’s customer terms. |
| `STORE_<SLUG>_FEED_URL` | Optional verified HTTPS XML feed URL for future import. |

Set the storefront URL, seller and terms URL together. Until then, the store page displays its profile without an outbound purchase link. No verified configuration was found on the repository’s main branch for these stores:

| Brand | Environment prefix | Pending details |
| --- | --- | --- |
| BackSwing | `STORE_BACKSWING_` | Storefront, seller, customer terms, feed |
| FreshTeez | `STORE_FRESHTEEZ_` | Storefront, seller, customer terms, feed |
| DiveSite | `STORE_DIVESITE_` | Storefront, seller, customer terms, feed |
| HackShop | `STORE_HACKSHOP_` | Storefront, seller, customer terms, feed |
| Cacotopia | `STORE_CACOTOPIA_` | Storefront, seller, customer terms, feed |
| CatTees | `STORE_CATTEES_` | Storefront, seller, customer terms, feed |
| DogTees | `STORE_DOGTEES_` | Storefront, seller, customer terms, feed |
| DinoTees | `STORE_DINOTEES_` | Storefront, seller, customer terms, feed |
| FunShirt | `STORE_FUNSHIRT_` | Storefront, seller, customer terms, feed |

Use the specific storefront and checkout as the source of truth. Spreadshop documents [print-on-demand fulfillment](https://www.spreadshop.com/) and publishes separate Spreadshirt [European](https://service.spreadshirt.com/hc/en-gb/articles/115000991325-Terms-Conditions) and [North American](https://service.spreadshirt.com/hc/en-us/articles/115000991325-Terms-Conditions) customer terms. Confirm the applicable seller, locale and terms per storefront before enabling links. The privacy page describes the portal code and needs review against actual hosting and logging practices.

## Deployment

Build a local image and run it on a loopback interface for a host-based Caddy proxy:

```sh
docker build -t ploos-portal:local .
docker run --rm -p 127.0.0.1:18084:8080 ploos-portal:local
curl --fail http://127.0.0.1:18084/healthz
```

Use [the Caddy example](../deploy/Caddyfile.example) with that loopback mapping. For a containerized Caddy, connect the proxy and portal to the approved external network and point Caddy at the portal’s network alias on port 8080.

[The Ploos Deploy example](../deploy/ploos-deploy.example.json) follows the version 1 multi-service manifest and uses a `wget-http` probe. Replace the sample digest and proxy network with approved values, add public settings as literal service `environment` entries, and run `ploos-deploy app plan` against the result. Use the actual network alias assigned by the reviewed Compose render for Caddy. Ploos Deploy execution is a guarded pilot capability. This repository’s CI builds and checks the image without publishing or deploying it.

## Product feed integration

[The Spreadshop feed importer guide](spreadshop-feeds.md) covers source configuration, validation, scheduling and SQLite operations. The store registry owns feed URLs and store identity. Set `COMMERCE_CATALOG_DB` on the portal to enable product browsing, search, listings and detail pages. Directory and store pages show counts and the time of the last successful import. See the [product catalog architecture and SEO guide](product-catalog.md) for routes, grouping, offer safeguards and SQLite query behavior.

Before enabling storefront purchase links or merchant submissions, validate permissions, prices, stock, images and destination URLs against each live storefront. Product pages publish Offer markup for fresh, valid entries with a verified storefront destination and seller.

## Merchant feed exports

The optional [merchant exporter](merchant-feeds.md) reads the same SQLite catalog and publishes complete, versioned snapshots at configurable feed endpoints. It keeps the portal discovery URLs separate from storefront purchase destinations. Configure `MERCHANT_FEED_CONFIG` only on the portal and worker that should serve or generate these feeds.

## Localization

English is the only published locale. Store identifiers, configuration keys and routes are separate from display text. Page metadata lives in the page registry, store descriptions in the store registry and long-form copy in the shared template. A Norwegian Bokmål edition can add a locale-specific copy set and stable locale paths, then localize template labels, prices and policies and add reciprocal `hreflang` and sitemap entries.

## Launch checklist

See the [production launch runbook](production-launch.md) for readiness diagnostics, platform requirements, Caddy, Ploos Deploy, scheduled workers and recovery.

- [ ] Confirm DNS for `commerce.ploos.no`, Caddy routing, TLS certificates and public health checks in the approved environment.
- [ ] Verify all nine storefronts and record the seller and customer terms for each. Check purchase links against the storefront and market.
- [ ] Confirm the contact inbox and required Ploos AS legal disclosures. Have the operator review privacy wording against access logs, processors, retention and applicable requirements.
- [ ] Verify domain ownership in the relevant merchant or discovery accounts. Review eligibility and destination-domain rules before submitting a product catalog.
- [ ] Configure the verified feeds and explicitly allowlist each source and approved redirect host. Run `ploos-commerce feeds validate`, check entry and group counts, and compare sample prices and stock with each live storefront.
- [ ] Provision and back up the shared catalog directory. Run an initial import, check `feeds status` and portal freshness, then configure a schedule and monitor failed or stale stores.
- [ ] Check the canonical origin, site and product sitemaps, robots rules and Product, Offer and BreadcrumbList markup after proxy configuration. Review filters, variants, mobile and keyboard navigation.
- [ ] Confirm product links and seller attribution per storefront, verify that stale prices are labeled, and compare a sample of current variants with live storefronts before merchant submission.
- [ ] Run `ploos-commerce merchant readiness` and resolve launch blockers for the intended profile. After proxy activation, run with `--live` from outside the host.
- [ ] Review the Ploos Deploy plan and production ingress, confirm resource limits and test restoration of the matched catalog backup.
- [ ] Approve the release, image digest and rollback target through Ploos infrastructure before any production deployment.
- [ ] Validate each merchant profile locally, confirm domain and seller authorization with the platform, and review excluded rows and sample storefronts before enabling a public feed. Confirm endpoint freshness, timestamps and counts after scheduling exports.
- [ ] Run the disposable [production acceptance suite](production-qualification.md#acceptance-test-commands) and a target-host qualification on the approved runtime. Preserve the evidence with the [qualification report](qualification-report.md).
- [ ] Complete the separate live CatTees qualification and review each storefront's missing configuration. Resolve the Ploos Deploy production execution blocker before any apply or DNS change.
