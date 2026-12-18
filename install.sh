#!/usr/bin/env sh
# Install the npm-distributed tool. Node.js and npm must be available.
set -eu
PACKAGE="@hongmengchen/kube-token"
BIN="kube-token"
VERSION="latest"
BIN_DIR="${INSTALL_DIR:-}"
while [ "$#" -gt 0 ]; do
  case "$1" in
    -v|--version) [ "$#" -ge 2 ] || { echo "缺少版本号" >&2; exit 1; }; VERSION="$2"; shift 2 ;;
    -b|--bindir) [ "$#" -ge 2 ] || { echo "缺少安装目录" >&2; exit 1; }; BIN_DIR="$2"; shift 2 ;;
    -h|--help) echo "用法: install.sh [-v 版本] [-b npm 命令目录]"; exit 0 ;;
    *) echo "不认识的参数: $1" >&2; exit 1 ;;
  esac
done
case "$VERSION" in v*) VERSION="${VERSION#v}";; esac
command -v npm >/dev/null 2>&1 || { echo "请先安装 Node.js 和 npm: https://nodejs.org/" >&2; exit 1; }
if [ -n "$BIN_DIR" ]; then
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*) PREFIX="$BIN_DIR" ;;
    *) [ "$(basename "$BIN_DIR")" = bin ] || { echo "自定义命令目录必须以 /bin 结尾" >&2; exit 1; }; PREFIX=$(dirname "$BIN_DIR") ;;
  esac
  npm install --global --ignore-scripts --registry=https://registry.npmjs.org/ --prefix "$PREFIX" "$PACKAGE@$VERSION"
else
  npm install --global --ignore-scripts --registry=https://registry.npmjs.org/ "$PACKAGE@$VERSION"
fi
printf '已通过 npm 安装 %s；后续可运行 npm update -g %s。\n' "$BIN" "$PACKAGE"
