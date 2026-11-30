#!/usr/bin/env bash
# Downloads the curated dashboard-icons set (homarr-labs, Apache-2.0; see
# internal/iconlib/NOTICE) into internal/iconlib/svg/ and regenerates
# index.json (batch plan B8). Slugs come from internal/iconlib/list.txt; the
# run is idempotent and drops SVGs that are no longer listed.
#
#   bash scripts/iconlib-update.sh
#
# Requires curl, python3 and xargs. PARALLEL=8 by default. Slugs the CDN no
# longer serves are written to internal/iconlib/missing.txt and fail the run:
# remove them from list.txt and run again.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
LIB="$ROOT/internal/iconlib"
CDN="https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/svg"
PARALLEL="${PARALLEL:-8}"
# jsDelivr is a public CDN: go direct by default (a local http_proxy may
# block or mangle it); set ICONLIB_USE_PROXY=1 on machines that need a proxy
# for egress.
if [ "${ICONLIB_USE_PROXY:-0}" = "1" ]; then
  CURL_OPTS=()
  export ICONLIB_NOPROXY=0
else
  CURL_OPTS=(--noproxy '*')
  export ICONLIB_NOPROXY=1
fi

mkdir -p "$LIB/svg"
: > "$LIB/missing.txt"

slugs=()
while IFS= read -r line || [ -n "$line" ]; do
  line="${line%%#*}"
  # strip all whitespace so "slug , alias" style lines also work
  line="$(printf '%s' "$line" | tr -d '[:space:]')"
  [ -n "$line" ] || continue
  slugs+=("${line%%,*}")
done < "$LIB/list.txt"

echo "==> ${#slugs[@]} slugs from list.txt"

download_one() {
  local slug="$1" out
  local opts=()
  [ "${ICONLIB_NOPROXY:-1}" = "1" ] && opts=(--noproxy '*')
  out="$LIB/svg/$slug.svg"
  # incremental: keep an existing, sane-looking file (FORCE=1 re-downloads all)
  if [ "${FORCE:-0}" != "1" ] && [ -s "$out" ] && head -c 2048 "$out" | grep -qE '<svg|<\?xml'; then
    return 0
  fi
  if curl -fsSL "${opts[@]}" --retry 2 --max-time 30 "$CDN/$slug.svg" -o "$out" 2>/dev/null \
    && head -c 2048 "$out" | grep -qE '<svg|<\?xml'; then
    return 0
  fi
  rm -f "$out"
  printf '%s\n' "$slug"
}
export -f download_one
export LIB CDN

printf '%s\n' "${slugs[@]}" | xargs -P "$PARALLEL" -I{} bash -c 'download_one "$1"' _ {} > "$LIB/missing.txt" || true

missing=$(grep -c . "$LIB/missing.txt" || true)
kept=$(( ${#slugs[@]} - missing ))

# the license text ships with the icons (Apache-2.0 §4)
curl -fsSL "${CURL_OPTS[@]}" --max-time 30 "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons@master/LICENSE" -o "$LIB/LICENSE"

python3 - "$LIB" <<'PY'
import hashlib
import json
import os
import sys

lib = sys.argv[1]
svg_dir = os.path.join(lib, "svg")

listed = set()
for raw in open(os.path.join(lib, "list.txt"), encoding="utf-8"):
    line = raw.split("#", 1)[0].strip()
    if not line:
        continue
    listed.add(line.split(",", 1)[0].strip())

icons = {}
for slug in sorted(listed):
    path = os.path.join(svg_dir, slug + ".svg")
    if not os.path.isfile(path):
        continue
    data = open(path, "rb").read()
    icons[slug] = {
        "file": slug + ".svg",
        "bytes": len(data),
        "sha256": hashlib.sha256(data).hexdigest(),
    }

for name in sorted(os.listdir(svg_dir)):
    if name.endswith(".svg") and name[:-4] not in listed:
        os.unlink(os.path.join(svg_dir, name))
        print(f"    dropped stale {name}")

index = {
    "version": 1,
    "source": "homarr-labs/dashboard-icons",
    "license": "Apache-2.0",
    "icons": icons,
}
with open(os.path.join(lib, "index.json"), "w", encoding="utf-8") as f:
    json.dump(index, f, ensure_ascii=False, indent=2, sort_keys=True)
    f.write("\n")
print(f"==> index.json: {len(icons)} icons")
PY

bytes=$(du -sk "$LIB/svg" | cut -f1)
echo "==> $kept/${#slugs[@]} icons in internal/iconlib/svg (${bytes} KB)"

if [ "$missing" -gt 0 ]; then
  echo "!! $missing slug(s) missing from the CDN (internal/iconlib/missing.txt):" >&2
  cat "$LIB/missing.txt" >&2
  echo "   remove them from list.txt and run again." >&2
  exit 1
fi
rm -f "$LIB/missing.txt"
