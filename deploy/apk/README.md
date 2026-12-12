# 镜像内置的 Android App

构建镜像前把签名好的 APK 放在这里，命名为 `easyeye.apk`，镜像中会放到 `/usr/share/easyeye/easyeye.apk`，
由 `/download/android` 提供下载（docs/05 §3.6）。发布流水线（docs/07 §6）先构建 APK 再构建镜像。

构建时 APK 先在单独的阶段复制并重设为 0644，再进入运行阶段，避免带上 NAS 构建目录的 ACL（docs/07 §7）。

没有 APK 时镜像照常构建，`/system/info` 不返回 `appVersion`，`/download/android` 返回 404。
APK 不提交到仓库。
