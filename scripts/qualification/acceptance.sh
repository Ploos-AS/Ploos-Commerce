#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."

if [[ ${PLOOS_ACCEPT_DISPOSABLE:-} != 1 || $# != 1 ]]; then
  printf 'Usage on a disposable Docker daemon: PLOOS_ACCEPT_DISPOSABLE=1 bash %s LOCAL_IMAGE\n' "$0" >&2
  exit 2
fi

image=$1
rollback_image=${PLOOS_ACCEPT_PREVIOUS_IMAGE:-$image}
scratch=$(mktemp -d)
prefix="ploos-qual-${scratch##*.}"
portal="$prefix-portal"
original="$prefix-baseline"
candidate="$prefix-candidate"
restored="$prefix-restored"
cleanup() {
  result=$?
  if [[ $result != 0 ]]; then docker logs "$portal" >&2 || true; fi
  docker rm -f "$portal" >/dev/null 2>&1 || true
  for volume in "$original" "$candidate" "$restored"; do
    docker volume rm "$volume" >/dev/null 2>&1 || true
  done
  rm -r "$scratch"
}
trap cleanup EXIT

docker image inspect "$image" "$rollback_image" >/dev/null
policy=deploy/portal-container-policy.json
field() { jq -er --arg field "$1" '.[$field]' "$policy"; }
memory=$(field memory_bytes)
pids=$(field pids_limit)
stop_timeout=$(field stop_timeout_seconds)
restart=$(field restart)
log_driver=$(field log_driver)
log_size=$(field log_max_size)
log_files=$(field log_max_files)

PLOOS_QUAL_FIXTURE_DIR="$scratch" go test -buildvcs=false -count=1 -run '^TestWriteQualificationFixtures$' ./internal/feeds

cat > "$scratch/portal.env" <<'CONFIG'
COMMERCE_CATALOG_DB=/catalog/commerce.sqlite3
PORTAL_ORIGIN=https://commerce.ploos.no
STORE_CATTEES_URL=https://store.example.test/
STORE_CATTEES_SELLER=sprd.net AG
STORE_CATTEES_TERMS_URL=https://store.example.test/terms
STORE_CATTEES_FEED_URL=https://store.example.test/products.rss
GOOGLE_SITE_VERIFICATION=qualification-google
PINTEREST_SITE_VERIFICATION=qualification-pinterest
MICROSOFT_SITE_VERIFICATION=qualification-microsoft
META_SITE_VERIFICATION=qualification-meta
MERCHANT_FEED_CONFIG=/catalog/merchant-config.json
GOMEMLIMIT=256MiB
GOMAXPROCS=1
CONFIG

cat > "$scratch/merchant.json" <<'CONFIG'
{
  "directory": "/catalog/merchant",
  "brands": {
    "cattees": {"enabled": true, "country": "NO", "language": "nb", "currency": "NOK"}
  },
  "feeds": [
    {"name": "cattees", "platform": "json", "brands": ["cattees"], "enabled": true, "public": true, "country": "NO", "language": "nb", "currency": "NOK"}
  ]
}
CONFIG

with_volume() {
  local volume=$1
  shift
  docker run --rm -i --pull=never --network none --mount "type=volume,src=$volume,dst=/catalog"     --entrypoint sh "$image" "$@"
}

seed_volume() {
  local volume=$1 fixture=$2
  docker volume create "$volume" >/dev/null
  with_volume "$volume" -ec 'test ! -e /catalog/commerce.sqlite3; cat > /catalog/commerce.sqlite3' < "$scratch/$fixture.sqlite3"
  with_volume "$volume" -ec 'cat > /catalog/merchant-config.json' < "$scratch/merchant.json"
}

wait_portal() {
  address=$(docker port "$portal" 8080/tcp)
  origin="http://$address"
  h() { curl --noproxy '*' -fsS --max-time 10 "$origin$1"; }
  curl --noproxy '*' -fsS --max-time 5 --retry 15 --retry-delay 1 --retry-all-errors "$origin/readyz" | grep -Fx 'ready' >/dev/null
}

start_portal() {
  local volume=$1 selected_image=$2
  # Docker selects a free loopback port. 8080 is the image's own container listener.
  docker run --detach --init --pull=never --name "$portal" --publish "127.0.0.1::8080"     --mount "type=volume,src=$volume,dst=/catalog" --env-file "$scratch/portal.env"     --cpus "$(jq -r '.nano_cpus / 1000000000' "$policy")" --memory "$memory" --memory-swap "$memory" --pids-limit "$pids"     --restart "$restart" --stop-timeout "$stop_timeout"     --log-driver "$log_driver" --log-opt "max-size=$log_size" --log-opt "max-file=$log_files"     --security-opt no-new-privileges "$selected_image" >/dev/null
  wait_portal
}

assert_page() {
  h "$1" | grep -F -- "$2" >/dev/null
}

assert_feed() {
  h '/feeds/json/cattees.json' | jq -e --arg price "$1" '
    .schema_version == 1 and (.products | length) == 1 and
    .products[0].price == $price and .products[0].currency == "NOK"
  ' >/dev/null
}

stop_portal() {
  docker stop --time "$stop_timeout" "$portal" >/dev/null
  docker inspect "$portal" | jq -e '.[0].State.ExitCode == 0 and (.[0].State.OOMKilled | not)' >/dev/null
}

seed_volume "$original" baseline
start_portal "$original" "$rollback_image"
assert_page /stores/cattees/products '249.00 NOK'
docker exec "$portal" ploos-commerce merchant generate json/cattees | jq -e '.status == "generated"' >/dev/null
assert_feed 249.00
docker exec "$portal" ploos-commerce products stats > "$scratch/baseline-stats.json"
stop_portal
# All writers stopped; archive the entire disposable volume through a read-only mount.
docker run --rm --pull=never --network none --mount "type=volume,src=$original,dst=/catalog,readonly" \
  --entrypoint sh "$image" -ec 'tar -C /catalog -czf - .' > "$scratch/catalog.tgz"
(cd "$scratch" && sha256sum catalog.tgz > catalog.tgz.sha256)
python3 scripts/qualification/backup_verify.py --archive "$scratch/catalog.tgz" \
  --checksum "$scratch/catalog.tgz.sha256" --baseline-stats "$scratch/baseline-stats.json"
docker rm "$portal" >/dev/null

start_portal "$original" "$image"
assert_feed 249.00
docker exec "$portal" id -u | grep -E '^[1-9][0-9]*$' >/dev/null
docker inspect "$portal" | jq -e --slurpfile policy "$policy" '
  .[0] as $c | $policy[0] as $p |
  $c.HostConfig.NanoCpus == $p.nano_cpus and $c.HostConfig.Memory == $p.memory_bytes and
  $c.HostConfig.MemorySwap == $p.memory_bytes and $c.HostConfig.PidsLimit == $p.pids_limit and
  $c.HostConfig.RestartPolicy.Name == $p.restart and $c.Config.StopTimeout == $p.stop_timeout_seconds and
  $c.HostConfig.LogConfig.Type == $p.log_driver and $c.HostConfig.LogConfig.Config["max-size"] == $p.log_max_size and
  $c.HostConfig.LogConfig.Config["max-file"] == $p.log_max_files
' >/dev/null

assert_page / 'Featured products'
for slug in backswing freshteez divesite hackshop cacotopia cattees dogtees dinotees funshirt; do
  assert_page "/stores/$slug" "/stores/$slug/products"
done
assert_page /stores/cacotopia 'futuristic designs'
test "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' "$origin/stores/aiexhibition")" = 404
assert_page /products 'Cat &amp; Moon'
assert_page /stores/cattees/products '249.00 NOK'
assert_page '/products?q=moon&brand=cattees&currency=NOK&min=240&max=250' '249.00 NOK'
assert_page '/products?q=moon&brand=cattees&currency=NOK&min=9999' 'No products found'
assert_page '/products/cattees/g-c2hpcnQ' 'Shop at CatTees'
assert_page /about '931 173 723'
assert_page /terms 'sprd.net AG'
assert_page /how-purchasing-works 'Placing an order'
assert_page /shopping-and-delivery 'Payment'
assert_page /returns-and-refunds 'order number'
assert_page /contact 'Order support'
assert_page /privacy 'Ploos AS operates this portal'
assert_page /sitemap.xml '/terms'
assert_page /sitemaps/products/1 '/products/cattees/g-c2hpcnQ'
assert_page /robots.txt 'Sitemap: https://commerce.ploos.no/sitemap.xml'
for pair in 'google-site-verification:google' 'p:domain_verify:pinterest' 'msvalidate.01:microsoft' 'facebook-domain-verification:meta'; do
  key=${pair%:*}
  platform=${pair##*:}
  assert_page / "<meta name=\"$key\" content=\"qualification-$platform\">"
done
assert_page /healthz 'ok'
assert_page /readyz 'ready'
assert_page /assets/site.css --navy
docker exec "$portal" ploos-commerce merchant generate json/cattees | jq -e '.status == "generated"' >/dev/null
assert_feed 249.00

# The fixture source is outside the allowlist, so no network call is made.
if docker exec "$portal" ploos-commerce feeds import cattees > "$scratch/failed.json"; then
  printf 'Expected the untrusted fixture import to fail\n' >&2
  exit 1
fi
jq -e '.outcome == "failed" and .error.code == "untrusted_url"' "$scratch/failed.json" >/dev/null
assert_feed 249.00
assert_page /stores/cattees/products '249.00 NOK'

docker restart --time "$stop_timeout" "$portal" >/dev/null
wait_portal
assert_feed 249.00
assert_page /stores/cattees/products '249.00 NOK'
stop_portal
docker rm "$portal" >/dev/null

seed_volume "$candidate" candidate
start_portal "$candidate" "$image"
assert_page /stores/cattees/products '299.00 NOK'
stop_portal
docker rm "$portal" >/dev/null

(cd "$scratch" && sha256sum -c catalog.tgz.sha256)
docker volume create "$restored" >/dev/null
with_volume "$restored" -ec 'test ! -e /catalog/commerce.sqlite3; tar -C /catalog -xzf -' < "$scratch/catalog.tgz"
start_portal "$restored" "$rollback_image"
assert_feed 249.00
assert_page /stores/cattees/products '249.00 NOK'
assert_page /products/cattees/g-c2hpcnQ '249.00 NOK'
stop_portal
printf 'PASS: disposable HTTP, merchant data, failed import, restart, backup, restore and rollback acceptance\n'
