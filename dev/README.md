# 开发环境

## 准备

| 工具 | 说明 |
|---|---|
| Go 1.27 | 服务端 |
| Node.js 24 + pnpm 10 | Web |
| Android SDK、JDK 17 及以上 | Android；Android Studio 自带的 JBR 即可，设置 `JAVA_HOME` 指向它 |
| MediaMTX、ffmpeg | 放在 `dev/bin/mediamtx/`、`dev/bin/ffmpeg/`（不提交到仓库）。下载时校验 SHA-256，见 08 §3 |

真实摄像头的地址和账号密码写在 `dev/.env.local`（已列入 .gitignore）。格式：

```
CAM1_HOST=192.168.10.93
CAM1_RTSP_PORT=554
CAM1_MAIN_PATH=stream1
CAM1_SUB_PATH=stream2
CAM1_USER=admin
CAM1_PASS=...
```

在 Git Bash 中，以 `/` 开头的环境变量值会被改写成 Windows 路径，所以路径不写开头的 `/`。

## 检查

```bash
bash scripts/check.sh            # 服务端、Web、Android 全部检查
bash scripts/check.sh server web # 只检查部分
```

## M0 实验台

实验台（`server/cmd/easyeye-lab`）把 MediaMTX、内部鉴权、钩子、音频中继、移动侦测、WHEP / LL-HLS 代理和回放原型放在一起运行，用于技术验证，不是正式产品。

```bash
bash dev/vcams.sh start                  # 虚拟摄像头：rtsp://127.0.0.1:28554/vcam{1..4}/{main,sub}
LAB_TOKEN=12345678 bash dev/lab.sh       # 启动实验台，日志里打印测试页地址
bash dev/lab.sh segments                 # 列出录像文件、时长、关键帧间隔和文件间空隙
bash dev/lab-stop.sh                     # 停止实验台
bash dev/vcams.sh stop                   # 停止虚拟摄像头
```

| 环境变量 | 作用 |
|---|---|
| `LAB_TOKEN` | 固定测试页的访问码（默认每次启动随机生成 8 位数字） |
| `LAB_MOTION=0` | 不启动移动侦测 |
| `LAB_MOTION_THREADS=1` | 移动侦测的 ffmpeg 使用单线程解码 |
| `LAB_MOTION_DUMP=1` | 每次判定为移动时，把前一帧、当前帧、背景和变化掩码保存到 `dev/data/lab/motion/` |

测试页：

| 地址 | 内容 |
|---|---|
| `http://<本机IP>:8800/?t=<访问码>` | 所有摄像头的 WebRTC / LL-HLS 播放和统计 |
| `/?vod=2&ago=300` | 回放测试：首帧、拖动、4 倍速跨文件 |

无头浏览器自动测试：

```bash
node dev/m0/browser-check.mjs webrtc hls                 # 全部摄像头
QUERY="cams=1&streams=main" node dev/m0/browser-check.mjs webrtc
QUERY="vod=2&ago=200" node dev/m0/browser-check.mjs vod
bash dev/m0/relay-restart.sh 8                          # 反复结束音频中继，检查能否恢复
```

## Android 播放验证（M0-4）

调试包里只有验证页面：填写实验台地址（例如 `http://192.168.10.204:8800`）和访问码，可以测试 WebRTC、LL-HLS 和回放。

```bash
cd android && ./gradlew :app:assembleDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

手机需要和电脑在同一局域网，电脑的防火墙要允许 easyeye-lab.exe（8800/tcp）和 mediamtx.exe（8189/udp、8189/tcp）的入站连接。
