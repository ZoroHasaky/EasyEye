#!/usr/bin/env bash
# 用无头 Edge 把渲染图导出为 PNG。用法：bash render.sh [文件名关键字]
set -euo pipefail
cd "$(dirname "$0")"
EDGE="${EDGE:-/c/Program Files (x86)/Microsoft/Edge/Application/msedge.exe}"
PROFILE="$(mktemp -d)"
trap 'rm -rf "$PROFILE"' EXIT
mkdir -p png

shot() { # 源文件 宽 高 [缩放倍数]
  local src="$1" w="$2" h="$3" scale="${4:-2}"
  local out="png/$(basename "$(dirname "$src")")-$(basename "${src%.html}").png"
  "$EDGE" --headless=new --disable-gpu --hide-scrollbars --no-first-run \
    --user-data-dir="$(cygpath -w "$PROFILE")" --force-device-scale-factor="$scale" \
    --window-size="$w,$h" --virtual-time-budget=3000 \
    --screenshot="$(cygpath -w "$PWD/$out")" "file:///$(cygpath -m "$PWD/$src")" >/dev/null 2>&1
  echo "$out"
}

filter="${1:-}"
for f in web/*.html app/*.html; do
  [[ -n "$filter" && "$f" != *"$filter"* ]] && continue
  case "$f" in
    web/*) shot "$f" 1440 820 ;;
    app/board.html) shot "$f" 2520 1180 1 ;;
    app/*landscape*) shot "$f" 915 412 ;;
    app/*) shot "$f" 412 915 ;;
  esac
done
