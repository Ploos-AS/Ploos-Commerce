# Production Qualification v0.1

Target domain is `commerce.ploos.no`. Proposed host is `forseti`, documented by Ploos Deploy as `forseti.ousdal.net`. This is a qualification and review package. It does not authorise a production runtime, ingress, DNS or merchant account change.

## Render and review the configuration

From a trusted checkout, copy the [production values example](../deploy/production-values.example.json) to a private working location. Fill in the reviewed image digest and the operator-selected host port (an integer from 1024 to 65535). Values also cover public contact and privacy information, website-verification tokens, and all store and feed settings. Leave unverified store values empty. The only supplied live feed is the CatTees source. The renderer reports missing store fields and refuses incomplete storefront tuples.

```sh
release_parent="$(mktemp -d)"
cp deploy/production-values.example.json "$release_parent/values.json"
"${EDITOR:-vi}" "$release_parent/values.json"
release="$release_parent/review"
python3 -B scripts/qualification/prepare.py "$release_parent/values.json" "$release"
jq . "$release/qualification.json"
```

Output consists of the production plan input, a Compose runtime override, a host Caddy candidate, the worker environment files and qualification findings. The [merchant configuration template](../deploy/merchant.production.example.json) starts with every brand disabled and no export profiles. Enable individual profiles after verifying source market, the contractual seller, the storefront domain and the applicable platform rules. The manifest environment is literal and is included in review output. Keep credentials out of it.

### Verified Ploos Deploy command boundary

Use the previously qualified Ploos Deploy revision `90c9ac1ece10675d6c9d5fa51c9a08eb77a0a17e`. Its v1 manifest describes the image, project-owned network, readiness and catalog volume. It renders the network as an isolated bridge. The Commerce override configures a project-owned bridge that supports loopback publication and supplies the runtime policy. V1 provides planning and rendering for production and a separate executor for dedicated disposable pilots. [Ploos Deploy manifest contract](https://github.com/Ploos-AS/Ploos-Deploy/blob/90c9ac1ece10675d6c9d5fa51c9a08eb77a0a17e/docs/multi-service.md)

Use the trusted binary already installed for the qualification, and record its digest with the reviewed inputs:

```sh
deploy_bin="$(command -v ploos-deploy)"
sha256sum "$deploy_bin"
"$deploy_bin" version
"$deploy_bin" app plan "$release/commerce-production.json" > "$release/plan.json"
review_sha="$(jq -er .review_sha256 "$release/plan.json")"
"$deploy_bin" app render "$release/commerce-production.json" --expect-sha256 "$review_sha" > "$release/render.json"
"$deploy_bin" app drift "$release/commerce-production.json" --expect-sha256 "$review_sha"
jq -jr .compose "$release/render.json" > "$release/compose.json"
printf '%s  %s\n' "$(jq -er .plan.compose_sha256 "$release/plan.json")" "$release/compose.json" | sha256sum -c
compose=(docker compose -p ploos-app-ploos-commerce -f "$release/compose.json" -f "$release/compose.production.override.json")
"${compose[@]}" config --format json > "$release/compose.effective.json"
```

The pinned CLI cannot manage the production lifecycle with the loopback mapping and runtime limits. Production remains gated on approval of the operator-managed Compose and host Caddy workflow. Review and retain digests for the effective Compose configuration, override and Caddy site as well as the Ploos Deploy plan. Review the sole host binding, volume identity, image digest and limits before approving the release.

For an explicitly provisioned, dedicated disposable Linux pilot, an operator can rehearse the current CLI’s actual `deploy`, `status`, `stop` and `start` commands with a separate internal-network manifest. This exercises pilot scope only. It does not exercise Forseti, Caddy ingress or public storefront egress. Use an already reviewed pilot directory, matching scope, Docker daemon ID and pilot label. Stage the exact image digest on that daemon before applying.

```sh
jq '.name = "ploos-commerce-qualification"
  | del(.services["commerce-portal"].environment.MERCHANT_FEED_CONFIG)' \
  "$release/commerce-production.json" > "$release/pilot.json"
"$deploy_bin" app plan "$release/pilot.json" > "$release/pilot-plan.json"
pilot_sha="$(jq -er .review_sha256 "$release/pilot-plan.json")"
"$deploy_bin" app render "$release/pilot.json" --expect-sha256 "$pilot_sha"
# Stop here until the disposable pilot and digest have been approved.
"$deploy_bin" app deploy "$release/pilot.json" --pilot-dir "$pilot_dir" --apply --expect-sha256 "$pilot_sha"
"$deploy_bin" app status "$release/pilot.json" --pilot-dir "$pilot_dir"
"$deploy_bin" app stop "$release/pilot.json" --pilot-dir "$pilot_dir" --apply --expect-sha256 "$pilot_sha"
"$deploy_bin" app start "$release/pilot.json" --pilot-dir "$pilot_dir" --apply --expect-sha256 "$pilot_sha"
```

## Host and public ingress preflight

Run these read-only checks from an approved operator account. Verify the SSH host key out of band and confirm the actual Docker and Caddy ownership and approved role of Forseti. The commands do not reserve ports or presume any listener is free.

```sh
getent hosts forseti.ousdal.net
getent ahosts commerce.ploos.no
ssh -o BatchMode=yes -o StrictHostKeyChecking=yes forseti.ousdal.net
hostname -f
uname -m
df -hT
free -h
ss -lntup
docker context show
docker version
docker compose version
docker ps --format '{{.Names}} {{.Ports}}'
systemctl status caddy --no-pager
systemctl cat caddy
journalctl --disk-usage
```

Select and record an unallocated TCP port after checking both the OS listeners and Docker mappings. Put that port in `host_port` before rendering. Repeat the check immediately before first startup and stop if Docker reports a bind conflict. Select and review a new port if needed. The portal listens on container port 8080. The runtime binds it only on `127.0.0.1`, and the generated site uses that same upstream. Verify that host Caddy owns the public HTTP and HTTPS listeners, can reach the loopback upstream, and has the expected firewall and certificate configuration. Require Docker Engine 28 or newer and verify that the bridge uses NAT with direct routing disabled. From an external host, verify that the application port is unreachable on Forseti’s network addresses. [Docker port publishing](https://docs.docker.com/engine/network/port-publishing/)

Confirm the authoritative DNS provider and edge destination with the operator. Inspect the current zone delegation and all existing records:

```sh
dig +short NS ploos.no
dig +noall +answer commerce.ploos.no A
dig +noall +answer commerce.ploos.no AAAA
dig +noall +answer commerce.ploos.no CNAME
dig @"$approved_authoritative_ns" +noall +answer commerce.ploos.no A
```

Prepare the exact proposed record with the approved edge destination. Use A and, if approved, AAAA records for assigned addresses, or a CNAME for an approved edge hostname. A CNAME cannot share its owner name with A or AAAA. Preserve previous records and TTLs for rollback. Use your provider’s approved change procedure only after production approval. This repository supplies no provider or IP assumption and does not issue DNS changes.

## Configuration installation and activation

The following commands are for the approved operator after a production execution path exists. Keep the image, manifest, Caddy site and runtime policy aligned with the reviewed release. Verify the actual existing volume name from the approved release, because the worker’s generated default is based on the reviewed Compose project name.

Stage and verify the reviewed image digest. Confirm that the project identity is either unused or belongs to the recorded Commerce release. Set `host_port` to the reviewed value and use the same Compose files for each operation.

```sh
docker image inspect "$approved_image" --format '{{.Id}} {{.Config.User}}'
"${compose[@]}" up -d --no-build --pull never --wait --wait-timeout 90
"${compose[@]}" port commerce-portal 8080
curl --fail --silent --show-error "http://127.0.0.1:$host_port/healthz"
curl --fail --silent --show-error "http://127.0.0.1:$host_port/readyz"
```

Confirm Docker reports exactly `127.0.0.1:$host_port`. Verify the volume mounted at `/catalog` is the same one configured for the worker before installing or enabling it. On a first install, Compose creates the volume at startup.

```sh
docker volume inspect "$approved_catalog_volume"
sudo install -d -m 0750 /etc/ploos-commerce
sudo install -m 0640 "$release/worker.env" /etc/ploos-commerce/worker.env
sudo install -m 0640 "$release/worker-runtime.env" /etc/ploos-commerce/worker-runtime.env
sudo install -m 0644 deploy/ploos-commerce-feeds.service.example /etc/systemd/system/ploos-commerce-feeds.service
sudo systemd-analyze verify /etc/systemd/system/ploos-commerce-feeds.service
sudo systemctl daemon-reload
```

If exports are enabled, install the reviewed merchant config into the shared volume as the image’s non-root user. This initial-install command refuses to replace an existing config. Review subsequent updates and their effects on published feeds separately.

```sh
docker run --rm -i --pull=never --network none \
  --mount "type=volume,src=$approved_catalog_volume,dst=/catalog" \
  --entrypoint sh "$approved_image" -ec '
    umask 077
    test ! -e /catalog/merchant-config.json
    temp=$(mktemp /catalog/.merchant-config.XXXXXX)
    cat > "$temp"
    mv "$temp" /catalog/merchant-config.json
  ' < "$reviewed_merchant_config"
```

Initialise SQLite by starting the approved portal with its configured catalog path, or by running the CLI with the database mounted. Merchant Readiness v0.2 keeps the scheduled worker disabled and public merchant feeds unconfigured by default. The following import and scheduler steps apply only after separate operator authorization for automated imports. Validate and import one configured feed before starting the scheduler.

```sh
docker exec "$approved_portal_container" ploos-commerce products stats
docker exec "$approved_portal_container" ploos-commerce feeds validate cattees
docker exec "$approved_portal_container" ploos-commerce feeds import cattees
docker exec "$approved_portal_container" ploos-commerce feeds status
docker exec "$approved_portal_container" ploos-commerce merchant readiness --json
sudo systemctl enable --now ploos-commerce-feeds.service
journalctl -u ploos-commerce-feeds.service -n 50 --no-pager
```

The production portal environment must match the worker’s feed URLs and trusted hosts for these CLI commands and readiness checks. If network policy allows source requests only from the worker, use a bounded one-shot worker invocation after checking that the scheduler is stopped:

```sh
docker run --rm --pull=never --env-file /etc/ploos-commerce/worker.env \
  --mount "type=volume,src=$approved_catalog_volume,dst=/catalog" \
  --cpus=0.5 --memory=512m --memory-swap=512m --pids-limit=128 \
  --entrypoint /usr/local/bin/ploos-commerce "$approved_image" feeds import cattees
```

The production values renderer places source trust settings in both runtime environments. Its six-hour default schedules imports and configured merchant exports after each batch. Review freshness deadlines, egress, failure reports and resource headroom before enabling the service.

### Restart, resource, shutdown and log contract

The [portal runtime policy](../deploy/portal-container-policy.json) specifies one CPU, a 384 MiB hard memory and swap ceiling, 128 process slots, restart unless explicitly stopped, and a 30-second stop timeout. The application drains HTTP requests for up to 10 seconds after SIGTERM. The worker has its own 512 MiB cap, a 45-second Docker stop budget, and systemd supervised restart. The portal health check is independent of checkout and merchant availability. The readiness check verifies access to the configured SQLite catalog.

Ploos Deploy v1 does not express hard resource caps, restart settings, stop timeout or the per-container log driver. The generated Compose override applies these settings. Verify the running container against the runtime policy before enabling ingress. A Go memory target in the manifest is advisory. Logging defaults to the rotating Docker local driver for the portal, and the optional worker uses the systemd journal. Confirm host journal and proxy retention separately, and publish only verified request-log retention. Inspect after recreation:

```sh
docker inspect "$approved_portal_container" | jq '.[0] | {
  user: .Config.User, stop_timeout: .Config.StopTimeout, memory: .HostConfig.Memory,
  memory_swap: .HostConfig.MemorySwap, cpus: .HostConfig.NanoCpus, pids: .HostConfig.PidsLimit,
  restart: .HostConfig.RestartPolicy, logs: .HostConfig.LogConfig, mounts: .Mounts, health: .State.Health
}'
docker logs --tail 50 "$approved_portal_container"
journalctl -u ploos-commerce-feeds.service --since today --no-pager
```

### Caddy and HTTPS

Integrate the generated site into the existing host Caddy configuration and validate the effective file. Confirm the loopback upstream responds before reloading with the host’s documented method. For a host using the Caddy admin endpoint, use these commands.

```sh
caddy adapt --adapter caddyfile --config "$release/Caddyfile" --validate >/dev/null
sudo caddy validate --adapter caddyfile --config "$effective_caddyfile"
sudo caddy reload --adapter caddyfile --config "$effective_caddyfile"
curl --fail --show-error --silent -I https://commerce.ploos.no/
curl --fail --show-error --silent https://commerce.ploos.no/healthz
curl --fail --show-error --silent https://commerce.ploos.no/readyz
curl --show-error --silent -I http://commerce.ploos.no/
ploos-commerce merchant readiness --live --json
```

If the host disables Caddy’s admin endpoint, use the approved host reload procedure. An HTTPS error or unexpected redirect blocks production traffic until resolved. Verify the configured DNS result externally and avoid using insecure TLS flags.

## Acceptance test commands

Check the pinned CLI, effective Compose and Caddy upstream using `bash scripts/qualification/deployment.sh /absolute/path/to/ploos-deploy`. On disposable Docker, set `PLOOS_ACCEPT_DISPOSABLE=1` and add a locally built image as the second argument to exercise actual startup, the loopback binding and both endpoints. The test uses a unique project and removes its disposable catalog afterward. The CLI mode also compares the output to the checked-in render fixture. Hosted CI uses that exact artifact with `--fixture` because the Ploos Deploy repository is private. Refresh the fixture and its manifest checksum from the pinned CLI when changing the qualification manifest or sample values.

Run the fixture suite only on a disposable daemon. It creates isolated volumes, loads a fixture catalog and uses a Docker-assigned loopback port. It checks the homepage, nine brands, catalog browsing and filters, representative product detail, customer pages, discovery files, verification metadata, health, readiness, and an actual generated feed. It also checks non-root execution, restart and logging policy, graceful container stop, a blocked import with last-known-good data, persistent restart, archive restore and switching back from a candidate fixture. The same image is used for both sides unless a reviewed previous image is supplied, so the default test checks a **data rollback**, not an older-image migration. Existing malformed, gzip, merchant-format and atomic replacement tests continue to run in Go CI.

```sh
docker build -t ploos-portal:qualification .
PLOOS_ACCEPT_DISPOSABLE=1 bash scripts/qualification/acceptance.sh ploos-portal:qualification
# To check a compatible previously staged image as well:
PLOOS_ACCEPT_PREVIOUS_IMAGE="$reviewed_previous_image" PLOOS_ACCEPT_DISPOSABLE=1 \
  bash scripts/qualification/acceptance.sh ploos-portal:qualification
```

From an authorised machine with network access, run the separate live test. It sends `Accept-Encoding: gzip` to the known CatTees source twice, uses the real importer and SQLite, and compares source IDs and item group assignments. It reports URL syntax and verified storefront scope, source currency counts, and preserved detail prices. With the verified storefront settings, it requests a sample product page on that host. Set the explicitly approved comma-separated `PLOOS_QUAL_CATTEES_IMAGE_HOSTS` to check a sample product image. Platform crawler access and final checkout price still need separate confirmation. For the private generic merchant export subtest, set the verified `STORE_CATTEES_URL`, `STORE_CATTEES_SELLER`, `STORE_CATTEES_TERMS_URL`, and `PLOOS_QUAL_CATTEES_COUNTRY`, `PLOOS_QUAL_CATTEES_LANGUAGE`, and `PLOOS_QUAL_CATTEES_CURRENCY`. The test writes to disposable storage and never publishes or submits a merchant feed.

```sh
PLOOS_QUALIFY_LIVE=1 go test -tags livequalification -count=1 \
  -run '^TestLiveCatTeesQualification$' -v ./internal/feeds
```

## Backup, restore and rollback

Use the exact [offline backup and isolated restore commands](production-launch.md#backup-restore-and-rollback). Stop scheduled writes and quiesce the application before backup. Run the integrity and URL checks on the restored volume before using it anywhere else. Record plan and image digests, effective log configuration, scope, and the volume identity with a checksum of the backup.

Ploos Deploy has no `app rollback` command. In an approved disposable pilot with a healthy active release and unchanged service topology, an operator can propose the previous compatible manifest as a new reviewed data-neutral update. Inspect the prior release and database compatibility before asserting `--data-impact none`.

```sh
"$deploy_bin" app releases "$active_manifest" --pilot-dir "$pilot_dir"
"$deploy_bin" app plan-update "$previous_manifest" --pilot-dir "$pilot_dir" --data-impact none > rollback-review.json
rollback_sha="$(jq -er .runtime.update_review_sha256 rollback-review.json)"
# Apply only after reviewing the previous image, data impact and fresh review checksum.
"$deploy_bin" app update "$previous_manifest" --pilot-dir "$pilot_dir" --apply --expect-sha256 "$rollback_sha"
"$deploy_bin" app status "$previous_manifest" --pilot-dir "$pilot_dir"
```

A failed pilot operation requires inspection and possibly reconciliation. Preserve its journal, artifacts and volumes. Review `ploos-deploy app inspect-recovery MANIFEST --pilot-dir DIR` and the upstream pilot recovery flow before another apply. If an image cannot safely read the present schema, restore the matching database backup to an isolated volume and validate it before planning a reviewed recovery. A runtime rollback cannot revert SQLite changes by itself. Production rollback remains gated on approval of the Compose lifecycle. Use the saved Compose files and the steps in the launch runbook.
