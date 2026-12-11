#!/bin/sh
# Makes the snapshot that is published as the site, in two places that do not
# depend on each other (see .github/workflows/site.yml):
#
#   https://gethearth.pages.dev           Cloudflare Pages
#   https://jcstrong.github.io/hearth/    GitHub Pages
#
#   /                 the landing page: everything under site/
#   /install.sh       scripts/install.sh
#   /skill.md         skills/hearth/SKILL.md
#   /releases/…       the archives of the newest release and their sha256
#
# site/functions/ goes along to Cloudflare and answers with what is here
# first; what is not here (a release older than the newest one) is passed
# through from GitHub. The workflow runs this and uploads the result. By hand:
#
#   sh scripts/site-snapshot.sh /tmp/hearth-site
#   cd /tmp/hearth-site && npx wrangler pages dev .
#
#   OUTDIR    where the snapshot goes. The default is out/ in the repository,
#             the only place inside it that is allowed, since it is emptied.
#   GH_TOKEN  lets the newest release be added. Without it, or without gh,
#             /releases/ is passed through from GitHub.
set -eu

REPO=jcstrong/hearth
ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT=${OUTDIR:-${1:-$ROOT/out}}

say() {
  printf '==> %s\n' "$*"
}

case $OUT in
  /*) ;;
  *) OUT=$PWD/$OUT ;;
esac
OUT=${OUT%/}
# The snapshot is removed and made again, so inside the repository it can only
# be the one directory meant for it.
case $OUT in
  "$ROOT/out") ;;
  "$ROOT"|"$ROOT"/*)
    echo "site-snapshot: OUTDIR 在仓库里时只能是 $ROOT/out：$OUT" >&2
    exit 1
    ;;
esac

rm -rf "$OUT"
mkdir -p "$OUT"
cp -R "$ROOT/site/." "$OUT/"
find "$OUT" -name .DS_Store -delete
find "$OUT" -name '*.go' -delete
cp "$ROOT/scripts/install.sh" "$OUT/install.sh"
cp "$ROOT/skills/hearth/SKILL.md" "$OUT/skill.md"
say "落地页、install.sh、skill.md 已放进 $OUT"

# The archives of the newest release, under both of the addresses install.sh
# asks for. Each is checked against the sha256 that came with it before it
# goes in, so nothing unchecked is ever published.
if [ -z "${GH_TOKEN:-}" ] || ! command -v gh >/dev/null 2>&1; then
  say "没有 gh 或没有 GH_TOKEN：/releases/ 由 Functions 从 GitHub 透传"
  exit 0
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# releases/latest is the newest release that is not a pre-release, which is
# the one releases/latest/download leads to. A 404 says there is none yet.
# Anything else stops here: a site published without its archives under a
# green run is worse than a red run.
if ! tag=$(gh api "repos/$REPO/releases/latest" --jq .tag_name 2>"$work/err"); then
  if grep -q '404' "$work/err"; then
    say "还没有正式 release：/releases/ 由 Functions 从 GitHub 透传"
    exit 0
  fi
  cat "$work/err" >&2
  echo "site-snapshot: 读不到最新 release，安装包没有放进快照" >&2
  exit 1
fi
case $tag in
  v[A-Za-z0-9][A-Za-z0-9._-]*) ;;
  *) echo "site-snapshot: 不认识的 release tag：$tag" >&2; exit 1 ;;
esac

# The archives are uploaded with the release. A release made by hand in the
# browser is published before its files are up, and that publication is what
# starts this run, so both are waited for.
assets_listed() {
  names=$(gh api "repos/$REPO/releases/latest" --jq '.assets[].name' 2>/dev/null) || return 1
  printf '%s\n' "$names" | grep -qx 'hearth-linux-amd64.tar.gz' || return 1
  printf '%s\n' "$names" | grep -qx 'hearth-linux-arm64.tar.gz' || return 1
}
n=0
until assets_listed; do
  n=$((n + 1))
  if [ "$n" -ge 24 ]; then
    echo "site-snapshot: release $tag 已发布，但 6 分钟了还没等到它的 hearth-linux-amd64.tar.gz 与 hearth-linux-arm64.tar.gz，安装包没有放进快照。文件传完后重新运行 Site。" >&2
    exit 1
  fi
  sleep 15
done

gh release download "$tag" --repo "$REPO" --dir "$work" --pattern 'hearth-linux-*' || {
  echo "site-snapshot: 下载 $tag 的安装包失败" >&2
  exit 1
}
for a in hearth-linux-amd64.tar.gz hearth-linux-arm64.tar.gz; do
  [ -f "$work/$a" ] && [ -f "$work/$a.sha256" ] || {
    echo "site-snapshot: $tag 缺少 $a 或它的 .sha256" >&2
    exit 1
  }
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$work" && sha256sum -c "$a.sha256")
  else
    (cd "$work" && shasum -a 256 -c "$a.sha256")
  fi
done

for d in releases/latest/download "releases/download/$tag"; do
  mkdir -p "$OUT/$d"
  cp "$work"/hearth-linux-* "$OUT/$d/"
done
say "已放进 $tag 的安装包：releases/latest/download 与 releases/download/$tag"
