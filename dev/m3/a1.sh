#!/usr/bin/env bash
# M3-A1 联调：在 fn 上用正式镜像起一个临时服务器（端口 18802），再在本机对它运行 LiveServerTest。
# 前提：fn 上已有 easyeye:ci 镜像（dev/data/fn 的 image.sh），脚本放在 /vol1/1000/easyeye-ci/a1.sh。
# 用法（Git Bash）：
#   在 fn 上：./a1.sh start        # 初始化管理员 admin / kitchen-window-42
#   在本机：  EASYEYE_A1_URL=http://192.168.10.78:18802 EASYEYE_A1_USER=admin EASYEYE_A1_PASS=kitchen-window-42 \
#             ./gradlew :app:testDebugUnitTest --tests '*LiveServerTest*'
#   在 fn 上：./a1.sh stop
set -uo pipefail
cd /vol1/1000/easyeye-ci
export DOCKER_CONFIG=/vol1/1000/.docker
if [ "${1:-start}" = stop ]; then
  sg docker -c "docker rm -f easyeye-a1" > /dev/null 2>&1
  rm -rf a1-data
  echo stopped
  exit 0
fi
sg docker -c "docker rm -f easyeye-a1" > /dev/null 2>&1
rm -rf a1-data && mkdir -p a1-data/data a1-data/rec
sg docker -c "docker run -d --name easyeye-a1 --user 1000:1001 -e EASYEYE_HTTP_PORT=18802 -e EASYEYE_MTX_PORT_BASE=38000 -e EASYEYE_WEBRTC_PORT=38189 -e TZ=Asia/Shanghai -p 18802:18802 \
  -v /vol1/1000/easyeye-ci/a1-data/data:/data -v /vol1/1000/easyeye-ci/a1-data/rec:/recordings \
  --health-interval=2s --health-start-period=1s easyeye:ci" > /dev/null
for i in $(seq 1 30); do
  h=$(sg docker -c "docker inspect -f '{{.State.Health.Status}}' easyeye-a1" 2>/dev/null)
  [ "$h" = healthy ] && break
  sleep 1
done
code=$(sg docker -c "docker exec easyeye-a1 easyeye setup-code" 2>&1)
curl -s -m 10 -o /dev/null -w 'setup %{http_code}\n' -H 'Content-Type: application/json' -X POST http://127.0.0.1:18802/api/v1/setup \
  -d "{\"setupCode\":\"$code\",\"username\":\"admin\",\"password\":\"kitchen-window-42\",\"serverName\":\"A1 联调\",\"timezone\":\"Asia/Shanghai\"}"
echo "health=$h"
