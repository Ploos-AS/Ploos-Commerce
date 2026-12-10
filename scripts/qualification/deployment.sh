#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."

if [[ $# != 1 && ( $# != 2 || ${PLOOS_ACCEPT_DISPOSABLE:-} != 1 ) ]]; then
  echo "Usage: $0 PLOOS_DEPLOY_BINARY|--fixture [LOCAL_IMAGE (disposable Docker only)]" >&2
  exit 2
fi

deploy_bin=$1
scratch=$(mktemp -d)
project="ploos-commerce-ci-${scratch##*.}"
project=${project,,}
release=$scratch/review
compose=(docker compose -p "$project" -f "$release/compose.json" -f "$release/compose.production.override.json")
cleanup() {
  result=$?
  if [[ ${started:-0} == 1 ]]; then
    if [[ $result != 0 ]]; then "${compose[@]}" logs >&2 || true; fi
    "${compose[@]}" down --volumes || result=1
  fi
  rm -rf -- "$scratch"
  exit "$result"
}
trap cleanup EXIT

port=28431 # Fixture value for render-only checks.
if [[ $# == 2 ]]; then
  port=$(python3 - <<'PY'
import socket
with socket.socket() as listener:
    listener.bind(("127.0.0.1", 0))
    print(listener.getsockname()[1])
PY
)
fi
jq --argjson port "$port" \
  '.host_port = $port | .image = ("ghcr.io/ploos-as/ploos-commerce@sha256:" + (64 * "1"))' \
  deploy/production-values.example.json > "$scratch/values.json"
python3 -B scripts/qualification/prepare.py "$scratch/values.json" "$release"
manifest=$release/commerce-production.json
fixture=scripts/qualification/compose.render.fixture.json
if [[ $deploy_bin == --fixture ]]; then
  # Bind the exported artifact to the manifest that the pinned CLI reviewed.
  printf '%s  %s\n' ce8ecb37b36e86a12c01171b58f3ea5bc678e59a6d6c9c640a6cf8accd7771d6 "$manifest" | sha256sum -c
  cp "$fixture" "$release/compose.json"
else
  "$deploy_bin" app plan "$manifest" > "$release/plan.json"
  review_sha=$(jq -er .review_sha256 "$release/plan.json")
  "$deploy_bin" app render "$manifest" --expect-sha256 "$review_sha" > "$release/render.json"
  "$deploy_bin" app drift "$manifest" --expect-sha256 "$review_sha" | jq -e '.drift == false'
  jq -jr .compose "$release/render.json" > "$release/compose.json"
  printf '%s  %s\n' "$(jq -er .plan.compose_sha256 "$release/plan.json")" "$release/compose.json" | sha256sum -c
  cmp "$fixture" "$release/compose.json"
fi
"${compose[@]}" config --format json | jq -e --arg port "$port" '
  .services["commerce-portal"] as $portal |
  (.networks.frontend.external != true and .networks.frontend.internal != true) and
  ($portal.ports | length == 1 and .[0].host_ip == "127.0.0.1" and .[0].published == $port and .[0].target == 8080) and
  ($portal.volumes | any(.source == "catalog" and .target == "/catalog")) and
  (($portal.mem_limit | tonumber) == 402653184 and ($portal.memswap_limit | tonumber) == 402653184 and
   ($portal.cpus | tonumber) == 1 and $portal.pids_limit == 128 and $portal.restart == "unless-stopped" and
   $portal.logging.driver == "local")'
if command -v caddy >/dev/null; then
  caddy adapt --adapter caddyfile --config "$release/Caddyfile" --validate |
    jq -e --arg upstream "127.0.0.1:$port" 'any(.. | objects; .dial? == $upstream)'
fi

if [[ $# == 2 ]]; then
  # CI uses its locally built portal image in place of the example registry digest.
  jq -n --arg image "$2" '{services: {"commerce-portal": {image: $image}}}' > "$scratch/image.json"
  compose+=(-f "$scratch/image.json")
  started=1
  "${compose[@]}" up -d --wait --wait-timeout 90 --pull never --no-build
  test "$("${compose[@]}" port commerce-portal 8080)" = "127.0.0.1:$port"
  test "$("${compose[@]}" exec -T commerce-portal id -u)" -ne 0
  curl -fsS "http://127.0.0.1:$port/healthz"
  curl -fsS "http://127.0.0.1:$port/readyz" | grep -Fx ready
fi
