# v0.5.0 release qualification

**Status: candidate procedure, not a deployment or approval.** v0.5.0
consolidates the production-readiness tools built after Commerce Admin v0.4.
The version string identifies the software; it does not certify a running
host, a storefront, or a merchant account.

## Source and image gate

1. Review the release PR, including the [changelog](../CHANGELOG.md),
   host preflight, backup/restore, onboarding, merchant review and monitoring.
2. Require all CI jobs to succeed: Python/configuration, Prometheus rules,
   Go formatting/vet/race/coverage/build/vulnerability scan, and the container
   job (smoke, disposable catalog/rollback, admin scale and Compose fixture).
   Coverage is reported, not a new minimum threshold. Review failures and
   findings; do not bypass a failing check.
3. After merge, require a successful **main push CI run for the exact commit**,
   including its image bundle upload. PR CI uses a candidate/merge revision;
   do not deploy an image from a PR or a different run. Record the run ID,
   attempt, commit and all job outcomes. A successful artifact upload alone
   is not a successful workflow.
4. Download the corresponding Actions artifact named
   `commerce-0.5.0-<commit>-<attempt>` from that run. It contains the exact
   tested Linux/amd64 image archive, image identity metadata, disposable
   smoke report and SHA256SUMS. Retain the bundle privately before its
   14-day Actions retention expires. No registry push, release tag, or
   production deployment is automatic.

On an approved staging host, in a private directory containing the bundle:

```sh
set -eu
sha256sum -c SHA256SUMS
# Set approved_revision and approved_image_id from the reviewed CI record.
jq -e --arg rev "$approved_revision" --arg id "$approved_image_id" \
  '.schema_version == 1 and .version == "0.5.0" and .revision == $rev
   and .image_id == $id and .platform == "linux/amd64"
   and .tag == ("ploos-commerce:" + $rev)' image.json
docker image load -i image.tar.gz
test "$(docker image inspect --format '{{.Id}}' "$approved_image_id")" = "$approved_image_id"
test "$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$approved_image_id")" = linux/amd64
test "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$approved_image_id")" = "$approved_revision"
test "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' "$approved_image_id")" = 0.5.0
test "$(docker image inspect --format '{{.Id}}' "ploos-commerce:$approved_revision")" = "$approved_image_id"
test "$(docker run --rm --network none --entrypoint /usr/local/bin/ploos-commerce "$approved_image_id" version)" = 0.5.0
```

Only load an archive from the reviewed trusted CI run; checksums detect
corruption but do not authenticate an untrusted artifact. The image ID is
the local image configuration ID, not a registry manifest digest. If
transferring via an approved registry, separately record the manifest
digest and verify the loaded configuration ID and revision. Never rebuild
from a mutable tag and assume it is the tested image. Review any upstream
base-image and dependency security findings; the current Go vulnerability
scan is not a comprehensive OS/container scan or a signed provenance claim.

## Operator rollout checklist

Keep all actual evidence private, dated and tied to the approved revision,
image ID, environment and configuration. Start with every item pending.

| Gate | Required evidence |
| --- | --- |
| Source/image | Exact main CI run, archive checksum, image identity, approved change window |
| Current host | Actual current version/image, Docker Engine 28+, host preflight, Caddy/TLS, private network reachability, reviewed volume, resource capacity |
| Recovery | Prior image and effective Compose, stopped writers, full checksummed offline backup, verifier PASS, isolated restore and rollback using the actual previous image |
| Candidate staging | v0.5.0 against restored catalog, counts and representative price/availability, authenticated admin if enabled, no unintended public exports |
| Activation | Explicit operator authorization; reviewed Compose and immutable image; retain source and backup volumes |
| Post-activation | Host preflight, integrity and stats, independent smoke report, browser/admin verification, unchanged intended feed visibility |
| Operations | Mimir collection and probes, alert delivery and recovery rehearsal, backup policy and named operator |
| Store pilot | Separate CatTees evidence and approval; no other store sign-off before pilot |
| Remaining stores | Individual verified source, seller, checkout, catalog and offer parity |
| Merchant | Private export review, per-profile publication authorization and actual platform acceptance tracked separately |

Use the [production readiness plan](production-readiness-v0.5.md) for
preflight and backup verification, and the [v0.4 upgrade
procedure](production-upgrade-v0.4.md) as the operational baseline.
Adapt its v0.3/v0.4 image references to the **actual** installed previous
release and the reviewed v0.5.0 image. Do not assume the old version,
catalog volume, admin mode, or port. Preserve an existing administrator
credential and admin state; do not re-provision credentials just to
upgrade. Use the actual reviewed Compose service and port. Review
effective configuration privately (it may contain secrets). Keep
automatic imports disabled and merchant configuration absent for the
initial deployment; stop other writers and do not activate stores in the
same change window. If the previous deployment differs from this policy,
resolve it explicitly before continuing.

If a gate fails, stop progression. Before traffic is switched, rehearse
restoring the full verified archive into a new volume and running the
actual previous image/configuration against it. After activation, use
the reviewed rollback procedure and restore the pre-change backup if
there is any possibility of changed data or incompatible state. Do not
delete the failed release volume or the prior image. Verify the restored
service and retain evidence. A source-level CI PASS does not replace
this rehearsal.

## Release decision

A candidate can be tagged as v0.5.0 only after the exact main revision
passes CI and its image bundle is retained and reviewed. Tagging does not
authorize deployment. Production readiness is a separate operator
decision after the host/recovery/activation/operations gates; storefront
and merchant activation remain independent. The release includes no
actual host evidence, store approvals, or merchant acceptance by default.
