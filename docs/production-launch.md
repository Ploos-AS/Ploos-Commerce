# Production launch and merchant readiness

The production portal is `https://commerce.ploos.no`. See the [production qualification procedure](production-qualification.md) for exact commands and the verified Ploos Deploy capability boundary. Ploos AS operates the brands, designs and product discovery pages. For storefronts governed by the European Spreadshirt terms, sprd.net AG is the contractual seller. Spreadshop provides checkout, payment handling, production, shipping, and order support. Verify each storefront and its customer terms before enabling its purchase links. [Norwegian customer terms](https://service.spreadshirt.com/hc/no/articles/115000991325-Betingelser-vilk%C3%A5r)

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

Use the [production manifest](../deploy/ploos-deploy.production.example.json) with the pinned Ploos Deploy CLI for plan and render review. The Commerce runtime override publishes the operator-selected port on `127.0.0.1`, sets the [runtime policy](../deploy/portal-container-policy.json), and keeps the network owned by the Commerce project. The [host Caddy site](../deploy/Caddyfile.production.example) routes `commerce.ploos.no` to the same loopback port.

- [ ] Approve the Compose and host Caddy lifecycle on Forseti. Record the verified image, effective configuration, worker settings and last-known-good release.
- [ ] Confirm Docker Engine 28 or newer, available capacity, an unallocated loopback port and the existing host Caddy listeners. Verify the effective port binding and both `/healthz` and `/readyz` before opening the Caddy route.
- [ ] Verify persistent SQLite storage and the portal's non-root user, restart, log and resource policy. Rehearse backup, restore and rollback before activation.
- [ ] Verify the scheduled worker on the same catalog, successful import and enabled export freshness, then validate public HTTPS and merchant readiness from outside the host. This applies only when the worker and exports are separately authorized.

## Scheduled worker

Use [the systemd service example](../deploy/ploos-commerce-feeds.service.example) on the approved Docker host. It runs the same approved image as the portal, with 0.5 vCPU, a 512 MiB hard memory cap and 128 process slots. The worker imports configured sources and regenerates enabled merchant exports after each batch. Use a worker network with allowed outbound HTTPS. The worker publishes no host ports.

- Set `COMMERCE_IMAGE` and `COMMERCE_CATALOG_VOLUME` in `/etc/ploos-commerce/worker-runtime.env` to the reviewed digest and existing rendered volume name. Verify both with Docker before enabling the service.
- Configure `COMMERCE_CATALOG_DB=/catalog/commerce.sqlite3`, `FEED_IMPORT_INTERVAL`, the verified source URLs and `FEED_TRUSTED_HOSTS` in `/etc/ploos-commerce/worker.env`. The usual starting interval is six hours, subject to the freshness thresholds and upstream agreement. Set `MERCHANT_FEED_CONFIG` when using exports, `GOMEMLIMIT=384MiB` and `GOMAXPROCS=1`.
- Run one scheduler per shared catalog. Run a validated one-shot import before enabling the service. Inspect `feeds status` and `merchant diagnostics` after a scheduled cycle. Monitor absent imports and expiring exports, because a running scheduler can still have upstream failures.

For Live Product Catalog v0.3, use the [v0.3 upgrade and manual import procedure](live-product-catalog-v0.3.md#forseti-qualification-and-upgrade).

## Upgrade from v0.1 to Merchant Readiness v0.2

1. Review the [release notes](../CHANGELOG.md) and the existing rendered Compose configuration. Stage both approved GHCR digests locally and save the v0.1 Compose files. Use the existing project and file order in the `compose` Bash array described in the [production qualification procedure](production-qualification.md). Record the catalog volume identity, and review the merged settings with `"${compose[@]}" config` before making changes.
2. Confirm the worker is inactive and disabled. Keep `MERCHANT_FEED_CONFIG` unset, or leave every profile disabled in an existing config. Stop the v0.1 portal and create the offline, checksummed volume backup described below.
3. Preflight v0.2 using the v0.1 environment and an isolated restored volume. Use a separate Compose project and a free loopback port for preflight. Compare `ploos-commerce products stats` with the v0.1 baseline, run SQLite `PRAGMA integrity_check`, check `/healthz` and `/readyz`, open a representative product at its stable URL, and confirm a 404 from `/feeds/pinterest/cattees.csv`. Clear the preflight before updating production.
4. Change the image digest in the reviewed Compose configuration. Use the existing project, catalog volume and loopback binding `127.0.0.1:18093`. Retain the existing host Caddy route. Run `"${compose[@]}" up -d --no-build --pull never --wait --wait-timeout 90`. Check loopback health, then verify public HTTPS, canonical URLs, seller disclosures and catalog pages. Expect merchant readiness to report blockers while Pinterest is disabled.
5. If health or catalog checks fail, reapply the v0.1 configuration and digest using the rollback procedure below. Keep scheduled imports and public exports disabled throughout.

## Backup, restore and rollback

1. Record the current image digest, reviewed manifest, proxy configuration, worker configuration and volume identity. On the approved operator host, stop the scheduled worker with `sudo systemctl stop ploos-commerce-feeds.service` and run `"${compose[@]}" stop commerce-portal` using the reviewed Compose files to quiesce the portal before an offline volume backup. Back up the entire SQLite directory as a unit, including any WAL sidecars and the merchant configuration and artifacts. A single database file copied while a writer is active may omit committed data.
2. Store the backup off-host using the approved encrypted retention policy. Record its checksum and the exact application version. Keep the last known working deployment configuration.
3. Test restores into an isolated volume. Verify checksum, volume ownership for the non-root image user, SQLite `PRAGMA integrity_check`, representative product detail and import status. Restart a disposable portal against that copy, check `/healthz` and `/readyz`, and regenerate exports before serving them if they are expired or the configuration changed.
4. To roll back, stop feed writes and withdraw or switch the Caddy route. Load the previously approved Compose files and reapply with `"${compose[@]}" up -d --no-build --pull never --wait --wait-timeout 90`. Keep the recorded project name and retain its catalog volume. If the older image cannot read the current schema, restore its matching pre-upgrade backup into a separate volume and attach the reviewed rollback volume. Preserve the upgraded data for investigation. Confirm health, public pages, seller links and feed freshness before switching traffic back. Keep the worker stopped when automated imports are disabled.


After quiescing the scheduled worker and other admin/import writers, capture the current catalog baseline via `docker exec "$approved_portal_container" ploos-commerce products stats > "$backup_dir/baseline-stats.json"` before stopping the portal. Confirm no writers can change data between this capture and the offline archive. Use a private backup directory and `umask 077` for all files.

For an offline backup, the following uses an operator-approved, locally staged Alpine helper image. Set `helper_image` to its digest, `source_volume` to the reviewed volume name, and `backup_dir` to a writable absolute host path. Run only after stopping catalog writers and quiescing the portal.

```sh
docker volume inspect "$source_volume"
docker run --rm --pull=never --network none \
  --mount "type=volume,source=$source_volume,target=/catalog,readonly" \
  --mount "type=bind,source=$backup_dir,target=/backup" \
  "$helper_image" tar -C /catalog -czf /backup/commerce-catalog.tar.gz .
(cd "$backup_dir" && sha256sum commerce-catalog.tar.gz > commerce-catalog.tar.gz.sha256)
```

Run the [offline backup verifier](production-readiness-v0.5.md#offline-backup-and-restore-verification) against the archive, checksum and baseline before restoring. After verifying the checksum and archive contents, restore to an existing, empty, isolated volume whose name is in `restore_volume`. Inspect the volume before extraction and review the restored file ownership with the portal image’s runtime account.

```sh
(cd "$backup_dir" && sha256sum -c commerce-catalog.tar.gz.sha256)
test "$source_volume" != "$restore_volume"
docker volume inspect "$restore_volume"
docker run --rm --pull=never --network none \
  --mount "type=volume,source=$restore_volume,target=/catalog" \
  --mount "type=bind,source=$backup_dir,target=/backup,readonly" \
  "$helper_image" sh -ec 'test -z "$(ls -A /catalog)"; tar -C /catalog -xzf /backup/commerce-catalog.tar.gz'
```
