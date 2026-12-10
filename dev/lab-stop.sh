#!/usr/bin/env bash
# 停止实验台及其子进程。Windows 上结束父进程不会连带结束子进程，所以按命令行逐个清理。
# 正式服务端在 Linux 上用 Pdeathsig 保证子进程随父进程退出（M1-S4）。
if command -v wmic >/dev/null 2>&1; then
  taskkill //F //IM easyeye-lab.exe >/dev/null 2>&1 || true
  wmic process where "name='mediamtx.exe' and commandline like '%lab%run%'" call terminate >/dev/null 2>&1 || true
  wmic process where "name='ffmpeg.exe' and commandline like '%18554%'" call terminate >/dev/null 2>&1 || true
else
  pkill -f 'easyeye-lab serve' || true
  pkill -f 'lab/run/mediamtx.yml' || true
  pkill -f 'ffmpeg.*18554' || true
fi
# 生成的 MediaMTX 配置里有摄像头密码，停止后删除
rm -f "$(cd "$(dirname "$0")" && pwd)/data/lab/run/mediamtx.yml"
echo "lab stopped"
