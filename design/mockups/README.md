# 易家看（EasyEye）界面渲染图 v0.1

渲染图按 [05 客户端设计](../../docs/05-客户端设计.md) 绘制，用来在编码前确认界面布局和视觉风格。

- 监控画面都是示意插图，不是真实拍摄。
- 设备型号、码率、成员名称等数据都是示意。
- 二维码是随机图案，不能扫描。

## Web（1440×820，深色主题）

| 图 | 页面 | 对应需求 |
|---|---|---|
| [web-01-live.png](png/web-01-live.png) | 实时预览：9 宫格，含在线、正在连接、离线三种状态，以及鼠标悬停时的控制条 | L-01、L-03、L-04、C-05 |
| [web-02-playback.png](png/web-02-playback.png) | 录像回放：日历、24 小时时间轴（蓝色为有录像，橙色为移动片段，灰色为无录像）、上一段 / 下一段、倍速 | P-01～P-04 |
| [web-03-add-camera-discover.png](png/web-03-add-camera-discover.png) | 添加摄像头第 1 步：局域网发现 ONVIF 设备 | C-02～C-04 |
| [web-04-add-camera-check.png](png/web-04-add-camera-check.png) | 添加摄像头第 3 步：码流检测结果、设置建议、录像与侦测设置、存储预估 | C-01、R-02、M-01 |
| [web-05-members.png](png/web-05-members.png) | 家庭成员：成员列表、按摄像头授权、邀请二维码 | U-01～U-03 |
| [web-06-system.png](png/web-06-system.png) | 系统状态：存储、CPU、内存、摄像头状态、外网访问（含明文 HTTP 警告）、服务器指纹 | D-03、N-04 |

## Android（412×915，浅色主题）

> App 的界面在 2026-12-12 改版（底部导航、卡片列表、主色 `#3370FF`、深色主题，见 [05 §3.7](../../docs/05-客户端设计.md)）。下面的渲染图是改版前画的，只用来说明各页面有哪些内容；布局和颜色以 App 和 05 §3.7 为准。

| 图 | 页面 |
|---|---|
| [app-board.png](png/app-board.png) | 总览：前 5 个页面并排 |
| [app-a1-cameras.png](png/app-a1-cameras.png) | 摄像头列表：按房间筛选，显示连接方式（局域网 / 外网） |
| [app-a2-live.png](png/app-a2-live.png) | 实时预览：截图、声音、高清 / 流畅、回放入口；管理员可见录像和侦测开关 |
| [app-a3-playback.png](png/app-a3-playback.png) | 录像回放：按周选日期，时间轴中线为播放位置 |
| [app-a4-add-server.png](png/app-a4-add-server.png) | 添加服务器：扫码、局域网发现、手动输入 |
| [app-a5-verify-server.png](png/app-a5-verify-server.png) | 首次连接时核对服务器指纹（05 §3.2） |
| [app-a6-landscape.png](png/app-a6-landscape.png) | 横屏全屏预览 |

## 超出现有设计、需要确认的内容

- **App 实时预览页下方**增加了两块，05 §3.4 中没有：
  - “今天的移动”概览：调用时间轴接口，需要回放权限，没有权限时隐藏；
  - “切换摄像头”横向列表。
- **Web 系统页**显示“最近外网连接”，数据取自会话记录（最后活跃时间和 IP）。

## 视觉规范

| 项目 | Web（深色） | Android（浅色） |
|---|---|---|
| 背景 / 面板 | `#0D0F13` / `#14171D` | `#F3F5F9` / `#FFFFFF` |
| 主色 | `#4F8CFF` | `#2F6FED` |
| 移动片段 | `#F5A623` | `#F09A0E` |
| 录像中 / 离线 | `#F05252` / 灰色 | `#E5484D` / 灰色 |
| 字体 | HarmonyOS Sans SC、苹方、微软雅黑（按系统回退）；时间用等宽字体 | 同左 |

Android 一列是渲染图里的取值；App 现在用的颜色见 05 §3.7。

Logo 是房子里面一只眼睛（[assets/logo.svg](assets/logo.svg)），对应“易家看”。

## 重新导出

修改 HTML 后执行 `bash render.sh`，脚本用无头 Edge 把页面导出到 `png/`。也可以只导出一页，例如 `bash render.sh 02-playback`。

| 目录 | 内容 |
|---|---|
| `web/`、`app/` | 各页面的 HTML |
| `assets/` | 公共样式、图标、示意数据、示意画面 |
