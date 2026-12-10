#!/usr/bin/env bash
# M0-2：反复结束音频中继进程，统计重启成功率和恢复时间。用法：bash dev/m0/relay-restart.sh [次数]
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
log="$root/dev/data/lab/lab.log"
n="${1:-8}"
for i in $(seq 1 "$n"); do
  before=$(grep -c "publishing to path 'cam_[0-9]_main'" "$log" || true)
  wmic process where "name='ffmpeg.exe' and commandline like '%18554%'" call terminate >/dev/null 2>&1 || true
  t0=$(date +%s.%N)
  sleep 12
  after=$(grep -c "publishing to path 'cam_[0-9]_main'" "$log" || true)
  echo "round $i: relays republished $((after - before)) (expect 3) in <=12s"
done
echo "relay start failures in log: $(grep -c 'Could not write header' "$log" || true)"
