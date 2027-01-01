#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."

if [[ ${PLOOS_ACCEPT_DISPOSABLE:-} != 1 || $# != 1 ]]; then
  printf 'Usage on a disposable Docker daemon: PLOOS_ACCEPT_DISPOSABLE=1 bash %s LOCAL_IMAGE\n' "$0" >&2
  exit 2
fi
image=$1
scratch=$(mktemp -d)
volume="ploos-admin-scale-${scratch##*.}"
container="$volume-portal"
restored="$volume-restored"
cleanup() {
  local result=$?
  if ((result)); then docker logs "$container" >&2 || true; fi
  docker rm -f "$container" >/dev/null 2>&1 || true
  docker volume rm "$volume" "$restored" >/dev/null 2>&1 || true
  rm -r "$scratch"
}
trap cleanup EXIT
docker volume create "$volume" >/dev/null
# Public fixture credential. The volume and image used here are disposable.
printf '%s\n' '$argon2id$v=19$m=19456,t=2,p=1$Y29tbWVyY2UtZml4dHVyZQ$UiqiVf5jpvbrCcmZyVmvguXbolEoSIiZwx/1ojDdQxg' |
  docker run --rm -i --network none --pull=never -v "$volume:/catalog" --entrypoint sh "$image" \
    -ec 'umask 077; cat >/catalog/fixture-credential'
python3 - "$scratch/feed.gz" <<'PY'
import gzip
import sys

with gzip.GzipFile(sys.argv[1], "wb", mtime=0) as feed:
    feed.write(b'<rss xmlns:g="http://base.google.com/ns/1.0" version="2.0"><channel>')
    for n in range(50000):
        entry = f"""<item><g:id>variant-{n:05d}</g:id><g:item_group_id>group-{n // 4:05d}</g:item_group_id>
<title>Scale fixture {n // 4:05d}</title><description>Deterministic catalog entry</description>
<link>https://fixture.example.test/group/{n // 4}</link><g:image_link>https://fixture.example.test/image.jpg</g:image_link>
<g:price>199.00 NOK</g:price><g:availability>in stock</g:availability><g:google_product_category>Apparel</g:google_product_category>
<g:size>{n % 4}</g:size></item>"""
        feed.write(entry.encode())
    feed.write(b"</channel></rss>")
PY
docker run -d --pull=never --name "$container" -p 127.0.0.1::8080 -v "$volume:/catalog" \
  --cpus=0.5 --memory=512m --memory-swap=512m --pids-limit=128 \
  -e GOMAXPROCS=1 -e GOMEMLIMIT=384MiB -e COMMERCE_CATALOG_DB=/catalog/commerce.sqlite3 \
  -e COMMERCE_ADMIN_PASSWORD_FILE=/catalog/fixture-credential "$image" >/dev/null
origin="http://$(docker port "$container" 8080/tcp)"
real_origin=https://commerce.ploos.no
jar="$scratch/cookies"
request() { curl -fsS --max-time 60 -b "$jar" -c "$jar" -H "Origin: $real_origin" "$@"; }
token() { sed -nE 's/.*name="csrf" value="([^"]+)".*/\1/p' "$1" | sed -n '1p'; }
db_size() {
  docker exec "$container" sh -ec '
    for f in /catalog/commerce.sqlite3 /catalog/commerce.sqlite3-wal; do
      if [ -f "$f" ]; then stat -c "%s" "$f"; fi
    done' | awk '{ total += $1 } END { print total }'
}
curl -fsS --retry 15 --retry-all-errors --retry-delay 1 "$origin/readyz" | grep -Fx ready
baseline=$(db_size)
request "$origin/admin/login" -o "$scratch/login"
csrf=$(token "$scratch/login")
test -n "$csrf"
test "$(request -o /dev/null -w '%{http_code}' \
  --data-urlencode "csrf=$csrf" --data-urlencode 'password=disposable-fixture-password' "$origin/admin/login")" = 303
request "$origin/admin/imports" -o "$scratch/imports"
csrf=$(token "$scratch/imports")
test -n "$csrf"
test "$(request -o /dev/null -w '%{http_code}' -F "csrf=$csrf" -F store=dogtees \
  -F "feed=@$scratch/feed.gz" "$origin/admin/imports/upload")" = 303
digest=$(sha256sum "$scratch/feed.gz" | cut -d ' ' -f1)
wait_for() {
  local pattern=$1
  for _ in $(seq 1 120); do
    request "$origin/admin/imports" -o "$scratch/imports"
    if grep -Fq "$pattern" "$scratch/imports"; then return 0; fi
    if grep -Fq 'dogtees · Failed' "$scratch/imports"; then return 1; fi
    sleep 1
  done
  return 1
}
wait_for 'dogtees · Awaiting approval'
grep -Fq "$digest" "$scratch/imports"
approval=$(sed -nE 's/.*action="(\/admin\/imports\/[^"]+\/approve)".*/\1/p' "$scratch/imports")
test -n "$approval"
start=$(date +%s%N)
test "$(request -o /dev/null -w '%{http_code}' --data-urlencode "csrf=$csrf" \
  --data-urlencode "sha256=$digest" "$origin$approval")" = 303
wait_for 'dogtees · Completed'
elapsed_ms=$(( ($(date +%s%N) - start) / 1000000 ))
docker exec "$container" ploos-commerce products stats | jq -e '.[0] | .store=="dogtees" and .product_count==50000 and .item_group_count==12500'
docker exec "$container" ploos-commerce products integrity | grep -Fx ok
dashboard=$(request -o "$scratch/dashboard" -w '%{time_total}' "$origin/admin")
search=$(request -o "$scratch/search" -w '%{time_total}' "$origin/admin/products?store=dogtees&q=fixture")
grep -Fq '50000' "$scratch/dashboard"
grep -Fq 'Scale fixture' "$scratch/search"
curl -fsS "$origin/stores/dogtees/products" | grep -F 'Scale fixture' >/dev/null
test "$(curl -sS -o /dev/null -w '%{http_code}' "$origin/feeds/pinterest/dogtees.csv")" = 404
peak=$(docker exec "$container" cat /sys/fs/cgroup/memory.peak)
growth=$(( $(db_size) - baseline ))
printf 'dashboard_seconds=%s\nproduct_search_seconds=%s\napproval_to_completed_ms=%s\npeak_cgroup_bytes=%s\ncatalog_with_wal_growth_bytes=%s\n' \
  "$dashboard" "$search" "$elapsed_ms" "$peak" "$growth"

# Confirm the complete admin-enabled volume can be validated and restored in
# a separate disposable volume. Preserve the source until cleanup.
docker exec "$container" ploos-commerce products stats > "$scratch/baseline-stats.json"
docker stop --time 30 "$container" >/dev/null
docker inspect "$container" | jq -e '.[0].State.ExitCode == 0 and (.[0].State.OOMKilled | not)' >/dev/null
docker run --rm --pull=never --network none \
  --mount "type=volume,src=$volume,dst=/catalog,readonly" \
  --entrypoint sh "$image" -ec 'tar -C /catalog -czf - .' > "$scratch/admin.tgz"
(cd "$scratch" && sha256sum admin.tgz > admin.tgz.sha256)
python3 scripts/qualification/backup_verify.py --archive "$scratch/admin.tgz" \
  --checksum "$scratch/admin.tgz.sha256" --baseline-stats "$scratch/baseline-stats.json" \
  --require-admin-state --admin-credential fixture-credential
docker rm "$container" >/dev/null
docker volume create "$restored" >/dev/null
(cd "$scratch" && sha256sum -c admin.tgz.sha256)
docker run --rm -i --pull=never --network none -v "$restored:/catalog" --entrypoint sh "$image" \
  -ec 'test -z "$(ls -A /catalog)"; tar -C /catalog -xzf -' < "$scratch/admin.tgz"
docker run -d --pull=never --name "$container" -p 127.0.0.1::8080 -v "$restored:/catalog" \
  --cpus=0.5 --memory=512m --memory-swap=512m --pids-limit=128 \
  -e GOMAXPROCS=1 -e GOMEMLIMIT=384MiB -e COMMERCE_CATALOG_DB=/catalog/commerce.sqlite3 \
  -e COMMERCE_ADMIN_PASSWORD_FILE=/catalog/fixture-credential "$image" >/dev/null
origin="http://$(docker port "$container" 8080/tcp)"
curl -fsS --retry 15 --retry-all-errors --retry-delay 1 "$origin/readyz" | grep -Fx ready
docker exec "$container" ploos-commerce products integrity | grep -Fx ok
docker exec "$container" ploos-commerce products stats > "$scratch/restored-stats.json"
cmp "$scratch/baseline-stats.json" "$scratch/restored-stats.json"
rm -f "$jar"
request "$origin/admin/login" -o "$scratch/login"
csrf=$(token "$scratch/login")
test -n "$csrf"
test "$(request -o /dev/null -w '%{http_code}' \
  --data-urlencode "csrf=$csrf" --data-urlencode 'password=disposable-fixture-password' "$origin/admin/login")" = 303
request "$origin/admin/imports" -o "$scratch/restored-imports"
grep -Fq 'dogtees · Completed' "$scratch/restored-imports"
test "$(curl -sS -o /dev/null -w '%{http_code}' "$origin/feeds/pinterest/dogtees.csv")" = 404
printf 'PASS: admin-enabled catalog backup, isolated restore and import history\n'
