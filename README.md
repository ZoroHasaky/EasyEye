# EasyEye（易家看）

面向家庭用户的开源、自托管视频监控系统（NVR）。在家里的 NAS 或迷你主机上用 Docker 部署一个容器，就能通过浏览器和 Android App 查看实时画面、回放 7×24 录像。录像和账号只保存在你自己的设备上，不依赖任何云服务。

## 功能

- **实时预览**：WebRTC 低延迟播放，连不通时自动改用 LL-HLS；支持主、子码流和 1/4/9/16 宫格。
- **7×24 录像**：保存摄像头的原始码流，不转码；按摄像头设置保留天数，磁盘空间不足时自动删除最旧的录像。
- **时间轴回放**：日历选日期，时间轴上标出移动侦测片段，可跳到上一个或下一个片段，支持倍速和截图。
- **添加摄像头**：手动填写 RTSP 地址、按 IP 用 ONVIF 读取码流，或在局域网中自动发现；测试连接时给出编码、分辨率和设置建议。
- **家庭成员**：按摄像头授予预览和回放权限，用链接或二维码邀请。
- **客户端**：Web（电脑和手机浏览器）和原生 Android App。服务器内置 App 安装包，可在 `http://<服务器>:8800/download/android` 下载。
- **安全**：容器以非 root 运行并去掉全部 capabilities；argon2id 密码哈希、登录限速、摄像头密码加密保存；App 先校验服务器签名再发送令牌。

首版不做告警推送、AI 识别、iOS App 和云服务。

技术栈：Go 服务端 + [MediaMTX](https://github.com/bluenviron/mediamtx) 媒体引擎 + SQLite，Web 用 Vue 3，Android 用 Kotlin + Jetpack Compose。

## Docker 部署

部署只需要一个 `docker-compose.yml` 文件，每个版本的 [GitHub Release](https://github.com/ZoroHasaky/EasyEye/releases) 都附带一份，镜像版本已固定为该版本。

### 准备

- 一台装了 Docker 和 Docker Compose 的 **x86_64** 设备（NAS、迷你主机、旧电脑），和摄像头在同一个局域网。群晖、威联通、飞牛等 NAS 在套件中心安装 Container Manager / Docker 即可。4 路 1080p 摄像头用 N100 级别的 CPU 和 4 GB 内存就够。
- 一块空间足够的硬盘存录像。每路 1080p 摄像头每天约 20～40 GB，取决于码率。
- 摄像头的 RTSP 地址、用户名和密码。常见格式：
  - 海康威视：`rtsp://IP:554/Streaming/Channels/101`（主码流），`…/102`（子码流）
  - 大华：`rtsp://IP:554/cam/realmonitor?channel=1&subtype=0`（主码流），`subtype=1`（子码流）
  - TP-LINK：`rtsp://IP:554/stream1`（主码流），`…/stream2`（子码流）
  - 萤石、乐橙等云摄像头要先在 App 里打开 RTSP 或“局域网访问”，密码通常是机身标签上的验证码

### 1. 下载 docker-compose.yml

建一个空目录放部署文件，然后下载最新版本的 `docker-compose.yml`：

```sh
mkdir -p /volume1/docker/easyeye && cd /volume1/docker/easyeye
curl -fLO https://github.com/ZoroHasaky/EasyEye/releases/latest/download/docker-compose.yml
```

也可以在 Release 页面下载后用 NAS 的文件管理器上传到这个目录。使用 Container Manager 等图形界面时，新建“项目”并选择这个目录即可。

### 2. 设置目录

易家看用两个目录保存数据，**默认都在 `docker-compose.yml` 所在的目录下**：

| 目录 | 默认位置 | 内容 | 大小 |
|---|---|---|---|
| 程序数据 | `./data` | 数据库、密钥、截图缓存、升级前的数据库备份 | 很小 |
| 录像 | `./recordings` | 所有摄像头的录像文件 | 很大，每路 1080p 每天约 20～40 GB |

录像通常应该放到大硬盘上。修改方法：打开 `docker-compose.yml`，在 `volumes` 中把**冒号左边**的路径换成你的目录，冒号右边的 `/data`、`/recordings` 不要改：

```yaml
    volumes:
      - ./data:/data
      - /volume2/监控录像:/recordings     # 改成你的大硬盘上的目录
```

然后创建这两个目录。**一定要自己先创建**：如果交给 Docker 创建，目录的属主会是 root，易家看没有权限写入，启动后会立即退出。

```sh
mkdir -p data /volume2/监控录像
ls -nd data /volume2/监控录像
# drwxr-xr-x 2 1000 1000 ...   ← 第 3、4 列是目录属主的用户 ID 和组 ID
```

容器默认以用户 `1000:1000` 运行。如果上面看到的 ID 不是 `1000 1000`，任选一种方法：

- 把目录交给 1000：`sudo chown -R 1000:1000 data /volume2/监控录像`
- 或者修改 `docker-compose.yml` 中的 `user: "1000:1000"`，以及 `tmpfs` 中 `/run/easyeye` 那一行的 `uid=1000,gid=1000`，改成目录属主的 ID。两处必须一致。

需要时也可以修改 `TZ`（家庭时区，默认 `Asia/Shanghai`）和端口，文件中每一项都有说明。

### 3. 启动

```sh
docker compose up -d
docker compose logs -f
```

看到下面这段说明启动成功，记下初始化码，按 Ctrl+C 退出日志（容器继续运行）：

```
================================================================
易家看尚未初始化。在浏览器中打开 http://<NAS 的地址>:8800 ，输入初始化码：

    ABCD-2345
...
================================================================
```

找不到这段日志时执行 `docker exec easyeye easyeye setup-code`。

### 4. 初始化并添加摄像头

1. 浏览器打开 `http://<NAS 的 IP>:8800`，输入初始化码，创建管理员账号（密码至少 8 位），确认服务器名称和时区。向导会显示录像目录的总容量和可用空间，检查它是不是你的大硬盘。
2. 在实况页点“添加摄像头”，填写主码流地址（有子码流也填上，宫格预览和移动侦测用子码流更省资源），点“测试连接”。
3. 填名称、选房间、设置保留天数，点“完成添加”。几秒后就能看到实时画面，录像同时开始。

手机上安装 Android App：用手机浏览器打开 `http://<NAS 的 IP>:8800/download/android`，或者从 Release 页面下载 APK。

### 网络模式

`docker-compose.yml` 默认使用 host 网络，局域网发现摄像头、App 自动发现服务器、WebRTC 都能直接工作。占用的端口：

| 端口 | 用途 | `docker-compose.yml` 中的设置项 |
|---|---|---|
| 8800/tcp | 网页、接口和 App | `EASYEYE_HTTP_PORT` |
| 8189/udp、8189/tcp | WebRTC 实时画面 | `EASYEYE_WEBRTC_PORT` |
| 18000 起的几个端口 | 内部端口，只监听 127.0.0.1 | `EASYEYE_MTX_PORT_BASE` |

NAS 不允许 host 网络时改用 bridge 网络，按文件末尾的注释修改：删掉 `network_mode: host`，加上 `ports` 端口映射，并在 `environment` 中加上 `EASYEYE_WEBRTC_HOSTS: "<宿主机的局域网 IP>"`。不填这个地址的话 WebRTC 连不通，只能用延迟较高的 LL-HLS。bridge 网络下不能自动发现摄像头，App 也不能自动发现服务器（扫码添加不受影响）。

### 日常维护

- **升级**：下载新版本的 `docker-compose.yml`，把你改过的目录、用户等设置照原样改好（或者只把旧文件里 `image:` 一行的版本号改成新版本），然后执行 `docker compose pull && docker compose up -d`。数据库自动迁移，迁移前自动备份到程序数据目录的 `backups/` 下。
- **备份**：停止容器后备份程序数据目录即可恢复账号、摄像头和设置；录像目录按需备份。
- **忘记管理员密码**：`docker exec -it easyeye easyeye reset-password <用户名>`。
- **查看版本**：`docker exec easyeye easyeye version`。
- **从外网访问**：推荐用 Tailscale、ZeroTier 等组网工具，不需要在路由器上映射端口。不建议直接把 8800 端口映射到公网，没有 HTTPS 时密码会明文传输。放在 HTTPS 反向代理后面时，把代理的 IP 或网段填到 `EASYEYE_TRUSTED_PROXIES`。

### 常见问题

**启动后立即退出，日志里有 `directory … is not writable by uid … gid …`**

程序数据目录或录像目录的属主与 `docker-compose.yml` 中的 `user` 不一致。按上面“设置目录”一节修改属主或 `user`，再执行 `docker compose up -d`。

**日志里有 `internal port … is listening on …` 或 `address already in use`**

宿主机上已有程序（例如 Frigate、go2rtc）占用了内部端口。把 `EASYEYE_MTX_PORT_BASE` 改成 `28000` 之类的值；8800 被占用时改 `EASYEYE_HTTP_PORT`。

**画面旁显示“LL-HLS”，延迟有几秒**

WebRTC 没有连通。检查浏览器是否装了防 WebRTC 泄漏的扩展、bridge 网络下是否填了 `EASYEYE_WEBRTC_HOSTS`、防火墙是否放行了 8189 端口（UDP 和 TCP）。

### 从源码构建

需要修改代码或构建其他架构的镜像时，使用仓库 `deploy` 目录中的 `compose.yaml`（配合 `.env`）从源码构建，步骤见 [快速开始](docs/user/快速开始.md)。

## 文档

| 文档 | 内容 |
|---|---|
| [快速开始](docs/user/快速开始.md) | 从源码部署、初始化、添加第一台摄像头和问题排查 |
| [01 需求与范围](docs/01-需求与范围.md) | 定位、功能需求、非功能指标 |
| [02 架构与技术选型](docs/02-架构与技术选型.md) | 总体架构、数据流、部署形态 |
| [03 服务端设计](docs/03-服务端设计.md) | MediaMTX 集成、录像索引、回放、存储管理、API |
| [04 安全与隐私](docs/04-安全与隐私.md) | 威胁模型、认证与授权、容器加固 |
| [05 客户端设计](docs/05-客户端设计.md) | Web 与 Android 的页面和播放实现 |
| [06 实施计划](docs/06-实施计划.md) | 里程碑与验收标准 |
| [07 工程规范](docs/07-工程规范.md) | 仓库结构、版本、测试、CI/CD |
| [变更日志](CHANGELOG.md) | 各版本的改动 |

开发环境说明见 [dev/README.md](dev/README.md)，安全问题请按 [SECURITY.md](SECURITY.md) 报告。

## 许可证

[MIT](LICENSE)
