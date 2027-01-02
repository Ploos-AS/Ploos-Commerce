# Operational monitoring — v0.5

Collect private operational metrics on Forseti; scrape them from Mimir over
the approved management network using an existing or separately provisioned
node_exporter textfile collector. No public portal metrics endpoint, Docker
socket exposure, automatic feed activation or new public firewall opening.

## Collection

The collector requires Python 3.11+ with SQLite. It reads the existing
catalog in SQLite read-only mode (schema v2, committed WAL visible), plus
fresh output from the existing `merchant diagnostics` command and an optional
offline backup verification report. Run it as an approved account with
access to the actual catalog directory including WAL/SHM and the private
operations records. Do not loosen catalog permissions or give node_exporter
access to the database. Only the collector output belongs in the textfile
directory.

Use the actual reviewed host path of the catalog volume and the running
portal's effective configuration. Do not guess a Docker volume path.
Use one collection every five minutes. For the initial rollout the
expected-store and expected-public-feed lists are empty until separately
approved; add `--expected-store cattees` after CatTees activation, and
`--expected-public-feed pinterest/cattees` only after authorization.
Repeat options for other approved stores/profiles. Keep this list independent
of the current application config so an accidental removal or publication
can be detected. Private profiles are not expected public feeds.

Example collection body for a supervised, non-overlapping timer, after
setting the variables from the approved host configuration:

```sh
set -eu
umask 077
# Private work directory and textfile directory must already exist.
diagnostics=$(mktemp "$private_work/merchant.XXXXXX")
output=$(mktemp "$textfile_dir/.commerce.XXXXXX")
trap 'rm -f "$diagnostics" "$output"' EXIT
timeout 30s docker exec "$approved_portal_container" \
  ploos-commerce merchant diagnostics > "$diagnostics"
# Example with no activated stores/public feeds; add approved expectations.
timeout 30s python3 scripts/qualification/commerce_metrics.py \
  --catalog-db "$catalog_db" --merchant-diagnostics "$diagnostics" \
  --backup-report "$latest_backup_report" \
  --backup-captured-at "$backup_capture_utc" > "$output"
chmod 0644 "$output"
mv -f "$output" "$textfile_dir/ploos-commerce.prom"
```

If no backup has been verified, omit both backup options; the collector
reports an unverified backup. Use the latest verification attempt and its
matching capture timestamp from the trusted backup record, not the time
the verifier was rerun. A PASS report does not prove off-host retention or
restore readiness. Verify these separately. Do not reuse stale diagnostics
on command failure. The temporary file has no .prom suffix; a failed
collection leaves the last complete metrics file intact, and the collector
timestamp alert detects it becoming stale. Ensure the textfile directory
is not writable by untrusted accounts. Schedule with an approved systemd
timer or equivalent, not the import scheduler.

The default catalog age threshold is 48 hours (portal default), backup
capture age seven days, and collection staleness 15 minutes. Match the
actual portal catalog age using `--catalog-max-age-seconds`; set
`--backup-max-age-seconds` to the approved retention/recovery policy.
These are proposed starting thresholds, not an established SLA.

## Mimir integration

Use the [alert rules](../deploy/monitoring/commerce-alerts.yml) with
Prometheus. They assume one Forseti node_exporter target with job label
`ploos-commerce-node` and a Blackbox job `ploos-commerce-blackbox` with
instance labels equal to the exact HTTPS health/readiness URLs. Adapt the
labels consistently if reusing existing jobs; do not duplicate scrapes.
Use the existing Blackbox HTTPS 2xx module with normal TLS verification.
Confirm both probes check the intended endpoint and do not follow an
unexpected redirect. Review actual WireGuard address, exporter bind
address, firewall allowlist and Alertmanager routing before installation.
No address or credentials are supplied by this repository.

Grafana panel queries (filter to the reviewed job):
- Catalog variants/groups by store: `ploos_commerce_catalog_products`,
  `ploos_commerce_catalog_groups`.
- Catalog age: `time() - ploos_commerce_catalog_import_timestamp_seconds`
  (filter expected stores and nonzero timestamps).
- Latest import failure, expected public feed serving and generation failure.
- Backup verification and age from capture; collector timestamp and
  external `probe_success`.

Validate rules with Prometheus 3.2.1's promtool:
```sh
cd deploy/monitoring
promtool check rules commerce-alerts.yml
promtool test rules commerce-alerts.test.yml
```

Before enabling alerts on production, verify successful collection,
textfile scrape and external probes, then rehearse stale/missing collector,
missing catalog, failed import, expired feed, unverified backup and
unexpected public configuration using disposable fixtures. Verify
Alertmanager delivery and recovery, assign an operator and document
maintenance windows. Never cause a production failure just to test an alert.

## Limits

Catalog metrics describe recorded import status and counts, not live seller
prices or actual stock. The age is time since import, not upstream content
age. Lock failures and failures before status persistence may not be
recorded; the collector does not read worker logs. Merchant serving is the
CLI's local diagnostic, not proof of external fetch or platform acceptance.
The unexpected-public metric checks enabled profiles in that same config,
not every possible HTTP route. Backup metrics rely on the supplied trusted
record, not a fresh archive integrity check. Missing metrics/collector
alerts and Blackbox availability are separate. Monitor disk capacity,
worker logs, restore rehearsals and alert routing with existing host
operations. Nothing here deploys node_exporter, Prometheus or Alertmanager.
