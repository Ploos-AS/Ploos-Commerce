# Production launch and merchant readiness

The production portal is `https://commerce.ploos.no`. Ploos AS operates the brands, designs and product discovery pages. For storefronts governed by the European Spreadshirt terms, sprd.net AG is the contractual seller. Spreadshop provides checkout, payment handling, production, shipping, and order support. Verify each storefront and its customer terms before enabling its purchase links. [Norwegian customer terms](https://service.spreadshirt.com/hc/no/articles/115000991325-Betingelser-vilk%C3%A5r)

The public pages identify Ploos AS using its published organisation number and registered business address. Confirm the commerce and privacy inboxes with the operator before configuring them. The portal links buyers to the applicable seller’s policies, terms and order support. [Ploos AS register record](https://virksomhet.brreg.no/en/oppslag/enheter/931173723)

## Readiness report

Run the CLI using the same public settings and SQLite path as the production portal and worker:

```sh
ploos-commerce merchant readiness
ploos-commerce merchant readiness --json --platform google
ploos-commerce merchant readiness --live --json
```

The default report is offline. It reads the existing catalog without applying migrations, checks configured source allowlists and latest import status, inspects local product data and tests representative catalog lookups, and dry-runs the configured exporters without publishing feeds. A blocker produces exit status 1 after findings are written. Warnings cover checks that require manual review or affect some entries. JSON uses schema version 1 and may contain additional finding codes in later releases.

`--live` probes the production homepage and one sample product page through public HTTPS. The probe checks a trusted TLS response, the homepage canonical URL, configured verification tags, and whether the sampled portal page contains the imported price and currency. It does not contact storefronts, checkout, or verification APIs. Compare live seller prices, delivery information, item variant, image quality, and checkout currency per market as part of the manual review.

Set `READINESS_GOOGLE_REVIEW_REFERENCE`, `READINESS_PINTEREST_REVIEW_REFERENCE`, `READINESS_MICROSOFT_REVIEW_REFERENCE` or `READINESS_META_REVIEW_REFERENCE` to an internal review reference only after reviewing that account, domain, actual seller, intended feature and market. The reference is not printed. A recorded review and a current public feed remove the missing-evidence blocker for that platform. Eligibility still depends on the platform’s account and product review. Use `--platform` when preparing one platform at a time.

## Merchant platforms

| Platform | Review before submission |
| --- | --- |
| Google Merchant Center | Verify and claim the actual store. Product, checkout and account details must match that storefront and seller. Google expects direct purchase on the claimed store, so claiming `commerce.ploos.no` does not cover linked Spreadshop product pages or checkout. Use the seller’s authorised storefront setup if the model qualifies. [Store requirements](https://support.google.com/merchants/answer/12160471), [verification](https://support.google.com/merchants/answer/11586344), [checkout domains](https://support.google.com/merchants/answer/14994242) |
| Pinterest Catalogs | Confirm the account can claim the storefront domain and that the site, product links, shipping, refunds and seller disclosures meet retail catalog requirements. Confirm that the third-party checkout arrangement qualifies for the intended Pinterest program. Pinterest’s Verified Merchant Program has additional shop and conversion requirements. [Retail catalogs](https://help.pinterest.com/en/business/article/before-you-get-started-with-catalogs), [domain claims](https://help.pinterest.com/en/business/article/claim-your-website), [Verified Merchant Program](https://help.pinterest.com/en/business/article/verified-merchant-program) |
| Microsoft Merchant Center | Verify the destination URL with the allowed method and check that feed links fall within its scope. Confirm seller account ownership and secure checkout. If Microsoft considers the portal an aggregator, its direct-seller link and seller-name rules apply. The current TSV targets verified storefront profiles. Review the aggregator workflow separately if it applies. [Store verification](https://github.com/MicrosoftDocs/Advertising/blob/main/advertising/msa-help/hlp_BA_CONC_BMC_Intro.md), [product attributes](https://github.com/MicrosoftDocs/Advertising/blob/main/advertising/msa-help/hlp_BA_CONC_AboutBingMerchantCenterCatalogFile.md) |
| Meta Commerce Manager | Confirm ownership or authorisation for the represented business and storefront domain, available markets and the chosen catalog or Shops feature. A website-checkout CSV does not establish eligibility for Shops, on-platform checkout or merchant payouts. Use the actual seller’s business information in the review. [Commerce eligibility](https://www.facebook.com/business/help/2347002662267537), [offsite onboarding](https://developers.facebook.com/docs/facebook-business-extension/fbe/get-started/commerce-onboarding) |

The [merchant exporter guide](merchant-feeds.md) covers market configuration and each feed format. Keep product destinations on the verified Spreadshop storefronts. Portal verification tags prove only what is configured or present on the portal, and the platform determines whether a claim is accepted.

## Ploos Deploy and Caddy

Use [the production manifest template](../deploy/ploos-deploy.production.example.json) for plan and render review. It declares a digest-pinned portal service, a persistent named SQLite volume, a health probe, an external proxy network and an approval-gated TLS ingress request for `commerce.ploos.no`. Replace the all-zero digest with the approved, already staged image digest and confirm the external network name with Ploos Edge. Set verified public settings as literal environment values. The portal and worker need the same store configuration; keep credentials outside manifest review output. If exporting feeds, put the reviewed merchant configuration on the shared volume and set `MERCHANT_FEED_CONFIG` on both processes.

Use the installed Ploos Deploy version’s `app plan` and checksum-verified `app render` commands. Review the plan before using its review digest.

```sh
ploos-deploy app plan commerce-production.json > plan.json
review_sha="$(jq -er .review_sha256 plan.json)"
ploos-deploy app render commerce-production.json --expect-sha256 "$review_sha" > render.json
jq -jr .compose render.json > compose.json
```

Keep the approved plan and rendered bytes with the release record. The v1 manifest does not define container resource caps or execute proxy changes. The current Ploos Deploy execution path is a guarded pilot. Confirm that an approved production runtime path is available before applying the reviewed release. Keep the on-disk rendered artifact intact for drift and rollback checks.

[The production Caddy example](../deploy/Caddyfile.production.example) assumes Caddy is attached to the approved Docker proxy network and can resolve the rendered service alias. Confirm the alias before applying configuration. Check DNS, certificate issuance, the production canonical URL, intended public feed endpoints and the redirect from HTTP to HTTPS before sending traffic.

The Alpine image runs both binaries as its non-root account. The portal manifest sets a Go memory target of 256 MiB and one Go scheduler processor. The Go setting is a target, so enforce hard caps through the approved runtime controls before adding the Caddy route. For a Docker-managed runtime, an operator can use the following after resolving and verifying the actual container ID:

```sh
docker update --cpus 1 --memory 384m --memory-swap 384m --pids-limit 128 "$portal_container"
```

Reapply and inspect the hard caps after every container recreation. Start with these values and review CPU, memory, SQLite and request metrics on the target VPS. `/healthz` reports process liveness. `/readyz` checks that the configured catalog can be queried within one second, while an empty readable catalog is still operationally ready. The CLI separately checks whether it is suitable for a merchant launch.

## Scheduled worker

Use [the systemd service example](../deploy/ploos-commerce-feeds.service.example) on the approved Docker host. It runs the same approved image as the portal, with one CPU, a 512 MiB hard memory cap and 128 process slots. The worker imports configured sources and regenerates enabled merchant exports after each batch. Use a worker network with allowed outbound HTTPS. The worker publishes no host ports.

- Set `COMMERCE_IMAGE` and `COMMERCE_CATALOG_VOLUME` in `/etc/ploos-commerce/worker-runtime.env` to the reviewed digest and existing rendered volume name. Verify both with Docker before enabling the service.
- Configure `COMMERCE_CATALOG_DB=/catalog/commerce.sqlite3`, `FEED_IMPORT_INTERVAL`, the verified source URLs and `FEED_TRUSTED_HOSTS` in `/etc/ploos-commerce/worker.env`. The usual starting interval is six hours, subject to the freshness thresholds and upstream agreement. Set `MERCHANT_FEED_CONFIG` when using exports, `GOMEMLIMIT=384MiB` and `GOMAXPROCS=1`.
- Run one scheduler per shared catalog. Run a validated one-shot import before enabling the service. Inspect `feeds status` and `merchant diagnostics` after a scheduled cycle. Monitor absent imports and expiring exports, because a running scheduler can still have upstream failures.

## Backup, restore and rollback

1. Record the current image digest, reviewed manifest, proxy configuration, worker configuration and volume identity. Stop the worker and quiesce the portal before an offline volume backup. Back up the entire SQLite directory as a unit, including any WAL sidecars and the merchant configuration and artifacts. A single database file copied while a writer is active may omit committed data.
2. Store the backup off-host using the approved encrypted retention policy. Record its checksum and the exact application version. Keep the last known working deployment configuration.
3. Test restores into an isolated volume. Verify checksum, volume ownership for the non-root image user, SQLite `PRAGMA integrity_check`, representative product detail and import status. Restart a disposable portal against that copy, check `/healthz` and `/readyz`, and regenerate exports before serving them if they are expired or the configuration changed.
4. To roll back, stop feed writes and withdraw or switch the Caddy route. Restore the previously reviewed digest and configuration using the version’s approved release mechanism. If the older image cannot read the current schema, restore its matching pre-upgrade backup into a separate volume and attach the reviewed rollback volume. Preserve the upgraded data for investigation. Confirm health, public pages, seller links and feed freshness before switching traffic back and restarting the worker.


For an offline backup, the following uses an operator-approved, locally staged Alpine helper image. Set `helper_image` to its digest, `source_volume` to the reviewed volume name, and `backup_dir` to a writable absolute host path. Run only after stopping catalog writers and quiescing the portal.

```sh
docker volume inspect "$source_volume"
docker run --rm --pull=never --network none \
  --mount "type=volume,source=$source_volume,target=/catalog,readonly" \
  --mount "type=bind,source=$backup_dir,target=/backup" \
  "$helper_image" tar -C /catalog -czf /backup/commerce-catalog.tar.gz .
(cd "$backup_dir" && sha256sum commerce-catalog.tar.gz > commerce-catalog.tar.gz.sha256)
```

After verifying the checksum and archive contents, restore to an existing, empty, isolated volume whose name is in `restore_volume`. Inspect the volume before extraction and review the restored file ownership with the portal image’s runtime account.

```sh
(cd "$backup_dir" && sha256sum -c commerce-catalog.tar.gz.sha256)
docker volume inspect "$restore_volume"
docker run --rm --pull=never --network none \
  --mount "type=volume,source=$restore_volume,target=/catalog" \
  --mount "type=bind,source=$backup_dir,target=/backup,readonly" \
  "$helper_image" tar -C /catalog -xzf /backup/commerce-catalog.tar.gz
```
