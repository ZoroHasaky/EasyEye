# 易家看（EasyEye）界面渲染图 v0.1

渲染图按 [05 客户端设计](../../docs/05-客户端设计.md) 绘制，用来在编码前确认界面布局和视觉风格。

- 监控画面都是示意插图，不是真实拍摄。
- 设备型号、码率、成员名称等数据都是示意。
- 二维码是随机图案，不能扫描。

## Web 改版

2026-12-12 Web 界面改版：视觉与 App 的规范（05 §3.7）一致，页面按“画面优先”重新安排，支持浅色、深色，默认跟随系统。下面的图经用户确认后，产品分五步按图做完（基础、实况、回放、登录和“我的”、管理），实现时的取舍记在 [05 §2](../../docs/05-客户端设计.md)。桌面是 1440×900，手机是 390×844（iPhone 上的 Safari）。产品的实际截图用 `dev/web/ui-shots.mjs` 导出。

| 页面 | 浅色 | 深色 | 说明 |
|---|---|---|---|
| 实况 · 宫格 | [图](png/web2-01-live-light.png) | [图](png/web2-01-live-dark.png) | 宫格铺满窗口，每格保持 16:9。房间在标题旁筛选，布局可选 1、4、9、16。格子左下角是名称和状态点，鼠标停在格子上才出现截图、回放、放大。正在连接时先显示截图 |
| 实况 · 单画面 | [图](png/web2-02-live-single-light.png) | [图](png/web2-02-live-single-dark.png) | 布局选 1，或在宫格里双击一格。画面上不压任何东西，操作在画面下面一行。下方是摄像头信息和管理员的录像、侦测开关，右侧切换摄像头 |
| 回放 | [图](png/web2-03-playback-light.png) | [图](png/web2-03-playback-dark.png) | 摄像头和日期在标题栏里选，日历从日期按钮弹出。右侧列出这一天的移动片段和没有录像的时段，点一段就跳过去 |
| 管理 · 摄像头 | [图](png/web2-04-manage-cameras-light.png) | [图](png/web2-04-manage-cameras-dark.png) | 摄像头、家庭成员、系统合成一个“管理”区，只有管理员看得到。“系统”上的圆点表示有提示要处理，代替现在的通栏提示条 |
| 手机 · 实况 | [图](png/web2-m1-live-light.png) | [图](png/web2-m1-live-dark.png) | 与 App 相同：底部标签栏、截图卡片，点卡片才开始播放 |
| 手机 · 回放 | [图](png/web2-m2-playback-light.png) | [图](png/web2-m2-playback-dark.png) | 与 App 相同的顺序：一周日期、画面、时刻、时间轴、上一个 / 播放 / 下一个、工具 |

与现行界面的主要区别：

- **导航**：桌面由顶栏改为左侧窄导航栏（实况、回放、管理、我的），手机是底部标签栏（实况、回放、我的）。成员看不到“管理”。
- **图标**：操作都用图标，和 App 是同一套（Material Icons 圆角版）。
- **颜色和尺寸**：全部取自 [web/src/styles/tokens.css](../../web/src/styles/tokens.css)，渲染图直接引用这个文件，产品也用它，两边不会不一致。
- **“1 宫格”和单画面合并**：布局选 1 就是单画面（高清、可开声音）。
- **回放画面上不再叠加时间**：摄像头自带的时间水印通常就在左上角，时刻显示在时间轴上方。

没有画图的页面（家庭成员、系统、我的、登录、邀请、添加摄像头向导、屏蔽区域）直接按同一套组件做了：登录、邀请和“我的”参照 App 的对应页面，其余沿用原来的内容、换成新的样子。

源文件在 `web2/`，公共样式和脚本是 `assets/v2.css`、`assets/v2.js`。图标表 `assets/icons-material.js` 由 `tools/gen-icons.mjs` 从 npm 包 `@material-design-icons/svg`（Apache-2.0）的 `round` 目录生成。

## Web（现行界面，1440×820，深色主题）

下面是改版前的渲染图，只保留作为添加摄像头、家庭成员、系统这几页内容上的参考，样子以上面的新图和产品为准。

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

Logo 是屋顶造型的家用小摄像头与镀膜光学镜头（[assets/logo.svg](assets/logo.svg)），对应“易家看”。

## 重新导出

修改 HTML 后执行 `bash render.sh`，脚本用无头 Edge 把页面导出到 `png/`。也可以只导出一页，例如 `bash render.sh 02-playback`。`web2/` 的页面每页导出浅色、深色两张；在浏览器里直接打开时，地址后面加 `?theme=dark` 看深色。

| 目录 | 内容 |
|---|---|
| `web2/` | Web 改版各页面的 HTML |
| `web/`、`app/` | 各页面的 HTML |
| `assets/` | 公共样式、图标、示意数据、示意画面 |
