# Spreadshop Feed Importer v0.1

The importer reads Google Merchant RSS/XML into an independent SQLite snapshot for each active store in the portal registry. An entry is an individual product or variant. Its primary key is the store slug and the source product ID. Item group IDs identify related entries within a store and never replace entry IDs. The importer preserves decimal price text and the source currency, availability and variant attributes. It does not convert prices.

See the [v0.3 live catalog runbook](live-product-catalog-v0.3.md) for the nine-store onboarding template, manual import, and production qualification.

## Feed configuration

Use the exact feed URL verified for each storefront and explicitly allow its hostname. CatTees is the only feed for which the project has a verified URL.

```sh
export STORE_CATTEES_FEED_URL='https://cattees.myspreadshop.no/1351016/products.rss?pushState=false&targetPlatform=google'
export FEED_TRUSTED_HOSTS='cattees.myspreadshop.no'
export COMMERCE_CATALOG_DB='/absolute/path/to/catalog/commerce.sqlite3'
```

The other registry prefixes are `STORE_BACKSWING_`, `STORE_FRESHTEEZ_`, `STORE_DIVESITE_`, `STORE_HACKSHOP_`, `STORE_CACOTOPIA_`, `STORE_DOGTEES_`, `STORE_DINOTEES_` and `STORE_FUNSHIRT_`. Set `FEED_URL` under each only after confirming its source. Feed configuration is independent of the public storefront link and seller terms.

| Variable | Default | Behavior |
| --- | --- | --- |
| `FEED_TRUSTED_HOSTS` | Empty | Comma-separated exact DNS hostnames for sources and redirects. Requests use HTTPS on port 443. Proxies and non-public address resolutions are rejected or bypassed. |
| `FEED_TIMEOUT` | `45s` | Per attempt, including redirects and reading the response. |
| `FEED_MAX_BYTES` | `33554432` | Independent limits for compressed and decompressed bytes. Maximum setting is 256 MiB. |
| `FEED_MAX_PRODUCTS` | `50000` | Maximum product entries per store feed. Maximum setting is 250,000. |
| `FEED_ATTEMPTS` | `3` | Total attempts per store, including the first request. Maximum is 8. |
| `FEED_IMPORT_INTERVAL` | `0` | Delay after each completed batch in scheduler mode. Set a positive duration for that command. |
| `COMMERCE_CATALOG_DB` | `commerce.sqlite3` for the CLI | Empty on the portal leaves the catalog and summaries unpopulated. For shared operation, set the same persistent path on both processes. |

The client sends `Accept-Encoding: gzip` and accepts gzip and identity responses. CatTees was observed to return HTTP 400 without gzip support and to have roughly 3,730 entries in a 5.2 MB uncompressed document. Those figures are observations, so counts and sizes can change upstream.

## Commands

Build both binaries with Go 1.26 or later. The existing container includes both binaries and starts the portal by default.

```sh
go build -o /tmp/ploos-commerce ./cmd/ploos-commerce
/tmp/ploos-commerce feeds list
/tmp/ploos-commerce feeds validate cattees
/tmp/ploos-commerce feeds import cattees
/tmp/ploos-commerce feeds validate-file cattees /path/to/authorized-feed.rss.gz
/tmp/ploos-commerce feeds import-file cattees /path/to/authorized-feed.rss.gz
/tmp/ploos-commerce feeds status
/tmp/ploos-commerce products list --store cattees --limit 50 --offset 0
/tmp/ploos-commerce products stats
/tmp/ploos-commerce products integrity
```

Use `all` or omit the selector to process all configured feeds. Validation checks and counts entries without writing to SQLite. Import and validation emit one JSON report per store, including attempts, outcome, counts and currency breakdown when available, and a structured failure code when applicable. A failed one-shot batch exits nonzero after processing the remaining stores. Status shows each store’s latest recorded attempt alongside its last successful catalog and UTC freshness.

## Scheduling and persistence

Run `FEED_IMPORT_INTERVAL=6h ploos-commerce feeds schedule` as a supervised worker with the same catalog path as the portal. It runs a batch on startup, processes configured stores sequentially, then waits the configured interval after completion. Scheduled failures are reported as JSON and the worker continues at the next interval. With `MERCHANT_FEED_CONFIG` set, the same worker regenerates enabled [merchant feeds](merchant-feeds.md) after each import batch, using the last successful SQLite snapshots. Alternatively, use an external timer to launch `feeds import all`. One worker per catalog avoids duplicate upstream work. When operators start overlapping manual imports, an older attempt cannot overwrite a newer successful snapshot for the same store.

SQLite creates the schema and applies migrations at startup. Each validated replacement and its success statistics commit in one transaction. Invalid or empty feeds, interrupted downloads and failed writes leave the previous store snapshot in place. Portal summaries continue to show the time of the last successful import when a later refresh fails. The same transaction refreshes the [public catalog index](product-catalog.md), which groups entries and supports bounded search and listing queries. The first startup after upgrade backfills the index from an existing database.

Use a writable directory on a local filesystem that supports SQLite locking. Mount the directory, including its SQLite WAL and shared-memory sidecar files, into both processes when using containers. Give the non-root runtime account write access. The image includes an initial `/catalog` mount point. Run a separate worker from the same image by overriding the entry point to `/usr/local/bin/ploos-commerce` and supplying `feeds schedule`. Use an approved SQLite-aware backup or a consistent offline copy taken after stopping both processes, and test restore. Set the portal database path to the shared file to enable public product discovery. Check migration time and available disk space on a database copy before upgrading a large catalog.

## Troubleshooting

- **HTTP 400**. Confirm the exact shop ID and query string, plus gzip support through any upstream gateway.
- **Untrusted URL or address**. Confirm the HTTPS source and every legitimate redirect host. Configure exact public hostnames and verify public DNS resolution.
- **Invalid feed**. Confirm Google Merchant RSS 2.0 with the `http://base.google.com/ns/1.0` namespace. Each item needs a unique ID within the store, title, description, product and image URLs, availability, and a decimal price plus a three-letter currency. An empty feed is rejected to protect the previous snapshot.
- **Transport failure**. Timeouts and temporary HTTP failures (408, 429 and 5xx) retry with exponential backoff. Validation errors and untrusted hosts fail the attempt immediately.
- **Size limit**. Compare the encoded and decoded sizes and entry count with the configured limits before increasing them.
- **Stale catalog**. Compare the last attempt with the last successful import in `feeds status`. Verify the worker is running and both processes use the same database path and have access to its directory.

CI uses local XML fixtures and simulated HTTP responses. It does not request store feeds.

The [separate live CatTees qualification](production-qualification.md#acceptance-test-commands) uses two live imports with disposable storage. It is excluded from CI.
