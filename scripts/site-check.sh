#!/bin/sh
# Looks at what a published copy of the site is serving and compares it with
# the snapshot it was made from. .github/workflows/site.yml runs it after each
# upload, so a red run means that copy is not handing out what it should. By
# hand:
#
#   sh scripts/site-check.sh https://gethearth.pages.dev out functions
#   sh scripts/site-check.sh https://jcstrong.github.io/hearth out
#
# Both copies hold the same files under the same addresses, so each is asked
# for by name and nothing is tried in place of anything else. Without the 404
# page, every address on Cloudflare would be the landing page; that too shows
# here, as the installer coming back as a page of HTML.
#
# The third argument, functions, is for the Cloudflare copy only. It says that
# /releases/… is answered by site/functions, and checks it: a release the
# snapshot does not hold has to come back from GitHub as text, never as the
# 404 page, which is all there is when the Functions did not go along.
set -u

BASE=${1:?用法：sh scripts/site-check.sh <站点根地址> <快照目录> [functions]}
OUT=${2:?用法：sh scripts/site-check.sh <站点根地址> <快照目录> [functions]}
WITH_FUNCTIONS=${3:-}
BASE=${BASE%/}
OUT=${OUT%/}

fetch() {
  curl -fsSL --connect-timeout 10 --max-time 180 -o "$2" "$1"
}

type_of() {
  curl -fsSI --connect-timeout 10 --max-time 30 "$1" | tr -d '\r' | awk 'tolower($1) == "content-type:" { print tolower($2) }' | head -n 1
}

code() {
  curl -s -o /dev/null --connect-timeout 10 --max-time 30 -w '%{http_code}' "$1"
}

ok() {
  printf 'ok    %s\n' "$*"
}

fail() {
  printf 'FAIL  %s\n' "$*" >&2
  fails=$((fails + 1))
}

fails=0
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# same PATH FILE: the site's PATH serves the snapshot's FILE. A new deployment
# takes a moment to be the one answered, so it is asked again for a while.
same() {
  n=0
  while :; do
    if fetch "$BASE/$1" "$work/got" && cmp -s "$work/got" "$OUT/$2"; then
      ok "/$1"
      return 0
    fi
    n=$((n + 1))
    if [ "$n" -ge 24 ]; then
      fail "/$1 与快照里的 $2 不一致，或者取不到"
      return 0
    fi
    sleep 5
  done
}

# expected STATUS PATH: the site answers PATH with that status.
expected() {
  got=$(code "$BASE/$2") || got=000
  if [ "$got" = "$1" ]; then ok "/$2 返回 $1"; else fail "/$2 返回 ${got}，应为 $1"; fi
}

# text PATH PREFIX: the content type of PATH starts with PREFIX.
text() {
  got=$(type_of "$BASE/$1") || got=
  case $got in
    "$2"*) ok "/$1 是 $got" ;;
    *) fail "/$1 的类型是「${got:-取不到}」，应以 $2 开头" ;;
  esac
}

# not_page PATH: what PATH serves is not a page of HTML. That is the one thing
# that must never happen to the installer, which is run straight from a pipe.
not_page() {
  got=$(type_of "$BASE/$1") || got=
  case $got in
    text/html*) fail "/$1 给出的是一张网页（${got}），不是文件" ;;
    "") fail "/$1 的类型取不到" ;;
    *) ok "/$1 是 $got" ;;
  esac
}

# archive_ok DIR NAME: DIR/NAME is DIR/NAME.sha256's hash.
archive_ok() {
  cp "$1/$2.sha256" "$work/" || return 1
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$work" && sha256sum -c "$2.sha256" >/dev/null 2>&1)
  else
    (cd "$work" && shasum -a 256 -c "$2.sha256" >/dev/null 2>&1)
  fi
}

[ -f "$OUT/install.sh" ] && [ -f "$OUT/skill.md" ] && [ -f "$OUT/docs/agent.md" ] || {
  echo "site-check: $OUT 里没有 install.sh、skill.md 或 docs/agent.md，它不是 site-snapshot.sh 做的快照" >&2
  exit 1
}
[ ! -e "$OUT/embed.go" ] || {
  echo "site-check: $OUT 不应包含 embed.go" >&2
  exit 1
}
if find "$OUT" -name '* [0-9].*' | grep -q .; then
  echo "site-check: $OUT 包含 iCloud 冲突副本（* [0-9].*）" >&2
  exit 1
fi

same install.sh install.sh
# The installer is fetched by curl, which does not look at the type; what
# must never happen is a page of HTML being handed out as the installer.
not_page install.sh

# An Agent reads the Skill and agent.md as text, so there the type has to say so.
same skill.md skill.md
text skill.md text/
same docs/agent.md docs/agent.md
text docs/agent.md text/
expected 200 docs/

if [ -d "$OUT/releases/latest/download" ]; then
  for archive in "$OUT"/releases/latest/download/*.tar.gz; do
    name=$(basename "$archive")
    same "releases/latest/download/$name.sha256" "releases/latest/download/$name.sha256"
    if fetch "$BASE/releases/latest/download/$name" "$work/$name" && archive_ok "$OUT/releases/latest/download" "$name"; then
      ok "/releases/latest/download/$name 的 sha256 对上了"
    else
      fail "/releases/latest/download/$name 取不到，或者 sha256 对不上"
    fi
  done
else
  echo "--   快照里没有安装包，跳过 /releases/ 的检查"
fi

if [ "$WITH_FUNCTIONS" = functions ]; then
  # A tag that never existed. The Function asks GitHub for it and passes the
  # 404 on as a line of text.
  got=$(curl -s -o "$work/old" --connect-timeout 10 --max-time 60 -w '%{http_code}' "$BASE/releases/download/v0.0.0-check/hearth-linux-amd64.tar.gz") || got=000
  if [ "$got" = 404 ] && grep -q 'GitHub 上没有这个文件' "$work/old"; then
    ok "/releases/… 里快照没有的版本由 Function 从 GitHub 应答"
  else
    fail "/releases/download/v0.0.0-check/… 应由 Function 从 GitHub 应答 404，实际返回 ${got}：Functions 没有发布上去，或者到不了 GitHub"
  fi
fi

expected 404 embed.go
expected 404 no-such-page-check
expected 200 ""

[ "$fails" = 0 ] || {
  echo "site-check: 有 $fails 项没有通过" >&2
  exit 1
}
