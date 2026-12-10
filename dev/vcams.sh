#!/usr/bin/env bash
# 启动虚拟摄像头（docs/07 §3.3）：一个只监听本机的 MediaMTX，加上用 ffmpeg 生成测试画面的推流进程。
# 用法：bash dev/vcams.sh start|stop|status
# 地址：rtsp://127.0.0.1:28554/vcam{1..4}/{main,sub}
set -euo pipefail
dev="$(cd "$(dirname "$0")" && pwd)"
bin="$dev/bin"
run="$dev/data/vcams"
FFMPEG="${FFMPEG:-$bin/ffmpeg/ffmpeg.exe}"
MEDIAMTX="${MEDIAMTX:-$bin/mediamtx/mediamtx.exe}"
URL=rtsp://127.0.0.1:28554
# drawtext 需要字体文件；Windows 用 Consolas，其他系统用 DejaVu
FONT="${VCAM_FONT:-C\\:/Windows/Fonts/consola.ttf}"
[[ -f /usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf ]] && FONT="${VCAM_FONT:-/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf}"
# vcam4 每次推流的时长和中断时长（秒），模拟摄像头掉线
FLAP_ON="${VCAM_FLAP_ON:-1800}"
FLAP_OFF="${VCAM_FLAP_OFF:-120}"

osd() { # 画面上叠加摄像头名称、本机时间和帧序号，用于观察延迟和断流
  echo "drawtext=fontfile='$FONT':fontsize=$2:fontcolor=white:box=1:boxcolor=black@0.45:x=16:y=16:text='$1  %{localtime\\:%Y-%m-%d %H\\\\\\:%M\\\\\\:%S}  #%{n}'"
}

vcam4_loop() {
  while true; do
    echo "$(date +%T) vcam4 online ${FLAP_ON}s"
    timeout "$FLAP_ON" "$FFMPEG" -hide_banner -loglevel warning -re \
      -f lavfi -i testsrc2=size=1280x720:rate=15 -vf "$(osd vcam4 32)" \
      -c:v libx264 -preset veryfast -tune zerolatency -g 30 -bf 0 -b:v 1M -pix_fmt yuv420p -an \
      -f rtsp -rtsp_transport tcp "$URL/vcam4/main" || true
    echo "$(date +%T) vcam4 offline ${FLAP_OFF}s"
    sleep "$FLAP_OFF"
  done
}

start_bg() { # 名称 命令...
  local name="$1"; shift
  ( "$@" >"$run/$name.log" 2>&1 & echo $! >"$run/$name.pid" )
}

start() {
  mkdir -p "$run"
  start_bg mediamtx "$MEDIAMTX" "$dev/vcams/mediamtx.yml"
  sleep 1

  # vcam1：H.264 1080p 25fps，关键帧 2 秒，AAC；子码流 H.264 640×360
  start_bg vcam1 "$FFMPEG" -hide_banner -loglevel warning -re \
    -f lavfi -i testsrc2=size=1920x1080:rate=25 -f lavfi -i sine=frequency=440:sample_rate=48000 \
    -filter_complex "[0:v]$(osd vcam1 40),split=2[m][s0];[s0]scale=640:360[s]" \
    -map "[m]" -map 1:a -c:v libx264 -preset veryfast -tune zerolatency -g 50 -bf 0 -b:v 2M -pix_fmt yuv420p \
    -c:a aac -b:a 64k -f rtsp -rtsp_transport tcp "$URL/vcam1/main" \
    -map "[s]" -map 1:a -c:v libx264 -preset veryfast -tune zerolatency -g 50 -bf 0 -b:v 400k -pix_fmt yuv420p \
    -c:a aac -b:a 32k -f rtsp -rtsp_transport tcp "$URL/vcam1/sub"

  # vcam2：H.265 1080p，G.711 A-law；子码流 H.264 640×360
  start_bg vcam2 "$FFMPEG" -hide_banner -loglevel warning -re \
    -f lavfi -i testsrc2=size=1920x1080:rate=15 -f lavfi -i sine=frequency=660:sample_rate=8000 \
    -filter_complex "[0:v]$(osd vcam2 40),split=2[m][s0];[s0]scale=640:360[s]" \
    -map "[m]" -map 1:a -c:v libx265 -preset ultrafast -tune zerolatency -x265-params keyint=30:bframes=0:log-level=error \
    -b:v 1500k -pix_fmt yuv420p -c:a pcm_alaw -ar 8000 -ac 1 -f rtsp -rtsp_transport tcp "$URL/vcam2/main" \
    -map "[s]" -map 1:a -c:v libx264 -preset veryfast -tune zerolatency -g 30 -bf 0 -b:v 300k -pix_fmt yuv420p \
    -c:a pcm_alaw -ar 8000 -ac 1 -f rtsp -rtsp_transport tcp "$URL/vcam2/sub"

  # vcam3：H.264 带 B 帧，关键帧 8 秒，无音频，无子码流
  start_bg vcam3 "$FFMPEG" -hide_banner -loglevel warning -re \
    -f lavfi -i testsrc2=size=1280x720:rate=25 -vf "$(osd vcam3 32)" \
    -c:v libx264 -preset veryfast -g 200 -bf 2 -b:v 1500k -pix_fmt yuv420p -an \
    -f rtsp -rtsp_transport tcp "$URL/vcam3/main"

  # vcam4：H.264 720p，无音频，周期性断流
  start_bg vcam4 vcam4_loop
  sleep 2
  status
}

stop() {
  for f in "$run"/*.pid; do
    [[ -f "$f" ]] || continue
    kill "$(cat "$f")" 2>/dev/null || true
    rm -f "$f"
  done
  # Windows 下 Git Bash 的 kill 不一定能结束原生进程，按进程名兜底
  if command -v taskkill >/dev/null; then
    for exe in ffmpeg.exe mediamtx.exe; do
      wmic process where "name='$exe' and commandline like '%28554%'" call terminate >/dev/null 2>&1 || true
    done
  fi
  echo "stopped"
}

status() {
  for f in "$run"/*.pid; do
    [[ -f "$f" ]] || continue
    local name pid; name="$(basename "$f" .pid)"; pid="$(cat "$f")"
    if kill -0 "$pid" 2>/dev/null; then echo "$name: running ($pid)"; else echo "$name: exited, see $run/$name.log"; fi
  done
}

case "${1:-}" in
  start) start ;;
  stop) stop ;;
  status) status ;;
  *) echo "usage: $0 start|stop|status" >&2; exit 2 ;;
esac
