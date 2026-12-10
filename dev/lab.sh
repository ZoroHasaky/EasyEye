#!/usr/bin/env bash
# 启动 M0 实验台（docs/06 §2）。先启动虚拟摄像头：bash dev/vcams.sh start
# 用法：bash dev/lab.sh [serve|segments]
set -euo pipefail
dev="$(cd "$(dirname "$0")" && pwd)"
root="$(dirname "$dev")"
if [[ -f "$dev/.env.local" ]]; then
  set -a; . "$dev/.env.local"; set +a
fi
exe="$root/server/bin/easyeye-lab"
[[ -f "$exe.exe" ]] && exe="$exe.exe"
(cd "$root/server" && go build -o "$exe" ./cmd/easyeye-lab)
case "${1:-serve}" in
  serve) exec "$exe" serve -config "$dev/lab.json" ;;
  segments) exec "$exe" segments "$dev/data/lab/recordings" ;;
  *) echo "usage: $0 [serve|segments]" >&2; exit 2 ;;
esac
