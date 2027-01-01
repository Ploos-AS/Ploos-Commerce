# Production upgrade and rollback

This procedure is for an approved change window. The v0.4 release PR does not deploy to Forseti.

## Prepare and activate

1. Build for linux/amd64 from the approved revision and pass it as a build argument.

   ```bash
   revision=$(git rev-parse HEAD)
   docker build --platform linux/amd64 --build-arg "SOURCE_REVISION=$revision" \
     --label "org.opencontainers.image.revision=$revision" -t "ploos-commerce:$revision" .
   ```

2. Stage the tested immutable image and the previous v0.3 image. Save the current effective Compose configuration and image digest. Confirm the existing catalog volume, loopback bind, CPU and memory caps and 128 PID limit. Confirm the systemd worker and timers are disabled and merchant feeds are unconfigured.
   Run the [Forseti host preflight](production-readiness-v0.5.md#forseti-host-preflight) against the approved current deployment before stopping writers. Retain its report, resolve blockers, and repeat against the new approved image after activation. The preflight does not replace backup and restore qualification.
3. Stop the portal and writers, then use the checksummed [offline backup and restore procedure](production-launch.md#backup-restore-and-rollback) for the entire catalog volume. Retain the baseline product statistics and run the [offline backup verifier](production-readiness-v0.5.md#offline-backup-and-restore-verification) before touching the restore volume. Verify on an isolated restore with v0.4: `products integrity`, `products stats`, a representative public product URL and its price, health/readiness, and a merchant feed HTTP 404. Confirm the CatTees entries, groups and prices against the v0.3 baseline.
4. Provision the [administrator credential](admin-authentication.md#administrator-authentication) with the reviewed volume name and v0.4 image. Add the following override after the existing approved Compose files. Set `approved_image` to the immutable v0.4 digest, and use the existing production Compose Bash array and review directory.

   ```bash
   jq -n --arg image "$approved_image" '{services:{"commerce-portal":{
     image:$image,environment:{COMMERCE_ADMIN_PASSWORD_FILE:"/catalog/.commerce-admin-password"}
   }}}' > "$review_dir/compose.admin.override.json"
   upgraded=("${compose[@]}" -f "$review_dir/compose.admin.override.json")
   "${upgraded[@]}" config --format json
   "${upgraded[@]}" up -d --no-build --pull never --wait --wait-timeout 90 commerce-portal
   curl -fsS http://127.0.0.1:18093/healthz
   curl -fsS http://127.0.0.1:18093/readyz
   curl -fsS https://commerce.ploos.no/readyz
   "${upgraded[@]}" exec -T commerce-portal ploos-commerce products integrity
   "${upgraded[@]}" exec -T commerce-portal ploos-commerce products stats
   test "$(curl -sS -o /dev/null -w '%{http_code}' https://commerce.ploos.no/feeds/pinterest/cattees.csv)" = 404
   ```

5. Verify existing public pages and the catalog in an ordinary browser, then sign in at `https://commerce.ploos.no/admin`. Use the [onboarding procedure](store-onboarding.md). Keep scheduled imports disabled.

## External verification

After the reviewed upgrade, run the read-only [external smoke check](production-readiness-v0.5.md#external-smoke-check) from outside Forseti with `--expect-admin enabled --expect-private-pinterest`. Retain its JSON report with the release evidence; investigate any failed assertion before proceeding with store activation. This complements, rather than replaces, the authenticated and backup/restore checks above.

## Rollback

The catalog keeps its v0.3 schema version, with an additive override table. The older image can read the source records, queues and visibility policies are v0.4 behavior. If any admin overrides or onboarding occurred, restore the checksummed pre-upgrade backup to an isolated replacement volume for rollback. This avoids publishing previously hidden groups and keeps the upgraded data available for diagnosis. Reuse the previous Compose configuration and pinned v0.3 image. Retain any replacement-volume override with the active rollback configuration. Verify SQLite integrity, catalog counts, health, readiness, representative product pages, and the disabled merchant route before restoring public traffic.
