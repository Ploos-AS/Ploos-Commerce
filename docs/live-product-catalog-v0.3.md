# Live Product Catalog v0.3

## CatTees pilot

On 2026-12-11, a normal HTTPS GET of the [configured CatTees feed](https://cattees.myspreadshop.no/1351016/products.rss?pushState=false&targetPlatform=google) returned HTTP 200 with no redirects, `application/rss+xml`, and gzip. The response was 156,295 bytes on the wire and 5,156,280 bytes after decoding. The cache reported an age of about 65 hours. Confirm feed freshness with the shop operator before relying on the observed stock and prices.

The RSS 2.0 response used the Google Merchant namespace. Both the direct HTTPS importer and the local-file importer committed 3,730 entries with distinct source IDs in 386 groups. All 3,730 entries had size and color values, NOK prices, and availability reported as in stock. Every entry supplied an HTTPS product URL on `cattees.myspreadshop.no` and an HTTPS image URL on `image.spreadshirtmedia.net`. The sampled product link included variant selectors and an `affiliateid` query parameter supplied by Spreadshop. Confirm the commercial arrangement with Spreadshop and Pinterest. A sampled product and image both returned HTTP 403 from the verification environment. Checkout, actual displayed offers, and image delivery require an authorized browser check. Feed contents also do not establish the contractual seller or its policies.

The portal can render imported offers independently of storefront configuration. A purchase link requires a complete storefront URL, seller and terms configuration and a product URL within that storefront's scope. Supply those details only after confirming the actual seller and applicable terms. Missing image URLs use the existing “Image unavailable” fallback. Stale offers are labelled as last imported or last reported. Prices come from the feed in its original currency.

## Onboard each store

Start with the [production values JSON template](../deploy/production-values.example.json). It has entries for CatTees, DogTees, DinoTees, FunShirt, FreshTeez, BackSwing, DiveSite, HackShop and Cacotopia. CatTees has the observed feed URL. The other eight feed URLs are pending. AIExhibition is outside the active directory.

1. Sign in to the authorized Spreadshop account and select the intended shop and source market. Copy the full Google product feed URL supplied by Spreadshop. If the account does not expose a feed, ask Spreadshop support for the official URL. Preserve the shop ID, path and query string as supplied.
2. Record the date, account-side shop identity, exact HTTPS feed hostname, and any authorized redirect hostname. Keep private credentials out of the repository, rendered Compose and operator reports. Check the real product destination, seller identity, terms, support, shipping, returns, language and currency in that market. Record the evidence in the store's `verification_reference`.
3. Fill that store's `feed_url` and confirmed storefront fields in a private copy of the JSON. Keep `merchant_config_on_volume` false. Review the rendered portal and worker environments. The renderer allowlists configured feed hosts. Add an exact host to `additional_trusted_feed_hosts` only after verifying an authorized redirect.
4. Validate and import one store at a time in disposable storage. Compare entry and group counts, currencies, import times, a few search results and variants, prices, image delivery and checkout links. Inspect changes before adopting the snapshot. Repeat for all nine stores. Leave the production scheduler disabled through manual qualification.

## Manual validation and import

Use these commands from an approved operator environment with network access authorized by Spreadshop. Here `ploos-commerce` is the v0.3 binary from the reviewed release image and `catalog_dir` is an isolated scratch directory with private permissions.

```bash
umask 077
catalog_dir=$(mktemp -d)
export COMMERCE_CATALOG_DB="$catalog_dir/commerce.sqlite3"
export STORE_CATTEES_FEED_URL='https://cattees.myspreadshop.no/1351016/products.rss?pushState=false&targetPlatform=google'
export FEED_TRUSTED_HOSTS=cattees.myspreadshop.no
unset MERCHANT_FEED_CONFIG FEED_IMPORT_INTERVAL

ploos-commerce feeds list
ploos-commerce feeds validate cattees
ploos-commerce feeds import cattees
ploos-commerce feeds status
ploos-commerce products stats
ploos-commerce products list --store cattees --limit 5
ploos-commerce products integrity
```

For an authorized download, review the result and any redirect before importing. This command requests gzip and preserves the received bytes so the CLI can enforce both compressed and decompressed size limits. If the endpoint returns a redirect, verify its destination before issuing a separate request. A denial is an access blocker. Use an operator-supplied official download from an authorized environment.

```bash
curl --fail --silent --show-error --proto '=https' --connect-timeout 10 \
  --max-time 45 --max-filesize 33554432 -H 'Accept-Encoding: gzip' \
  -D "$catalog_dir/cattees.headers" -o "$catalog_dir/cattees.feed" \
  -w 'HTTP %{http_code} %{content_type} %{size_download} bytes\n' "$STORE_CATTEES_FEED_URL" &&
grep -Eq '^HTTP/[^ ]+ 200( |[[:cntrl:]]|$)' "$catalog_dir/cattees.headers" &&
  ploos-commerce feeds validate-file cattees "$catalog_dir/cattees.feed" &&
  ploos-commerce feeds import-file cattees "$catalog_dir/cattees.feed"
ploos-commerce feeds status
ploos-commerce products integrity
```

Local input accepts plain RSS and gzip by file content. The explicit store slug determines where the snapshot is written. Verify provenance and match the file to the store before running the import. The file commands make no requests. A successful validation leaves SQLite untouched. Malformed, empty, oversized and duplicate-ID snapshots fail before replacement. A database failure rolls back replacement and leaves the last successful snapshot in place. Use `feeds status` to distinguish a new failed attempt from the last successful import.

For `untrusted_url`, review the exact source or redirect host and its authorized scope. For `http_status`, inspect the status and obtain an authorized export for denials. For `invalid_feed`, confirm a complete Google RSS response and check the reported item or field. For `size`, compare the encoded size, decoded size and entry count against existing limits before any adjustment. For a link missing from the portal, compare the imported product URL with the configured storefront and confirm the seller and terms.

## Forseti qualification and upgrade

Use the existing Docker Compose project, persistent catalog volume and loopback Caddy route. The portal image and importer share the existing SQLite schema with v0.1. Stage both immutable image digests and save the previous Compose configuration. Stop catalog writers and the portal before making the offline backup. Use the exact archive, checksum and restore commands in the [production runbook](production-launch.md#backup-restore-and-rollback).

Rehearse the upgrade against an isolated restore before switching images. Run `products integrity` and compare `products stats`, `/healthz`, `/readyz`, the representative product URL and the Pinterest feed 404. Apply the approved v0.3 digest using `"${compose[@]}" up -d --no-build --pull never --wait --wait-timeout 90` with the [reviewed Compose files and existing project](production-qualification.md#verified-ploos-deploy-command-boundary). Verify loopback and HTTPS through Caddy. Keep the scheduled worker stopped and public exports unconfigured.

After separate approval for each qualified store, run its first manual production import with the reviewed v0.3 digest and same catalog volume. Use the approved worker environment. For a local file, add a read-only bind mount of the authorized download at `/input/feed` and substitute `feeds import-file cattees /input/feed`.

```bash
docker run --rm --pull=never --env-file /etc/ploos-commerce/worker.env \
  --mount "type=volume,src=$approved_catalog_volume,dst=/catalog" \
  --cpus=0.5 --memory=512m --memory-swap=512m --pids-limit=128 \
  --entrypoint /usr/local/bin/ploos-commerce "$approved_image" feeds import cattees
```

In a local Linux/amd64 Alpine container at 0.5 vCPU, 512 MiB and 128 PIDs, importing the authorized CatTees download took 0.82 seconds of elapsed time. The importer used a fresh volume and a gzip copy of the decoded response. The import cgroup peaked at 62,050,304 bytes (59.2 MiB, including file cache), and the SQLite database grew to 16,289,792 bytes (15.5 MiB) after the importer closed. The import produced 3,730 variants in 386 groups and passed SQLite integrity. The local-file timing excludes download. A direct HTTPS import under the same limits took 0.96 seconds including retrieval and produced the same counts. These measurements reflect the local test host.

For a disposable sizing run, use those same limits, record elapsed time with the Alpine `time` command, and read `/sys/fs/cgroup/memory.peak` in the same cgroup after import on cgroup v2. Compare the SQLite file size before and after closing the CLI and note any WAL bytes if another connection remains open. Record product counts and repeat with each official source. A fixture or local container rehearsal cannot measure Forseti's performance or prove network access from that host.

A fixture rehearsal with the recorded v0.1 production image and staged environment passed upgrade, same-volume rollback and rollback from a separate checksummed restore. It retained the product URL, price and catalog counts, and SQLite integrity passed.

For rollback, stop imports, reapply the previous Compose files and image digest, and run the health, catalog and route checks. If the older image needs the previous catalog state, restore the matching backup to a separate empty volume and attach it using a reviewed override. Preserve the upgraded volume for diagnosis.

Only after approval to schedule imports, install the reviewed [systemd worker unit](../deploy/ploos-commerce-feeds.service.example). Set the staged digest and existing volume in `worker-runtime.env`. Put only qualified sources in `worker.env`, set `FEED_IMPORT_INTERVAL=6h`, and leave `MERCHANT_FEED_CONFIG` unset. The worker starts an import batch immediately when enabled.

```bash
sudo install -m 0644 deploy/ploos-commerce-feeds.service.example /etc/systemd/system/ploos-commerce-feeds.service
sudo systemctl daemon-reload
sudo systemctl enable --now ploos-commerce-feeds.service
sudo journalctl -u ploos-commerce-feeds.service -n 50 --no-pager
```

## Private Pinterest CSV

For a local test, copy the [merchant JSON template](../deploy/merchant.production.example.json) outside the production configuration. Enable a qualified brand, specify its verified brand and source market, and add an enabled `pinterest` feed named `cattees` with the corresponding `brands`, `country`, `language`, `currency`, `verified_host` and `seller` fields. Set `public: false` and keep its export directory private. Use the confirmed storefront settings in the CLI environment. See the [profile field guide](merchant-feeds.md#configure-the-worker-and-portal).

```bash
export MERCHANT_FEED_CONFIG="$catalog_dir/merchant.private.json"
ploos-commerce merchant generate pinterest/cattees &&
  ploos-commerce merchant download pinterest/cattees > "$catalog_dir/cattees.pinterest.csv" &&
  ploos-commerce merchant validate-pinterest-csv "$catalog_dir/cattees.pinterest.csv"
```

The download uses the current generated snapshot and works with a private profile. The observed CatTees image URLs contain literal commas and request 1000 × 1000 pixels. The current exporter excludes those URLs, and Pinterest documents a 1000 × 1500 minimum and an option to encode or remove commas in image addresses. Verify authorized image URLs, dimensions and access before changing image addresses or expecting an export from this source. Keep any successful test CSV private. Pinterest still requires confirmation of the actual seller and checkout model, the account and market, domain claim, checkout conversion tracking and policy coverage, and product and offer parity. [Pinterest retail catalog specifications](https://help.pinterest.com/en/business/article/before-you-get-started-with-catalogs) · [v0.2 eligibility review](merchant-readiness-v0.2.md#pinterest-decision)
