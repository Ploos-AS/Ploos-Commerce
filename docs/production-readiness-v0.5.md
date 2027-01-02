# v0.5 — Production Readiness & Store Activation

This is the next development milestone after Commerce Admin v0.4. It does not
declare the portal production-ready or change production configuration.

| Step | Scope | Completion evidence |
| --- | --- | --- |
| 1. External smoke check | Public pages, canonical URLs, sitemaps, health, readiness, unauthenticated admin protection, optional private Pinterest route | Unit fixtures, container CI and a retained JSON report from the actual deployment |
| 2. Verified rollout | Forseti runtime and image identity, Caddy and existing volume, pre-upgrade backup and isolated restore | Operator-approved [upgrade and rollback procedure](production-upgrade-v0.4.md), live report and signed-off rollback evidence |
| 3. CatTees pilot | [Pilot activation](cattees-pilot-activation.md): confirm seller, source, market, checkout and actual catalog before enabling public offers | Approved snapshot, counts, representative price/availability comparison |
| 4. Remaining stores | [Multi-store onboarding](multi-store-onboarding-v0.5.md): onboard DogTees, DinoTees, FunShirt, FreshTeez, BackSwing, DiveSite, HackShop and Cacotopia individually | Verified store settings and approved import per store; no assumed feed URL |
| 5. Merchant readiness | [Per-store merchant publication review](merchant-publication-review-v0.5.md), account/platform approval and private exports before publication | Current readiness evidence and explicit operator authorization per platform |
| 6. Operational monitoring | [Private monitoring collector and alert rules](operational-monitoring-v0.5.md), catalog age and failures, backup health, availability and alert routing | Tested alerts, recovery rehearsal and recorded operator ownership |

See [release qualification](release-qualification-v0.5.md) for the final source/image evidence and production decision checklist.

The portal is a discovery and administration layer, not the checkout seller.
Keep automated imports and public merchant feeds disabled until their separate
activation gates are satisfied. No account approval is inferred from a local
catalog or a syntactically valid export.

## Forseti host preflight

Run this read-only command on the approved host using an operator account with
access to the standard local Docker socket. It does not connect over SSH, use
a remote Docker context, start or stop containers, or modify Caddy, systemd,
the catalog, or merchant settings. It compares an existing container against
the policy in `deploy/portal-container-policy.json`.

Populate the variables from the reviewed deployment record; never treat the
current running image as approved merely because it is running. Use the
image configuration ID (`sha256:…`), not a mutable tag or registry manifest
digest, and the full Git commit from its recorded OCI revision label. Record
the approved catalog volume and actual loopback port; do not assume 18093 is
in use. Select admin mode for the release being inspected.

```sh
# Identify the candidate container without printing environment variables.
docker ps --format '{{.Names}} {{.Image}} {{.Ports}}'

# Set approved_container, approved_volume, approved_image_id,
# approved_revision, approved_port and approved_admin_mode from the release record.
umask 077
python3 scripts/qualification/host_preflight.py \
  --expect-host forseti --container "$approved_container" \
  --catalog-volume "$approved_volume" --expect-image-id "$approved_image_id" \
  --expect-revision "$approved_revision" --port "$approved_port" \
  --expect-admin "$approved_admin_mode" > host-preflight.json
```

The report covers 23 assertions when container inspection succeeds:
host/Docker/Caddy identity and state, the known worker service/timer/container,
running image and OCI revision, container health and user, loopback port and
bridge, catalog volume/path, expected admin credential path, zero import interval and public-merchant configuration,
resource limits and restart/log policy. Configuration failures and unavailable
queries are failures, not approval. The report deliberately excludes raw
Docker inspect output, environment values, credentials, stderr and host paths.
The script assumes a Linux host using the documented standard local Docker
socket and host Caddy systemd service. It requires Python 3.9 or later.

Run on the reviewed current release before a change window and on the new
release after activation (with that release's approved image and revision).
If the engine is below the documented 28+ requirement, or a legacy image
lacks its recorded OCI revision, treat it as a blocker for this qualification;
do not upgrade Docker or relabel an image automatically.

A PASS is not production approval. Verify daemon direct-routing settings,
actual network reachability, effective Caddy routing and external TLS,
other scheduled writers, credential ownership, host capacity, catalog
integrity and isolated backup/restore independently. Use the
[external smoke check](#external-smoke-check) and the
[upgrade and rollback procedure](production-upgrade-v0.4.md).

## Offline backup and restore verification

Follow the [approved backup procedure](production-launch.md#backup-restore-and-rollback)
during the change window. Stop scheduled imports and ensure no active admin
import or other writer can change the catalog before capturing baseline stats.
Use the approved running portal to record `ploos-commerce products stats`,
then stop the portal and all remaining writers before archiving the **entire**
catalog volume. Record the approved image, revision and configuration with
the baseline and checksum. A checksum from an untrusted source is not a
signature or proof of backup provenance.

From a trusted checkout on a verification host (Python 3.9+ with SQLite
including FTS5), run:

```sh
umask 077
python3 scripts/qualification/backup_verify.py \
  --archive "$backup_dir/commerce-catalog.tar.gz" \
  --checksum "$backup_dir/commerce-catalog.tar.gz.sha256" \
  --baseline-stats "$backup_dir/baseline-stats.json" \
  --catalog-db commerce.sqlite3 \
  --require-admin-state --admin-credential .commerce-admin-password \
  > "$backup_dir/backup-verification.json"
```

Use the actual reviewed relative database and credential paths. For a
pre-admin release omit the last two admin-specific options; if an admin DB
exists in that backup it is still inspected. Use a private, approved
encrypted scratch filesystem (set `TMPDIR` before running) with room for
the archive and isolated SQLite copies; configure `--max-expanded-mib`
if required (default 2048 MiB). The verifier stages the checksum-verified
archive privately, checks all tar member names/types and archive bounds,
then opens only copies of catalog and optional admin SQLite databases,
including committed WAL contents. It checks schema and integrity, source
and index/group counts, and exact baseline counts, plus admin-state counts
and optional credential-file privacy. It never extracts directly into a
production volume and never reports product payloads or credential contents.
A nonzero exit blocks use of that backup until resolved.

This is a backup integrity gate, not permission to restore or switch
traffic. Rehearse the documented restore on a separately named, empty
volume, compare representative products and prices, verify admin login and
existing jobs where enabled, backend health/readiness and no unintended
public merchant feeds. Confirm file ownership and mode, retained backup,
prior immutable image and reviewed Compose configuration separately.
The disposable CI fixtures exercise same-image rollback and admin-enabled
restoration; qualify the actual previous image and target host in the
approved change window. Keep the source volume unchanged.

## External smoke check

From an independent network with ordinary TLS trust, after confirming whether
Commerce Admin should be enabled:

```sh
python3 scripts/qualification/portal_smoke.py \
  --expect-admin enabled --expect-private-pinterest > portal-smoke.json
```

Use `--expect-admin disabled` before enabling the admin credential. The optional
Pinterest assertion checks only the documented CatTees public CSV route; it
does not certify that every other merchant feed is disabled. Omit it only for
an explicitly approved public export deployment. A nonzero exit means at
least one check failed (or the command was invalid); inspect the JSON before
proceeding.

For a disposable local container or an approved loopback upstream, supply the
actual local port, e.g. `--origin http://127.0.0.1:18093 --allow-http-loopback`.
The canonical origin is still the production HTTPS origin unless explicitly
overridden. The script uses GET only, does not follow redirects, verifies TLS
on HTTPS, limits response bytes, and does not send credentials or save raw
bodies/cookies. It does not test authenticated actions, checkout, real feeds,
database contents, target-host backup, merchant eligibility, or product
prices. A passing report must not be substituted for those checks.

Run the deterministic tests with:

```sh
python3 -B -m unittest discover -s scripts/qualification -v
```
