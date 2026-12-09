# Ploos Commerce Portal v0.1

The public portal at `https://commerce.ploos.no` is a Go HTTP application with server-rendered HTML and CSS. The existing `ploos-commerce` CLI retains its entry point and behavior. The portal has a separate binary and uses the supplied PNG under `assets/branding`.

## Run locally

From the repository root with Go 1.23 or later:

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
| `PORTAL_CONTACT_EMAIL` | Optional verified Ploos AS address for portal inquiries. |
| `GOOGLE_SITE_VERIFICATION` | Optional Google verification tag content. |
| `PINTEREST_SITE_VERIFICATION` | Optional Pinterest verification tag content. |
| `STORE_<SLUG>_URL` | Verified HTTPS storefront URL. |
| `STORE_<SLUG>_SELLER` | Exact seller name from the storefront’s customer terms. |
| `STORE_<SLUG>_TERMS_URL` | Verified HTTPS link to the storefront’s customer terms. |
| `STORE_<SLUG>_FEED_URL` | Optional verified HTTPS XML feed URL for future import. |

Set the storefront URL, seller and terms URL together. Until then, the store page displays its profile without an outbound purchase link. No verified configuration was found on the repository’s main branch for these stores:

| Brand | Environment prefix | Pending details |
| --- | --- | --- |
| Backswing | `STORE_BACKSWING_` | Storefront, seller, customer terms, feed |
| FreshTeez | `STORE_FRESHTEEZ_` | Storefront, seller, customer terms, feed |
| Divesite | `STORE_DIVESITE_` | Storefront, seller, customer terms, feed |
| Hackshop | `STORE_HACKSHOP_` | Storefront, seller, customer terms, feed |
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

The registry owns the source URL and store identity. `portal.FeedDecoder` is the adapter boundary for the verified Spreadshop XML format. A future importer can retrieve the feed off the request path, enforce time and size limits, map and validate each listing, and publish a validated snapshot via `portal.Catalog`. The application currently passes a nil catalog. Store and collection views can render a supplied catalog’s titles, images, decimal prices, currency, availability, store attribution and direct links.

Validate schema, store and variant IDs, currency, decimal precision, stock status, image rights and URLs, destination URLs, and freshness before publishing products. Compare fields with the checkout destination. Replace the snapshot only after successful validation and define expiry so stale prices and stock can be withheld. Product and offer markup and merchant feeds can be added once real data and platform requirements are verified. The current structured data describes the site, operator, portfolio and store brands.

## Localization

English is the only published locale. Store identifiers, configuration keys and routes are separate from display text. Page metadata lives in the page registry, store descriptions in the store registry and long-form copy in the shared template. A Norwegian Bokmål edition can add a locale-specific copy set and stable locale paths, then localize template labels, prices and policies and add reciprocal `hreflang` and sitemap entries.

## Launch checklist

- [ ] Confirm DNS for `commerce.ploos.no`, Caddy routing, TLS certificates and public health checks in the approved environment.
- [ ] Verify all nine storefronts and record the seller and customer terms for each. Check purchase links against the storefront and market.
- [ ] Confirm the contact inbox and required Ploos AS legal disclosures. Have the operator review privacy wording against access logs, processors, retention and applicable requirements.
- [ ] Verify domain ownership in the relevant merchant or discovery accounts. Review eligibility and destination-domain rules before submitting a product catalog.
- [ ] Obtain representative XML feeds, confirm their schemas and permissions, run the feed validation described above, and compare sample prices and stock with live storefronts.
- [ ] Check the canonical origin, sitemap, robots rules and structured data after proxy configuration. Review mobile and keyboard navigation.
- [ ] Approve the release, image digest and rollback target through Ploos infrastructure before any production deployment.
