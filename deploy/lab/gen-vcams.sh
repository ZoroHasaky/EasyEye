#!/usr/bin/env bash
# 生成虚拟摄像头的 MediaMTX 配置：每路由 runOnInit 启动一个 ffmpeg，用 -c copy 循环推送 clips 里的片段。
# 用法：bash gen-vcams.sh > vcams.yml
set -euo pipefail
cat <<'EOF'
# 由 gen-vcams.sh 生成。只在本机 127.0.0.1:28554 监听。
logLevel: warn
logDestinations: [stdout]
rtspAddress: 127.0.0.1:28554
rtspTransports: [tcp]
rtmp: false
hls: false
webrtc: false
srt: false
moq: false
api: false
metrics: false
pprof: false
playback: false
authInternalUsers:
  - user: any
    ips: ["127.0.0.1", "::1"]
    permissions:
      - action: publish
      - action: read
paths:
EOF
# 摄像头编号 片段
for spec in 1:aac 2:aac 3:aac 4:g711 5:g711 6:mute 7:mute; do
  n="${spec%%:*}" clip="${spec#*:}"
  for s in main sub; do
    cat <<EOF
  vcam${n}_${s}:
    runOnInit: ffmpeg -hide_banner -loglevel error -re -stream_loop -1 -i /clips/${clip}_${s}.mkv -c copy -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:28554/vcam${n}_${s}
    runOnInitRestart: yes
EOF
  done
done
