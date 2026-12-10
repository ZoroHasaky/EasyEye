#!/usr/bin/env bash
# 生成 M0-6 压力测试用的循环片段：在 NAS 上用 -c copy 循环推流，不占编码 CPU，测量结果只反映被测系统。
# 用法：bash dev/m0/make-clips.sh <输出目录>
set -euo pipefail
out="${1:?usage: make-clips.sh <dir>}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
FFMPEG="${FFMPEG:-$root/dev/bin/ffmpeg/ffmpeg.exe}"
FONT="${VCAM_FONT:-C\\:/Windows/Fonts/consola.ttf}"
mkdir -p "$out"
dur=120

clip() { # 名称 帧率 关键帧间隔(帧) 主码流码率 子码流码率 音频参数...
  local name="$1" fps="$2" gop="$3" mb="$4" sb="$5"; shift 5
  local text="drawtext=fontfile='$FONT':fontsize=44:fontcolor=white:box=1:boxcolor=black@0.45:x=20:y=20:text='$name  #%{n}'"
  local audio_in=() audio_main=() audio_sub=()
  if [[ $# -gt 0 ]]; then
    audio_in=(-f lavfi -i "sine=frequency=500:sample_rate=48000:duration=$dur")
    audio_main=(-map 1:a "$@")
    audio_sub=(-map 1:a "$@")
  fi
  "$FFMPEG" -hide_banner -loglevel error -y \
    -f lavfi -i "testsrc2=size=1920x1080:rate=$fps:duration=$dur" "${audio_in[@]}" \
    -filter_complex "[0:v]$text,split=2[m][s0];[s0]scale=640:360[s]" \
    -map "[m]" "${audio_main[@]}" -c:v libx264 -preset veryfast -tune zerolatency -g "$gop" -bf 0 \
      -b:v "$mb" -maxrate "$mb" -bufsize "$mb" -pix_fmt yuv420p "$out/${name}_main.mkv" \
    -map "[s]" "${audio_sub[@]}" -c:v libx264 -preset veryfast -tune zerolatency -g "$gop" -bf 0 \
      -b:v "$sb" -maxrate "$sb" -bufsize "$sb" -pix_fmt yuv420p "$out/${name}_sub.mkv"
  echo "$name done"
}

clip aac 25 50 2M 400k -c:a aac -b:a 64k -ac 1
clip g711 15 30 1500k 300k -c:a pcm_alaw -ar 8000 -ac 1
clip mute 25 50 2M 400k
ls -la "$out"
