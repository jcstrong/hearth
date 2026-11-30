#!/usr/bin/env bash
# 重新生成 tokens.json 与 pack/vertical-random.json（见 README.md）。
# 在仓库根目录运行：internal/uikit/testdata/gen.sh
# 这只是生成数据，不是运行测试。
set -euo pipefail

CHROME="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
PORT="${PORT:-8765}"
HERE="internal/uikit/testdata"
TMP="$(mktemp -d)"

python3 -m http.server "$PORT" --bind 127.0.0.1 >/dev/null 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null || true; rm -rf "$TMP"' EXIT
sleep 1

run() { # run <what> <outfile>
  "$CHROME" --headless=new --disable-gpu --no-sandbox \
    --user-data-dir="$TMP/profile" \
    --blink-settings=imagesEnabled=false \
    --virtual-time-budget=10000 --dump-dom \
    "http://127.0.0.1:$PORT/$HERE/probe.html?what=$1" >"$TMP/$1.html" 2>/dev/null
  python3 -I "$HERE/extract.py" "$TMP/$1.html" "$2"
}

mkdir -p "$HERE/pack"
run tokens "$HERE/tokens.json"
run pack "$HERE/pack/vertical-random.json"
