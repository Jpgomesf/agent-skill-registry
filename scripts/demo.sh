#!/usr/bin/env bash
# End-to-end demo for agent-skill-registry. Non-interactive, <5 minutes.
# Assumes the stack is already up (docker compose up -d) and reachable.
#
#   API_BASE   business listener (default http://localhost:8080)
#   ADMIN_BASE admin listener    (default http://localhost:9090)
#   ADMIN_KEY  bootstrap admin key (default matches docker-compose)
set -euo pipefail

API_BASE="${API_BASE:-http://localhost:8080}"
ADMIN_BASE="${ADMIN_BASE:-http://localhost:9090}"
ADMIN_KEY="${ADMIN_KEY:-${ADMIN_KEY_BOOTSTRAP:-skr_live_key_bootstrap_adminsecret0}}"
# When the registry runs in docker compose it presigns download URLs against the
# in-network S3 host ("minio:9000"), which the host cannot resolve. Map it to the
# published MinIO port so the demo can follow the 302 from the host. Set empty to
# disable (e.g. against a deployment whose S3 host is publicly reachable).
DOWNLOAD_RESOLVE="${DOWNLOAD_RESOLVE:-minio:9000:127.0.0.1}"
PACK="web-scraper"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
EXAMPLE_DIR="$ROOT/examples/$PACK"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

need() { command -v "$1" >/dev/null 2>&1 || { echo "demo: missing required tool: $1" >&2; exit 1; }; }
need curl
need jq
need tar
need sha256sum

log() { printf '\n\033[1;36m==>\033[0m %s\n' "$*"; }

log "Waiting for readiness at $ADMIN_BASE/readyz"
for _ in $(seq 1 60); do
  if curl -fsS "$ADMIN_BASE/readyz" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "$ADMIN_BASE/readyz" >/dev/null || { echo "demo: service never became ready" >&2; exit 1; }

log "Minting a publisher key with the bootstrap admin key"
KEY="$(curl -fsS -X POST "$API_BASE/v1/keys" \
  -H "Authorization: Bearer $ADMIN_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"owner":"demo","name":"demo","scopes":["publisher","reader"]}' | jq -r .key)"
if [ -z "$KEY" ] || [ "$KEY" = "null" ]; then
  echo "demo: failed to mint key" >&2
  exit 1
fi

build_tarball() {
  local ver="$1" out
  out="$WORK/$PACK-$ver.tar.gz"
  # Archive regular files only: the validator rejects a bare "." directory entry
  # as a traversal attempt, so we never let `tar .` emit directory members.
  ( cd "$EXAMPLE_DIR" && find . -type f ! -path '*/__pycache__/*' -print | tar -czf "$out" -T - )
  echo "$out"
}

publish() {
  local ver="$1" tb="$2"
  log "Publishing $PACK@$ver"
  curl -fsS -X POST "$API_BASE/v1/packs/$PACK/versions" \
    -H "Authorization: Bearer $KEY" \
    -H 'Content-Type: application/gzip' \
    -H "X-Pack-Version: $ver" \
    --data-binary "@$tb" | jq -e '.version' >/dev/null
}

TB10="$(build_tarball 1.0.0)"
TB11="$(build_tarball 1.1.0)"
publish 1.0.0 "$TB10"
publish 1.1.0 "$TB11"

log "Resolving ^1.0.0 (expect 1.1.0)"
RESOLVED="$(curl -fsS "$API_BASE/v1/packs/$PACK/resolve?constraint=^1.0.0" \
  -H "Authorization: Bearer $KEY" | jq -r .resolved)"
[ "$RESOLVED" = "1.1.0" ] || { echo "demo: resolve returned $RESOLVED, want 1.1.0" >&2; exit 1; }
echo "resolved ^1.0.0 -> $RESOLVED"

log "Downloading $PACK@$RESOLVED (302 -> presigned S3 GET)"
DL="$WORK/downloaded.tar.gz"
DL_URL="$API_BASE/v1/packs/$PACK/versions/$RESOLVED/download"
if [ -n "$DOWNLOAD_RESOLVE" ]; then
  curl --resolve "$DOWNLOAD_RESOLVE" -fsSL "$DL_URL" -H "Authorization: Bearer $KEY" -o "$DL"
else
  curl -fsSL "$DL_URL" -H "Authorization: Bearer $KEY" -o "$DL"
fi

log "Verifying sha256 of downloaded bytes matches the published digest"
PUBLISHED_DIGEST="$(curl -fsS "$API_BASE/v1/packs/$PACK/versions/$RESOLVED" \
  -H "Authorization: Bearer $KEY" | jq -r .digest)"
LOCAL="sha256:$(sha256sum "$DL" | awk '{print $1}')"
[ "$LOCAL" = "$PUBLISHED_DIGEST" ] || {
  echo "demo: digest mismatch: downloaded $LOCAL, published $PUBLISHED_DIGEST" >&2; exit 1; }

log "Showing a slice of /metrics (RED + domain counters)"
curl -fsS "$ADMIN_BASE/metrics" | grep -E '^(http_requests_total|registry_)' | head -15 || true

log "SUCCESS - published, resolved ^1.0.0 -> $RESOLVED, downloaded and sha256-verified ($LOCAL)"
