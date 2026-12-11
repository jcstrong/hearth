#!/bin/sh
# Hearth installer: puts the hearth binary in ~/.local/bin/hearth and, unless
# --no-service is given, runs `hearth service install` from there, which makes
# it a systemd user service. Running it again upgrades: the service is stopped,
# the binary is replaced and `hearth service install` starts it again.
#
#   curl -fsSL https://gethearth.pages.dev/install.sh | sh
#   (the same script, in case that address cannot be reached:
#    https://jcstrong.github.io/hearth/install.sh, then
#    https://raw.githubusercontent.com/jcstrong/hearth/main/scripts/install.sh)
#   sh install.sh [--version v0.1.0|latest] [--listen HOST:PORT] [--dry-run] [--no-service]
#
# Needs sh, tar, one of curl / wget and one of sha256sum / shasum / openssl.
# No root: the service belongs to the user who runs this script.
#
#   HEARTH_INSTALL_DIR    where the binary goes (default ~/.local/bin)
#   HEARTH_DOWNLOAD_BASE  root of the download addresses. Underneath it a
#                         release download layout is expected:
#                         releases/latest/download/<file> and
#                         releases/download/<tag>/<file>. When it is not set,
#                         the roots named below are tried in turn, and an
#                         archive is only used when it passes the sha256 that
#                         came from the same root.
#   HEARTH_INSTALL_FORCE  1 skips the Linux check. Only for trying this script
#                         out on another system, with a build for that system
#                         in the archive.
#
# Nothing on the machine changes before the download has passed its sha256
# check, and a run that fails after that puts everything back: the machine is
# then as it was. What the service install ends with is printed by hearth
# itself, as if `hearth service install` had been typed by hand; at most a
# note about PATH follows.
set -eu

# Download roots, tried in turn until one hands out an archive that passes its
# sha256 check. The first two are the published site, on Cloudflare and on
# GitHub Pages: a machine that cannot reach GitHub, or gets a few KB/s there,
# can still reach one of them. GitHub's own release is last. A root that does
# not know the file (404) is skipped at once. HEARTH_DOWNLOAD_BASE replaces
# the list with one root.
HEARTH_DOWNLOAD_BASES="${HEARTH_DOWNLOAD_BASE:-https://gethearth.pages.dev https://jcstrong.github.io/hearth https://github.com/jcstrong/hearth}"

PROG=install.sh

say() {
  printf '==> %s\n' "$*"
}

note() {
  printf '注意：%s\n' "$*"
}

die() {
  printf '%s: %s\n' "$PROG" "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
用法：sh install.sh [--version <版本|latest>] [--listen <host:port>] [--dry-run] [--no-service]
      curl -fsSL https://gethearth.pages.dev/install.sh | sh -s -- [选项]

把 hearth 装到 ~/.local/bin/hearth，再执行 hearth service install（装成 systemd 用户服务并启动）。
再运行一次就是升级：先停服务，换二进制，再装一次。不要用 root，也不要加 sudo。

选项：
  --version <版本>   装哪个版本，如 v0.1.0；不写就是最新的（latest）
  --listen <地址>    服务监听的地址 host:port。首装不写就用 hearth 的默认地址（所有网卡）；
                     已装过时不写就沿用原来的地址
  --no-service       只放二进制，不装服务
  --dry-run          只打印将要做的事，不改任何东西
  -h, --help         这段说明

环境变量：
  HEARTH_INSTALL_DIR     二进制放哪，默认 ~/.local/bin
  HEARTH_DOWNLOAD_BASE   下载的根地址。不写就依次试发布站（两处）和 GitHub，
                         哪个先给出能通过 sha256 的包就用哪个
EOF
}

# ---- arguments ----

VERSION=latest
LISTEN=
DRY_RUN=0
NO_SERVICE=0

while [ "$#" -gt 0 ]; do
  case $1 in
    --version|--listen)
      [ "$#" -ge 2 ] && [ -n "$2" ] || die "$1 后面要跟一个值（--help 看用法）"
      if [ "$1" = --version ]; then VERSION=$2; else LISTEN=$2; fi
      shift 2
      ;;
    --version=*) VERSION=${1#*=}; shift ;;
    --listen=*) LISTEN=${1#*=}; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    --no-service) NO_SERVICE=1; shift ;;
    -h|--help) usage; exit 0 ;;
    --) shift; break ;;
    *) die "不认识的参数：$1（--help 看用法）" ;;
  esac
done
[ "$#" -eq 0 ] || die "多余的参数：$1（--help 看用法）"

case $VERSION in
  latest)
    RELEASE_DIR=releases/latest/download
    ;;
  *)
    # 0.1.0 and v0.1.0 name the same release.
    case $VERSION in [0-9]*) VERSION=v$VERSION ;; esac
    case $VERSION in
      v[A-Za-z0-9]*) ;;
      *) die "--version 要写版本号（如 v0.1.0）或 latest，现在是：${VERSION}（--help 看用法）" ;;
    esac
    case $VERSION in
      *[!A-Za-z0-9._-]*) die "--version 只能由字母、数字、点、横线、下划线组成，现在是：${VERSION}（--help 看用法）" ;;
    esac
    RELEASE_DIR=releases/download/$VERSION
    ;;
esac

if [ "$NO_SERVICE" = 1 ] && [ -n "$LISTEN" ]; then
  die "--listen 只在装服务时有用，不能和 --no-service 一起用（--help 看用法）"
fi

# ---- the machine ----

OS=$(uname -s)
ARCH=$(uname -m)
if [ "${HEARTH_INSTALL_FORCE:-0}" = 1 ]; then
  OS=Linux
fi
case $OS in
  Linux) ;;
  *)
    die "Hearth 只支持 Linux（它作为 systemd 用户服务运行），这台机器是 $OS/${ARCH}。macOS 与 Docker 版还没有做。"
    ;;
esac
case $ARCH in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *)
    die "Hearth 没有 $OS/$ARCH 的版本：现在只发 linux/amd64 与 linux/arm64。"
    ;;
esac

if [ "$(id -u)" = 0 ]; then
  die "不要用 root 运行：Hearth 装成当前用户的 systemd 用户服务，用平时登录的那个用户运行，不需要 sudo。"
fi

if [ -z "${HOME:-}" ]; then
  die "HOME 没有设置，不知道 ~/.local/bin 在哪。设 HEARTH_INSTALL_DIR 为一个绝对路径再运行。"
fi

for cmd in tar mktemp; do
  command -v "$cmd" >/dev/null 2>&1 || die "找不到命令：$cmd"
done
if command -v curl >/dev/null 2>&1; then
  :
elif command -v wget >/dev/null 2>&1; then
  :
else
  die "找不到 curl 或 wget，没法下载。"
fi
if command -v sha256sum >/dev/null 2>&1; then
  SHA256=sha256sum
elif command -v shasum >/dev/null 2>&1; then
  SHA256=shasum
elif command -v openssl >/dev/null 2>&1; then
  SHA256=openssl
else
  die "找不到 sha256sum、shasum 或 openssl，没法校验下载的文件。"
fi

# sha256_of FILE: the file's SHA-256 in lower-case hex.
sha256_of() {
  case $SHA256 in
    sha256sum) sha256sum "$1" | awk '{print $1}' ;;
    shasum) shasum -a 256 "$1" | awk '{print $1}' ;;
    openssl) openssl dgst -sha256 "$1" | awk '{print $NF}' ;;
  esac | tr 'A-F' 'a-f'
}

# fetch URL FILE
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 2 --connect-timeout 10 -o "$2" "$1"
  else
    wget -q -t 2 -T 20 -O "$2" "$1"
  fi
}

INSTALL_DIR="${HEARTH_INSTALL_DIR:-$HOME/.local/bin}"
case $INSTALL_DIR in
  "~") INSTALL_DIR=$HOME ;;
  "~/"*) INSTALL_DIR=$HOME/${INSTALL_DIR#"~/"} ;;
esac
if [ "$INSTALL_DIR" != / ]; then
  INSTALL_DIR=${INSTALL_DIR%/}
fi
case $INSTALL_DIR in
  /*) ;;
  *) die "HEARTH_INSTALL_DIR 要写绝对路径，现在是：$INSTALL_DIR" ;;
esac
BIN=$INSTALL_DIR/hearth
NEW=$INSTALL_DIR/.hearth.new
OLD=$INSTALL_DIR/.hearth.old

ASSET=hearth-linux-$ARCH.tar.gz

if [ -e "$BIN" ] || [ -L "$BIN" ]; then
  UPGRADE=1
else
  UPGRADE=0
fi

# in_path: the install directory is one of PATH's.
in_path() {
  case ":$PATH:" in
    *":$INSTALL_DIR:"*) return 0 ;;
  esac
  return 1
}

# path_hints: what keeps a freshly installed hearth from being the `hearth`
# that gets typed.
path_hints() {
  if ! in_path; then
    note "$INSTALL_DIR 不在 PATH 里，直接输入 hearth 会找不到它。把下面这一行加进 ~/.bashrc（或 ~/.profile），再开一个新终端："
    printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
  fi
  other=$(command -v hearth || true)
  if [ -n "$other" ] && ! [ "$other" -ef "$BIN" ]; then
    note "PATH 里另有一个 hearth：${other}。输入 hearth 运行的是它，不是刚装的 ${BIN}。"
  fi
}

# ---- dry run: the plan, nothing else ----

if [ "$DRY_RUN" = 1 ]; then
  say_cmd="$BIN service install"
  [ -n "$LISTEN" ] && say_cmd="$say_cmd --listen $LISTEN"
  printf '%s\n' "dry run: nothing was changed"
  printf '  系统:  %s/%s\n' "$OS" "$ARCH"
  printf '  版本:  %s\n' "$VERSION"
  first=1
  for b in $HEARTH_DOWNLOAD_BASES; do
    b=${b%/}
    if [ "$first" = 1 ]; then
      printf '  下载:  %s\n' "$b/$RELEASE_DIR/$ASSET"
      printf '  校验:  %s\n' "$b/$RELEASE_DIR/$ASSET.sha256"
      first=0
    else
      printf '  备用:  %s\n' "$b/$RELEASE_DIR/$ASSET"
    fi
  done
  if [ "$UPGRADE" = 1 ]; then
    printf '  安装:  %s（升级：替换现有的 hearth）\n' "$BIN"
  else
    printf '  安装:  %s（首装）\n' "$BIN"
  fi
  printf '%s\n' "将执行："
  printf '  %s\n' "下载上面两个文件，核对 sha256"
  if [ "$UPGRADE" = 1 ] && [ "$NO_SERVICE" = 0 ]; then
    printf '  %s\n' "hearth.service 在运行的话先停掉：systemctl --user stop hearth.service"
  fi
  printf '  %s\n' "把 hearth 放到 $BIN"
  if [ "$NO_SERVICE" = 1 ]; then
    printf '  %s\n' "不装服务（--no-service）"
  else
    printf '  %s\n' "$say_cmd"
  fi
  path_hints
  exit 0
fi

# ---- from here on things are written; cleanup puts them back ----

# A run that does not end well leaves the machine as it was. The service is
# started again only when this run stopped it.
WORK=
BACKED_UP=0
STOPPED=0
PLACED=0
DONE=0

cleanup() {
  status=$?
  set +e
  trap - EXIT HUP INT TERM
  if [ -n "$WORK" ] && [ -d "$WORK" ]; then
    rm -rf "$WORK"
  fi
  if [ -n "$NEW" ]; then
    rm -f "$NEW"
  fi
  if [ "$DONE" = 0 ]; then
    if [ "$BACKED_UP" = 1 ] && [ "$PLACED" = 1 ]; then
      if mv -f "$OLD" "$BIN"; then
        printf '%s: 没有装完，已换回原来那个 hearth，机器和运行前一样\n' "$PROG" >&2
      else
        printf '%s: 没有装完，也没能换回原来那个 hearth：它还在 %s，手动放回：mv -f %s %s\n' "$PROG" "$OLD" "$OLD" "$BIN" >&2
      fi
    else
      if [ "$BACKED_UP" = 1 ]; then
        rm -f "$OLD"
      fi
      if [ "$PLACED" = 1 ]; then
        rm -f "$BIN"
        printf '%s: 没有装完，已拿走刚放进去的 hearth，机器和运行前一样\n' "$PROG" >&2
      elif [ "$status" != 0 ]; then
        printf '%s: 没有装完，机器和运行前一样\n' "$PROG" >&2
      fi
    fi
    if [ "$STOPPED" = 1 ]; then
      systemctl --user reset-failed hearth.service 2>/dev/null || true
      if systemctl --user restart hearth.service; then
        printf '%s: hearth.service 已重新启动\n' "$PROG" >&2
      else
        printf '%s: hearth.service 没能重新启动，手动启动：systemctl --user start hearth.service\n' "$PROG" >&2
      fi
    fi
  elif [ "$BACKED_UP" = 1 ]; then
    rm -f "$OLD"
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# A run that was killed may have left these behind; both are copies of what
# is, or was, at $BIN.
rm -f "$NEW" "$OLD"

WORK=$(mktemp -d) || die "建不了临时目录"

say "系统 $OS/${ARCH}，版本 $VERSION"
hint="这个版本可能还没有发布，或者没有发 linux/$ARCH 的包"
if [ "$VERSION" != latest ]; then
  hint="${hint}；--version latest 装最新的"
fi

# get_from ROOT: fetch the archive and its sha256 from ROOT into the work
# directory and check one against the other. `why` says what went wrong when
# it returns 1; what came down is thrown away by the caller either way, so
# nothing unchecked is ever unpacked.
get_from() {
  archive_url=$1/$RELEASE_DIR/$ASSET
  say "下载 $archive_url"
  fetch "$archive_url" "$WORK/$ASSET" || {
    why="下载失败"
    return 1
  }
  fetch "$archive_url.sha256" "$WORK/$ASSET.sha256" || {
    why="下载失败：$archive_url.sha256"
    return 1
  }
  want=$(grep -oE '[0-9A-Fa-f]{64}' "$WORK/$ASSET.sha256" | head -n 1 | tr 'A-F' 'a-f')
  have=$(sha256_of "$WORK/$ASSET")
  if [ -n "$want" ] && [ -n "$have" ] && [ "$have" = "$want" ]; then
    return 0
  fi
  if [ -z "$want" ]; then
    why="校验文件里没有 sha256"
  elif [ -z "$have" ]; then
    why="算不出下载文件的 sha256"
  else
    why="sha256 对不上（应为 ${want}，实际 ${have}）"
  fi
  return 1
}

GOT=0
for b in $HEARTH_DOWNLOAD_BASES; do
  b=${b%/}
  rm -f "$WORK/$ASSET" "$WORK/$ASSET.sha256"
  why=
  if get_from "$b"; then
    GOT=1
    break
  fi
  note "这个地址没有给出能通过 sha256 的包（${why}），换下一个"
done
rm -f "$WORK/$ASSET.sha256"
if [ "$GOT" != 1 ]; then
  rm -f "$WORK/$ASSET"
  die "每个下载地址都不行，没有下载到能通过 sha256 的包，没有安装任何东西
  最后一个地址的原因：$why
  $hint
  网络不通时可以先配好终端的 https_proxy 再运行；也可以用 HEARTH_DOWNLOAD_BASE 指定一个你信任的镜像根地址"
fi
say "sha256 对上了（来自 ${b}）"

mkdir "$WORK/x"
if ! tar -xzf "$WORK/$ASSET" -C "$WORK/x"; then
  die "解压不了 ${ASSET}：sha256 是对的，说明发布的包本身有问题"
fi
if [ ! -f "$WORK/x/hearth" ] || [ -h "$WORK/x/hearth" ]; then
  die "压缩包 $ASSET 的第一层里没有 hearth 文件，发布的包有问题"
fi

mkdir -p "$INSTALL_DIR"
if [ ! -w "$INSTALL_DIR" ]; then
  die "没有写 $INSTALL_DIR 的权限。不要用 sudo；或者用 HEARTH_INSTALL_DIR 指定一个你有权限的目录"
fi
cp "$WORK/x/hearth" "$NEW"
chmod 755 "$NEW"

if [ "$UPGRADE" = 1 ]; then
  cp -p "$BIN" "$OLD"
  BACKED_UP=1
  if [ "$NO_SERVICE" = 0 ] && command -v systemctl >/dev/null 2>&1; then
    # Only a running service is stopped; one that is not never notices.
    if systemctl --user is-active --quiet hearth.service 2>/dev/null; then
      say "先停 hearth.service，换完二进制再启动"
      # The flag comes first: a run interrupted right after the stop must
      # still start the service again.
      STOPPED=1
      systemctl --user stop hearth.service || {
        STOPPED=0
        die "停不下 hearth.service（见上面的报错），二进制没有换"
      }
    fi
  fi
fi

# Before the move for the same reason: a first install interrupted right
# after it must take the binary away again.
PLACED=1
mv -f "$NEW" "$BIN"

if [ "$UPGRADE" = 1 ]; then
  say "已把新的 hearth 换到 $BIN"
else
  say "已把 hearth 放到 $BIN"
fi

# hearth prints where it can be reached and how it is managed, and keeps the
# installed address unless --listen is given here.
service_failed() {
  msg="hearth service install 没有成功，原因见上面的报错。"
  if [ "$UPGRADE" = 0 ]; then
    msg="${msg}只想先放二进制、不装服务：加 --no-service 再运行一次。"
  fi
  printf '%s: %s\n' "$PROG" "$msg" >&2
  exit 1
}

if [ "$NO_SERVICE" = 1 ]; then
  "$BIN" agent-docs --sync >/dev/null 2>&1 || true
  printf '%s\n' "没有装成服务（--no-service）"
  printf '  %s\n' "手动启动:      hearth serve" "装成服务:      hearth service install" "Agent 文档:    ${HEARTH_DATA_DIR:-$HOME/.local/share/hearth}/docs/agent.md"
  if command -v systemctl >/dev/null 2>&1 && systemctl --user is-active --quiet hearth.service 2>/dev/null; then
    note "hearth.service 还在运行原来的版本。要它换成刚放的二进制：systemctl --user restart hearth.service"
  fi
else
  set -- service install
  [ -n "$LISTEN" ] && set -- "$@" --listen "$LISTEN"
  "$BIN" "$@" || service_failed
fi

DONE=1
if [ "$BACKED_UP" = 1 ]; then
  rm -f "$OLD"
fi
path_hints
