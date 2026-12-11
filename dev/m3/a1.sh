#!/usr/bin/env bash
# M3 联调：在 fn 上用正式镜像起一个临时服务器（端口 18802），初始化管理员 admin / kitchen-window-42。
# 前提：fn 上已有 easyeye:ci 镜像（dev/data/fn 的 image.sh），脚本放在 /vol1/1000/easyeye-ci/a1.sh。
# 用法（在 fn 上）：
#   ./a1.sh start        # 只初始化
#   ./a1.sh cams         # 初始化，再添加两个房间和 5 台摄像头（3 台 fn 的虚拟摄像头、1 台连不上、1 台停用）
#   ./a1.sh stop
# 本机联调网络层（M3-A1）：
#   EASYEYE_A1_URL=http://192.168.10.78:18802 EASYEYE_A1_USER=admin EASYEYE_A1_PASS=kitchen-window-42 \
#     ./gradlew :app:testDebugUnitTest --tests '*LiveServerTest*'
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
# host 网络：虚拟摄像头在 fn 的 127.0.0.1:28554；端口避开 8800 上的测试实例和 M0 实验台
sg docker -c "docker run -d --name easyeye-a1 --network host --user 1000:1001 -e EASYEYE_HTTP_PORT=18802 -e EASYEYE_MTX_PORT_BASE=38000 -e EASYEYE_WEBRTC_PORT=38189 -e TZ=Asia/Shanghai \
  -v /vol1/1000/easyeye-ci/a1-data/data:/data -v /vol1/1000/easyeye-ci/a1-data/rec:/recordings \
  --health-interval=2s --health-start-period=1s easyeye:ci" > /dev/null
for i in $(seq 1 30); do
  h=$(sg docker -c "docker inspect -f '{{.State.Health.Status}}' easyeye-a1" 2>/dev/null)
  [ "$h" = healthy ] && break
  sleep 1
done
B=http://127.0.0.1:18802/api/v1
c() { curl -s -m 10 -H 'Content-Type: application/json' "$@"; }
code=$(sg docker -c "docker exec easyeye-a1 easyeye setup-code" 2>&1)
c -o /dev/null -w 'setup %{http_code}\n' -X POST $B/setup \
  -d "{\"setupCode\":\"$code\",\"username\":\"admin\",\"password\":\"kitchen-window-42\",\"serverName\":\"A1 联调\",\"timezone\":\"Asia/Shanghai\"}"
echo "health=$h"
[ "${1:-start}" = cams ] || exit 0

tok=$(c -X POST $B/auth/login -d '{"username":"admin","password":"kitchen-window-42","client":"android","deviceName":"a1.sh"}' | grep -o '"accessToken":"[^"]*"' | cut -d'"' -f4)
A="Authorization: Bearer $tok"
door=$(c -H "$A" -X POST $B/rooms -d '{"name":"门口"}' | grep -o '"id":[0-9]*' | cut -d: -f2)
living=$(c -H "$A" -X POST $B/rooms -d '{"name":"客厅"}' | grep -o '"id":[0-9]*' | cut -d: -f2)
V=rtsp://127.0.0.1:28554
add() { c -H "$A" -o /dev/null -w "add $1 %{http_code}\n" -X POST $B/cameras -d "$2"; }
add 入户门 "{\"name\":\"入户门\",\"roomId\":$door,\"mainUrl\":\"$V/vcam1_main\",\"subUrl\":\"$V/vcam1_sub\"}"
add 客厅 "{\"name\":\"客厅\",\"roomId\":$living,\"mainUrl\":\"$V/vcam4_main\",\"subUrl\":\"$V/vcam4_sub\"}"
add 阳台 "{\"name\":\"阳台\",\"roomId\":$living,\"mainUrl\":\"$V/vcam6_main\"}"
add 后院 "{\"name\":\"后院\",\"mainUrl\":\"rtsp://127.0.0.1:28554/no_such_cam\"}"
add 车库 "{\"name\":\"车库\",\"enabled\":false,\"mainUrl\":\"$V/vcam1_main\"}"
