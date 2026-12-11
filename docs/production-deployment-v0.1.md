# Ploos Commerce Production Deployment v0.1

Manual first deployment to Forseti. Caddy serves `commerce.ploos.no` and proxies to `127.0.0.1:18093`. Port 18092 is reserved for Ploos Core. The portal can launch with an empty catalog. The release omits `MERCHANT_FEED_CONFIG` from both containers.

**Hold before starting containers.** Forseti's Docker Engine 26.1.5 is below the merged production guide's minimum of 28. On earlier engines, peers on the same layer-2 segment can reach ports published to localhost. Have the host operator perform the engine upgrade under the existing maintenance procedure and confirm bridge NAT with direct routing disabled. The engine upgrade affects other Forseti applications and is outside these Commerce commands. [Production qualification](production-qualification.md#host-and-public-ingress-preflight) · [Docker port publishing](https://docs.docker.com/engine/network/port-publishing/#publishing-ports)

Run sections 1–5, then complete the backup and restore rehearsal in section 10 before opening ingress in sections 6–8. Stage the feed worker independently.

Before host writes, confirm the availability of Bash, Python 3 on the build workstation, and jq, curl, dig, nc and sqlite3 where the commands call them. Record operator approval for the digest, project ownership, Compose lifecycle, disk and rollback. Confirm the intended local filesystem and free space under both the application path and Docker data root. Use Forseti's established maintenance lock when running startup, proxy changes, backup and rollback. Confirm the backup window, encrypted off-host destination, retention and isolated restore before opening ingress. Public activation also needs approved DNS and a working TLS path. Feed qualification and merchant eligibility are separate from ingress approval. [Operator guide](production-preflight-v0.1.md) · [Qualification report](qualification-report.md)

## 1. Build or retrieve the immutable image

On an approved build workstation with Git, Docker Buildx, Python 3, jq and access to the source repositories and registry, start a Bash shell. Confirm Forseti's architecture with `ssh -o StrictHostKeyChecking=yes forseti uname -m`. Enter the corresponding Docker platform below. Confirm provenance against the release record before reusing any digest.

```bash
set -euo pipefail
umask 077
work=$(mktemp -d)
revision=adcc1b13ca42d3bfc54d8559d97f4dd7c46d00c4
repo=ghcr.io/ploos-as/ploos-commerce
git clone https://github.com/Ploos-AS/Ploos-Commerce.git "$work/commerce"
cd "$work/commerce"
git checkout --detach "$revision"
test -z "$(git status --porcelain)"
read -r -p 'Forseti platform (linux/amd64 or linux/arm64): ' platform
case "$platform" in linux/amd64|linux/arm64) ;; *) exit 1 ;; esac
read -r -p 'Approved sha256 digest (empty to build and publish): ' digest
if [[ -z "$digest" ]]; then
  docker buildx build --platform "$platform" --tag "$repo:$revision" --push \
    --metadata-file "$work/image-metadata.json" .
  digest=$(jq -er '."containerimage.digest"' "$work/image-metadata.json")
fi
[[ "$digest" =~ ^sha256:[a-f0-9]{64}$ ]]
image="$repo@$digest"
docker buildx imagetools inspect "$image"
```

The publish branch requires approved GHCR write access. For retrieval, verify the displayed digest and platform or use the approved build record for a single-platform manifest. Forseti needs pull access under the root Docker identity if the package is private.

## 2. Render and package the reviewed production configuration

If the approved build workstation needs the pinned renderer, build it from a clean checkout using a compatible Go toolchain and the approved source repository:

```bash
git clone https://github.com/Ploos-AS/Ploos-Deploy.git "$work/deploy-source"
git -C "$work/deploy-source" checkout --detach 90c9ac1ece10675d6c9d5fa51c9a08eb77a0a17e
test -z "$(git -C "$work/deploy-source" status --porcelain)"
(cd "$work/deploy-source" && go build -trimpath -o "$work/ploos-deploy" ./cmd/ploos-deploy)
printf '%s\n' "$work/ploos-deploy"
```

In the same workstation shell, enter the absolute path to the trusted Ploos Deploy binary built from commit `90c9ac1ece10675d6c9d5fa51c9a08eb77a0a17e`. The CLI runs on the workstation for plan and render. Forseti uses operator-managed Compose.

```bash
read -r -p 'Absolute path to the approved ploos-deploy binary: ' deploy_bin
test -x "$deploy_bin"
sha256sum "$deploy_bin"
"$deploy_bin" version
release="$work/release"
jq --arg image "$image" '
  .image = $image | .host_port = 18093 | .merchant_config_on_volume = false
' deploy/production-values.example.json > "$work/values.json"
# Enter only verified contacts, retention and complete storefront tuples, if available.
"${EDITOR:-vi}" "$work/values.json"
jq -e --arg image "$image" '
  .image == $image and .host_port == 18093 and .merchant_config_on_volume == false
' "$work/values.json"
python3 -B scripts/qualification/prepare.py "$work/values.json" "$release"
"$deploy_bin" app plan "$release/commerce-production.json" > "$release/plan.json"
review_sha=$(jq -er .review_sha256 "$release/plan.json")
"$deploy_bin" app render "$release/commerce-production.json" --expect-sha256 "$review_sha" > "$release/render.json"
"$deploy_bin" app drift "$release/commerce-production.json" --expect-sha256 "$review_sha" |
  jq -e '.drift == false'
jq -jr .compose "$release/render.json" > "$release/compose.json"
printf '%s  %s\n' "$(jq -er .plan.compose_sha256 "$release/plan.json")" "$release/compose.json" |
  sha256sum -c

jq '
  .services["commerce-portal"] |=
    (.cpus = 0.5 | .mem_limit = 536870912 | .memswap_limit = 536870912 | .pids_limit = 128)
  | .volumes.catalog = {
      name: "ploos-app-ploos-commerce_catalog",
      driver: "local",
      driver_opts: {type: "none", o: "bind", device: "/srv/ploos-apps/ploos-commerce/catalog"}
    }
' "$release/compose.production.override.json" > "$release/compose.forseti.override.json"

sed -e 's|/etc/ploos-commerce/|/etc/ploos-apps/ploos-commerce/v0.1/|g' \
    -e 's/--cpus=1 /--cpus=0.5 /' \
    deploy/ploos-commerce-feeds.service.example > "$release/ploos-commerce-feeds.service"
install -m 0600 "$work/values.json" "$release/values.json"
docker compose -p ploos-app-ploos-commerce -f "$release/compose.json" \
  -f "$release/compose.forseti.override.json" config --format json > "$release/compose.effective.json"
jq . "$release/qualification.json"
jq . "$release/compose.effective.json"
(
  cd "$release"
  sha256sum -- *.json Caddyfile worker.env worker-runtime.env ploos-commerce-feeds.service > SHA256SUMS
)
sha256sum "$release/SHA256SUMS"
staging=$(ssh -o StrictHostKeyChecking=yes forseti 'umask 077; mktemp -d /tmp/ploos-commerce-v01.XXXXXXXX')
scp -o StrictHostKeyChecking=yes "$release/"* "forseti:$staging/"
printf 'Forseti staging directory %s\n' "$staging"
```

The Forseti override retains the merged readiness probe, restart policy and rotating logs. It applies the supplied caps per container and keeps the Compose volume name the worker expects, backed by the supplied storage path. A running portal and worker can together use up to one CPU and 1 GiB. Retain the `SHA256SUMS` hash in the change record over a trusted channel.

## 3. Install and verify the deployment configuration

On Forseti, open a root Bash shell with `sudo -i`. All subsequent Forseti blocks run in that shell, so Docker has the required privileges. These commands assume a fresh Commerce project. If a Compose container, network, volume, config directory or catalog already exists, stop and reconcile ownership before applying a change.

```bash
set -euo pipefail
umask 077
test "$(hostname -s)" = forseti
config=/etc/ploos-apps/ploos-commerce
release="$config/v0.1"
app_root=/srv/ploos-apps/ploos-commerce
catalog="$app_root/catalog"
project=ploos-app-ploos-commerce
volume="${project}_catalog"
port=18093
read -r -p 'Forseti staging directory printed by scp step: ' staging
read -r -p 'Approved SHA256SUMS file hash: ' release_hash
[[ "$release_hash" =~ ^[a-f0-9]{64}$ ]]
test -d "$staging"
test ! -e "$release"
test ! -L "$release"
install -d -m 0750 "$config"
install -d -m 0700 "$release"
for file in SHA256SUMS values.json qualification.json commerce-production.json plan.json render.json \
  compose.json compose.production.override.json compose.forseti.override.json compose.effective.json \
  worker.env worker-runtime.env Caddyfile ploos-commerce-feeds.service; do
  install -m 0600 "$staging/$file" "$release/$file"
done
printf '%s  %s\n' "$release_hash" "$release/SHA256SUMS" | sha256sum -c
(cd "$release" && sha256sum -c SHA256SUMS)

image=$(jq -er '.image' "$release/values.json")
compose=(docker compose -p "$project" -f "$release/compose.json" -f "$release/compose.forseti.override.json")
docker pull "$image"
docker image inspect "$image" --format 'id={{.Id}} os={{.Os}} arch={{.Architecture}} user={{.Config.User}}'
"${compose[@]}" config --format json | jq -e --arg image "$image" --arg volume "$volume" --arg catalog "$catalog" '
  .services["commerce-portal"] as $p
  | ($p.image == $image and ($p.environment | has("MERCHANT_FEED_CONFIG") | not))
    and ($p.ports | length == 1 and .[0].host_ip == "127.0.0.1" and
         (.[0].published | tostring) == "18093" and .[0].target == 8080)
    and (($p.cpus | tonumber) == 0.5 and ($p.mem_limit | tonumber) == 536870912
         and ($p.memswap_limit | tonumber) == 536870912 and $p.pids_limit == 128)
    and (.networks.frontend.internal != true and .networks.frontend.external != true)
    and (.volumes.catalog.name == $volume and .volumes.catalog.driver_opts.device == $catalog)
'
if grep -q '^MERCHANT_FEED_CONFIG=' "$release/worker.env"; then exit 1; fi
```

## 4. Prepare persistent storage and start Compose

Use rootful Docker with the standard UID mapping for these storage commands. Check `docker info --format '{{json .SecurityOptions}}'` first. If user namespace remapping is in use, resolve the correct host ownership with the operator before applying. Confirm both filesystem space and inode availability. Confirm no stopped Docker container reserves TCP 18093.

```bash
engine=$(docker version --format '{{.Server.Version}}')
dpkg --compare-versions "$engine" ge 28.0.0
docker_root=$(docker info --format '{{.DockerRootDir}}')
findmnt --target "$docker_root"
df -hT "$docker_root" /srv
df -ih "$docker_root" /srv
test -z "$(ss -H -lnt "sport = :$port")"
test -z "$(docker ps -aq --filter "label=com.docker.compose.project=$project")"
test -z "$(docker network ls -q --filter "label=com.docker.compose.project=$project")"
docker volume ls -q | awk -v name="$volume" '$0 == name { found=1 } END { exit found }'
docker ps -aq | xargs -r docker inspect |
  jq -se --arg port "$port" '
    [ .[][]? | .HostConfig.PortBindings // {} | .[]?[]? | select(.HostPort == $port) ] | length == 0
  '
test ! -e "$catalog"
test ! -L "$catalog"
uid=$(docker run --rm --pull=never --network none --entrypoint /bin/sh "$image" -c 'id -u')
gid=$(docker run --rm --pull=never --network none --entrypoint /bin/sh "$image" -c 'id -g')
test "$uid" -ne 0
install -d -m 0750 "$app_root"
install -d -o "$uid" -g "$gid" -m 0750 "$catalog"
findmnt --target "$catalog"
stat -c '%a %u:%g %n' "$catalog"
"${compose[@]}" up -d --no-build --pull never --wait --wait-timeout 90
```

## 5. Verify local health and isolation

```bash
test "$("${compose[@]}" port commerce-portal 8080)" = "127.0.0.1:$port"
portal_id=$("${compose[@]}" ps -q commerce-portal)
docker inspect "$portal_id" | jq -e --arg volume "$volume" '
  .[0] | .HostConfig.NanoCpus == 500000000 and .HostConfig.Memory == 536870912
    and .HostConfig.MemorySwap == 536870912 and .HostConfig.PidsLimit == 128
    and .HostConfig.RestartPolicy.Name == "unless-stopped" and .Config.StopTimeout == 30
    and .HostConfig.LogConfig.Type == "local" and .State.Health.Status == "healthy"
    and any(.Mounts[]; .Type == "volume" and .Name == $volume and .Destination == "/catalog" and .RW)
'
test "$(docker volume inspect --format '{{index .Options "device"}}' "$volume")" = "$catalog"
"${compose[@]}" exec -T commerce-portal sh -ec 'test "$(id -u)" -ne 0; test -w /catalog; ls -ldn /catalog'
local_origin="http://127.0.0.1:$port"
curl --noproxy '*' -fsS "$local_origin/healthz" | grep -Fx ok
curl --noproxy '*' -fsS "$local_origin/readyz" | grep -Fx ready
curl --noproxy '*' -fsS "$local_origin/products" >/dev/null
"${compose[@]}" exec -T commerce-portal ploos-commerce products stats
test "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' "$local_origin/feeds/google/cattees.xml")" = 404
```

From a peer on Forseti's layer-2 segment and separately from outside the host network, check direct access using every relevant reachable Forseti address. Enter raw IPv6 addresses without brackets. Any successful TCP connection to 18093 blocks ingress.

```bash
command -v nc >/dev/null
read -r -p 'Verified Forseti network address: ' forseti_address
test -n "$forseti_address"
if nc -vz -w 5 -- "$forseti_address" 18093; then
  printf 'Direct connection to the Commerce backend succeeded\n' >&2
  exit 1
fi
```

## 6. Back up and stage the Caddyfile

Review the actual unit and its imports first. The commands append the generated first-install site block to the root Caddyfile. Use them only if the operator approves that layout, the unit uses the Caddyfile adapter with `systemctl reload caddy`, and the effective config has no existing Commerce site. If Forseti requires a site include, edit through that layout with the operator and record the affected files for rollback.

```bash
systemctl show caddy -p ActiveState -p ExecStart -p ExecReload -p User
systemctl cat caddy
ss -lnt '( sport = :80 or sport = :443 )'
read -r -p 'Absolute active root Caddyfile path from the unit: ' caddyfile
caddyfile=$(realpath -e -- "$caddyfile")
test -f "$caddyfile"
before="$release/Caddyfile.before"
test ! -e "$before"
caddy adapt --adapter caddyfile --config "$caddyfile" > "$release/caddy-before.json"
jq -e '[.. | objects | .host? // empty | .[]? | select(. == "commerce.ploos.no")] | length == 0' \
  "$release/caddy-before.json"
cp -a -- "$caddyfile" "$before"
printf '%s\n' "$caddyfile" > "$release/caddy-root-path"
candidate=$(mktemp -- "$(dirname "$caddyfile")/.commerce-v01.XXXXXXXX")
cp --preserve=all -- "$before" "$candidate"
{ printf '\n'; cat "$release/Caddyfile"; printf '\n'; } >> "$candidate"
```

Inspect the full effective configuration for catch-all or wildcard routes and use the Caddy service's actual environment and permissions for validation if the unit supplies them. Keep Caddy configuration changes serialized with the host operator.

## 7. Validate before applying and reloading

```bash
caddy validate --adapter caddyfile --config "$candidate"
caddy adapt --adapter caddyfile --config "$candidate" |
  jq -e 'any(.. | objects; .dial? == "127.0.0.1:18093")'
cmp -s -- "$caddyfile" "$before"
sha256sum "$candidate" | awk '{print $1}' > "$release/caddy-installed.sha256"
mv -T -- "$candidate" "$caddyfile"
if ! caddy validate --adapter caddyfile --config "$caddyfile" || ! systemctl reload caddy; then
  restore=$(mktemp -- "$(dirname "$caddyfile")/.commerce-restore.XXXXXXXX")
  cp --preserve=all -- "$before" "$restore"
  mv -T -- "$restore" "$caddyfile"
  caddy validate --adapter caddyfile --config "$caddyfile"
  systemctl reload caddy
  exit 1
fi
systemctl is-active caddy
journalctl -u caddy -n 50 --no-pager
```

## 8. Verify public DNS and HTTPS

Run from outside Forseti after the DNS operator has applied the approved records. Confirm authoritative responses match the approved destination. Verify every advertised address family. Certificate validation uses the normal trust store.

```bash
set -euo pipefail
domain=commerce.ploos.no
for ns in $(dig +short NS ploos.no); do
  for rr in A AAAA CNAME; do
    dig @"$ns" +norecurse +noall +comments +answer +authority "$domain" "$rr"
  done
done
redirect=$(curl --noproxy '*' -fsS --max-time 20 -o /dev/null -w '%{redirect_url}' "http://$domain/")
test "$redirect" = "https://$domain/"
curl --noproxy '*' -fsS --max-time 20 "https://$domain/" >/dev/null
curl --noproxy '*' -fsS --max-time 20 "https://$domain/healthz" | grep -Fx ok
curl --noproxy '*' -fsS --max-time 20 "https://$domain/readyz" | grep -Fx ready
if dig +noall +answer "$domain" A | awk '$4 == "A" {found=1} END {exit !found}'; then
  curl -4 --noproxy '*' -fsS --max-time 20 "https://$domain/readyz" | grep -Fx ready
fi
if dig +noall +answer "$domain" AAAA | awk '$4 == "AAAA" {found=1} END {exit !found}'; then
  curl -6 --noproxy '*' -fsS --max-time 20 "https://$domain/readyz" | grep -Fx ready
fi
curl --noproxy '*' -fsS --max-time 20 "https://$domain/stores" >/dev/null
curl --noproxy '*' -fsS --max-time 20 "https://$domain/products" >/dev/null
test "$(curl --noproxy '*' -sS --max-time 20 -o /dev/null -w '%{http_code}' "https://$domain/feeds/google/cattees.xml")" = 404
```

## 9. Stage scheduled imports and keep exports disabled

Install the reviewed unit without enabling it. The worker uses the same named catalog volume and approved image as the portal. The six-hour schedule runs a batch immediately and then waits six hours after completion. Once live validation and an authorized one-shot import pass, enable the scheduler. Exports remain disabled because both processes lack `MERCHANT_FEED_CONFIG`. The merged scheduler can generate configured exports after each batch once a separately reviewed release enables them. [Feed operator guide](spreadshop-feeds.md) · [Merchant exporter guide](merchant-feeds.md)

```bash
unit=ploos-commerce-feeds.service
test ! -e "/etc/systemd/system/$unit"
install -o root -g root -m 0644 "$release/$unit" "/etc/systemd/system/$unit"
systemd-analyze verify "/etc/systemd/system/$unit"
systemctl daemon-reload
systemctl show "$unit" -p ActiveState -p UnitFileState
```

When authorized to test the supplied CatTees source, run the real feed validator with the worker's network path and configuration. This uses the feed URL supplied in the repository, which is distinct from the storefront URL. Stop on HTTP 403 or any other validation failure and leave the worker disabled. Record the response and coordinate access with Spreadshop through its normal channels.

```bash
worker=(docker run --rm --init --pull=never --env-file "$release/worker.env"
  --mount "type=volume,src=$volume,dst=/catalog"
  --cpus=0.5 --memory=512m --memory-swap=512m --pids-limit=128
  --security-opt=no-new-privileges --entrypoint /usr/local/bin/ploos-commerce "$image")
"${worker[@]}" feeds validate cattees
```

After source and storefront market review and approval to populate the live catalog, run this separately. Stop if validation, import or review fails. Check that the output reports an actual successful import before starting the service.

```bash
"${worker[@]}" feeds validate cattees
"${worker[@]}" feeds import cattees
"${compose[@]}" exec -T commerce-portal ploos-commerce feeds status
systemctl enable --now ploos-commerce-feeds.service
journalctl -u ploos-commerce-feeds.service -n 50 --no-pager
```

## 10. Configure and verify backups

Install an offline snapshot command under the Commerce configuration directory. Run it under the same lifecycle lock during the approved window. It pauses the portal and any active scheduler, captures the full catalog and reviewed release files, and resumes services that it paused even if archiving fails. Use the site's approved backup service to invoke this command and transfer the resulting archives and checksums to encrypted off-host storage. Until that service, destination and retention are supplied and tested, this provides a local snapshot only.

```bash
install -d -m 0700 "$app_root/backups"
install -m 0700 /dev/null "$config/backup-v0.1"
cat > "$config/backup-v0.1" <<'BASH'
#!/usr/bin/env bash
set -euo pipefail
umask 077
config=/etc/ploos-apps/ploos-commerce
release="$config/v0.1"
app_root=/srv/ploos-apps/ploos-commerce
unit=ploos-commerce-feeds.service
compose=(docker compose -p ploos-app-ploos-commerce -f "$release/compose.json" -f "$release/compose.forseti.override.json")
backup=$(mktemp -d "$app_root/backups/$(date -u +%Y%m%dT%H%M%SZ).XXXXXXXX")
worker_was_active=0
portal_was_running=0
resume() {
  local result=$?
  if (( portal_was_running )); then
    if ! "${compose[@]}" up -d --no-build --pull never --wait --wait-timeout 90; then
      printf 'Portal restart failed after backup\n' >&2
      exit 1
    fi
  fi
  if (( worker_was_active )); then systemctl start "$unit" || result=1; fi
  exit "$result"
}
trap resume EXIT
if systemctl is-active --quiet "$unit"; then
  worker_was_active=1
  systemctl stop "$unit"
fi
running_portal=$("${compose[@]}" ps -q --status running commerce-portal)
if [[ -n "$running_portal" ]]; then
  portal_was_running=1
  "${compose[@]}" stop commerce-portal
fi
catalog_users=$(docker ps -q --filter volume=ploos-app-ploos-commerce_catalog)
test -z "$catalog_users"
tar --numeric-owner -C "$app_root" -czf "$backup/catalog.tar.gz" catalog
tar --numeric-owner -C "$config" -czf "$backup/release.tar.gz" v0.1
(
  cd "$backup"
  sha256sum catalog.tar.gz release.tar.gz > SHA256SUMS
  sha256sum -c SHA256SUMS >&2
)
printf '%s\n' "$backup"
BASH
"$config/backup-v0.1"
```

For an isolated restore rehearsal, use a trusted copy retrieved from the approved off-host backup destination. This check uses the host `sqlite3` CLI and a one-off CLI container on the restored copy. Review the archive listings before extracting. Retain the restored copy and evidence under the approved retention policy.

```bash
read -r -p 'Directory containing the retrieved archives and SHA256SUMS: ' backup
(cd "$backup" && sha256sum -c SHA256SUMS)
tar -tzf "$backup/catalog.tar.gz"
tar -tzf "$backup/release.tar.gz"
restore=$(mktemp -d "$app_root/restore.XXXXXXXX")
tar --numeric-owner -xzf "$backup/catalog.tar.gz" -C "$restore"
tar --numeric-owner -xzf "$backup/release.tar.gz" -C "$restore"
(cd "$restore/v0.1" && sha256sum -c SHA256SUMS)
sqlite3 -readonly "$restore/catalog/commerce.sqlite3" 'PRAGMA integrity_check;' | grep -Fx ok
restore_image=$(jq -er .image "$restore/v0.1/values.json")
docker pull "$restore_image"
docker run --rm --pull=never --network none --env-file "$restore/v0.1/worker.env" \
  --mount "type=bind,src=$restore/catalog,dst=/catalog" \
  --entrypoint /usr/local/bin/ploos-commerce "$restore_image" products stats
```

Start a disposable portal with no network publication and check it from inside the container. The container is removed on exit and the restored data remains available for inspection.

```bash
(
  restored_portal=$(docker run -d --pull=never --network none \
    --cpus=0.5 --memory=512m --memory-swap=512m --pids-limit=128 \
    -e PORTAL_ORIGIN=https://commerce.ploos.no -e COMMERCE_CATALOG_DB=/catalog/commerce.sqlite3 \
    --mount "type=bind,src=$restore/catalog,dst=/catalog" "$restore_image")
  trap 'docker stop "$restored_portal" >/dev/null; docker rm "$restored_portal" >/dev/null' EXIT
  for attempt in {1..15}; do
    if docker exec "$restored_portal" wget -q -O - http://127.0.0.1:8080/readyz | grep -Fx ready; then
      break
    fi
    sleep 1
  done
  docker exec "$restored_portal" wget -q -O - http://127.0.0.1:8080/healthz | grep -Fx ok
  docker exec "$restored_portal" wget -q -O - http://127.0.0.1:8080/readyz | grep -Fx ready
)
```

Check representative product details if the snapshot contains products. Confirm backup success, off-host transfer and restore evidence before ingress. [Backup and rollback guide](production-launch.md#backup-restore-and-rollback)

## 11. Roll back the first deployment

On Forseti in a root Bash shell, under the same maintenance lock, disable the worker if installed, withdraw the Commerce route, and stop the portal. The Caddy restore is conditional on the current file matching the installed release checksum. If another operator changed that file, remove the exact Commerce block through the approved Caddy workflow and validate the complete config before reloading. Keep the persistent catalog, image and release files for investigation. Coordinate any DNS reversal separately.

```bash
set -euo pipefail
config=/etc/ploos-apps/ploos-commerce
release="$config/v0.1"
compose=(docker compose -p ploos-app-ploos-commerce -f "$release/compose.json" -f "$release/compose.forseti.override.json")
if [[ -f /etc/systemd/system/ploos-commerce-feeds.service ]]; then
  systemctl disable --now ploos-commerce-feeds.service
fi
if [[ -s "$release/caddy-installed.sha256" ]]; then
  caddyfile=$(cat "$release/caddy-root-path")
  before="$release/Caddyfile.before"
  if ! cmp -s -- "$caddyfile" "$before"; then
    printf '%s  %s\n' "$(cat "$release/caddy-installed.sha256")" "$caddyfile" | sha256sum -c
    restore=$(mktemp -- "$(dirname "$caddyfile")/.commerce-rollback.XXXXXXXX")
    cp --preserve=all -- "$before" "$restore"
    caddy validate --adapter caddyfile --config "$restore"
    mv -T -- "$restore" "$caddyfile"
  fi
  caddy validate --adapter caddyfile --config "$caddyfile"
  systemctl reload caddy
fi
"${compose[@]}" stop commerce-portal
"${compose[@]}" ps -a
docker volume inspect ploos-app-ploos-commerce_catalog
ss -lnt 'sport = :18093'
```

If a previous Commerce installation is discovered, use its independently verified release, prior Caddy route and matching backup with the existing project. For a schema-incompatible downgrade, restore the previous snapshot to a separate catalog directory and review the prior portal and worker mount together before resuming writes. No previous production release or schema compatibility evidence was supplied for v0.1. [Prior-release rollback procedure](production-preflight-v0.1.md#5-backup-restore-and-rollback)
