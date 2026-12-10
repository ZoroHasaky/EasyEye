# M0 实验台部署（M0-6 压力测试）

在 Linux NAS 上用 Docker 运行 M0 实验台和虚拟摄像头，测量 8 路录像、音频转码和移动侦测的资源占用。这不是正式产品的部署方式，正式部署见 `deploy/compose.yaml`。

## 准备上传目录

在开发机上（Windows 用 Git Bash）：

```bash
B=dev/data/fn-build
mkdir -p $B/build
(cd server && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o ../$B/build/easyeye-lab ./cmd/easyeye-lab)
cp web/node_modules/hls.js/dist/hls.min.js deploy/lab/Dockerfile $B/build/
cp deploy/lab/compose.yaml deploy/lab/lab.json dev/m0/proc-usage.sh $B/
bash deploy/lab/gen-vcams.sh > $B/vcams.yml
bash dev/m0/make-clips.sh $B/clips        # 3 组循环片段，约 100 MB
```

把 `$B` 上传到 NAS，例如 `/vol1/1000/easyeye-m0`，然后在同一目录下新建 `lab.env`，权限设为 600：

```
CAM1_HOST=192.168.10.93
CAM1_RTSP_PORT=554
CAM1_MAIN_PATH=stream1
CAM1_SUB_PATH=stream2
CAM1_USER=admin
CAM1_PASS=...
LAB_TOKEN=8 位数字访问码
```

## 构建与启动

```bash
cd /vol1/1000/easyeye-m0
docker build -t easyeye-lab:m0 build
PUID=$(id -u) PGID=$(id -g) docker compose up -d
docker logs -f easyeye-lab            # 日志里有测试页地址
```

如果 `$HOME` 不可写（飞牛 fnOS 上普通用户的 `/home/<用户>` 可能不存在），docker 命令前加 `DOCKER_CONFIG=/vol1/1000/.docker`。

## 测量

```bash
bash proc-usage.sh 60 /vol1           # 采样 60 秒：各类进程的 CPU、内存，整机 CPU，录像盘写入速度
docker exec easyeye-lab easyeye-lab segments /data/recordings   # 录像文件与文件间空隙
```

| 组成 | 数量 |
|---|---|
| 摄像头 | 8 路：1 路真实摄像头（2560×1440）+ 7 路虚拟摄像头（1080p，3 路 AAC、2 路 G.711、2 路无音频） |
| 录像 | 8 路主码流，每 15 分钟一个文件，保留 60 分钟 |
| 音频转码 | 6 路（有音频的摄像头） |
| 移动侦测 | 8 路子码流，单线程解码 |

虚拟摄像头用 `-c copy` 循环推送预先编码好的片段，几乎不占 CPU，测量结果只反映被测系统。

## 停止与清理

```bash
docker compose down
docker image rm easyeye-lab:m0
rm -rf /vol1/1000/easyeye-m0          # 包括录像和 lab.env
```
