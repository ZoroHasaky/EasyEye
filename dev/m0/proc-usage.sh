#!/usr/bin/env bash
# 在 Linux 宿主机上统计实验台各类进程的 CPU 和内存，以及整机 CPU、磁盘写入（M0-6）。
# 用法：bash proc-usage.sh [采样秒数] [录像所在挂载点]
set -euo pipefail
dur="${1:-30}"
mount="${2:-/vol1}"
hz=$(getconf CLK_TCK)

classify() {
  case "$1" in
    *"easyeye-lab serve"*) echo lab ;;
    *"mediamtx /etc/easyeye/vcams.yml"*) echo vcams-mediamtx ;;
    *mediamtx*mediamtx.yml*) echo mediamtx ;;
    *ffmpeg*rawvideo*) echo motion ;;
    *ffmpeg*libopus*) echo relay ;;
    *ffmpeg*stream_loop*) echo vcam-loop ;;
    *) echo "" ;;
  esac
}

declare -A t0 role
for p in /proc/[0-9]*; do
  pid=${p#/proc/}
  cmd=$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null) || continue
  r=$(classify "$cmd")
  [[ -z "$r" ]] && continue
  read -r -a st < "$p/stat" || continue
  role[$pid]=$r
  t0[$pid]=$(( st[13] + st[14] ))
done

dev=$(basename "$(readlink -f "$(df --output=source "$mount" | tail -1)")")
read_disk() { awk -v d="$dev" '$3==d {print $10}' /proc/diskstats; }
read_cpu() { awk '/^cpu /{s=0; for(i=2;i<=NF;i++) s+=$i; print s, $5+$6}' /proc/stat; }
w0=$(read_disk); read -r c0 i0 <<<"$(read_cpu)"
sleep "$dur"
w1=$(read_disk); read -r c1 i1 <<<"$(read_cpu)"

declare -A cpu mem cnt
for pid in "${!role[@]}"; do
  [[ -r /proc/$pid/stat ]] || continue
  read -r -a st < "/proc/$pid/stat" || continue
  r=${role[$pid]}
  ticks=$(( st[13] + st[14] - t0[$pid] ))
  # 用 PSS 而不是 RSS：ffmpeg 链接了大量共享库，RSS 会把共享页面在每个进程里重复计算
  rss=$(awk '/^Pss:/{print $2}' "/proc/$pid/smaps_rollup" 2>/dev/null || awk '/^VmRSS/{print $2}' "/proc/$pid/status" 2>/dev/null || echo 0)
  cpu[$r]=$(( ${cpu[$r]:-0} + ticks ))
  mem[$r]=$(( ${mem[$r]:-0} + ${rss:-0} ))
  cnt[$r]=$(( ${cnt[$r]:-0} + 1 ))
done

printf "%-16s %5s %12s %12s\n" role procs "cpu%(1core)" "pss MB"
tc=0; tm=0
for r in lab mediamtx relay motion vcams-mediamtx vcam-loop; do
  [[ -z "${cnt[$r]:-}" ]] && continue
  pct=$(awk -v t="${cpu[$r]}" -v hz="$hz" -v d="$dur" 'BEGIN{printf "%.1f", t/hz/d*100}')
  printf "%-16s %5d %12s %12.1f\n" "$r" "${cnt[$r]}" "$pct" "$(awk -v k="${mem[$r]}" 'BEGIN{print k/1024}')"
  if [[ "$r" != vcam* ]]; then tc=$(( tc + cpu[$r] )); tm=$(( tm + mem[$r] )); fi
done
printf "%-16s %5s %12s %12.1f\n" "system under test" "" "$(awk -v t="$tc" -v hz="$hz" -v d="$dur" 'BEGIN{printf "%.1f", t/hz/d*100}')" "$(awk -v k="$tm" 'BEGIN{print k/1024}')"
echo "host cpu busy: $(awk -v c=$((c1-c0)) -v i=$((i1-i0)) 'BEGIN{printf "%.1f%%", (c-i)/c*100}') of $(nproc) vCPU; loadavg $(cut -d' ' -f1-3 /proc/loadavg)"
echo "disk $dev write: $(awk -v s=$((w1-w0)) -v d="$dur" 'BEGIN{printf "%.2f MB/s", s*512/d/1048576}')"
free -m | awk 'NR<=2'
