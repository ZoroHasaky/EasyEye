#!/usr/bin/env bash
# 在本地构建签名的 release APK（docs/07 §6、docs/06 M4-6）。
# 签名密钥只在本机，不提交、不上传：
#   EASYEYE_KEYSTORE           密钥库文件（.jks）
#   EASYEYE_KEYSTORE_PASSWORD  密钥库密码
#   EASYEYE_KEY_ALIAS          密钥别名，默认 easyeye
#   EASYEYE_KEY_PASSWORD       密钥密码，默认与密钥库密码相同
# 第一次使用时生成密钥库（有效期 30 年；丢失后无法发布覆盖安装的更新，务必离线备份两份）：
#   keytool -genkeypair -keystore easyeye-release.jks -alias easyeye -keyalg RSA -keysize 4096 -validity 10950 -dname "CN=EasyEye"
# 用法：bash dev/release/apk.sh 1.0.0
# 结果：dev/data/release/easyeye-<版本>.apk（及 .sha256），并复制到 deploy/apk/easyeye.apk 供构建镜像。
set -euo pipefail
version=${1:?用法: apk.sh <版本号，例如 1.0.0>}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "版本号不是 SemVer: $version" >&2; exit 1; }
: "${EASYEYE_KEYSTORE:?请设置 EASYEYE_KEYSTORE}"
: "${EASYEYE_KEYSTORE_PASSWORD:?请设置 EASYEYE_KEYSTORE_PASSWORD}"
[ -f "$EASYEYE_KEYSTORE" ] || { echo "找不到密钥库: $EASYEYE_KEYSTORE" >&2; exit 1; }

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root/android"
./gradlew --no-daemon :app:assembleRelease "-PappVersion=$version"
apk=app/build/outputs/apk/release/app-release.apk
[ -f "$apk" ] || { echo "没有生成签名 APK（只有 app-release-unsigned.apk 时说明签名配置没有生效）" >&2; exit 1; }

# 校验签名。apksigner 在 Android SDK 的 build-tools 中
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$(sed -n 's/^sdk.dir=//p' local.properties 2>/dev/null | sed 's/\\:/:/; s/\\\\/\//g')}}
signer=$(ls -d "$sdk"/build-tools/*/ 2>/dev/null | sort -V | tail -1)
if [ -n "$signer" ]; then
  if [ -x "$signer/apksigner" ]; then "$signer/apksigner" verify --print-certs "$apk" | head -3
  elif [ -f "$signer/apksigner.bat" ]; then "$signer/apksigner.bat" verify --print-certs "$apk" | head -3
  fi
fi

out="$root/dev/data/release"
mkdir -p "$out" "$root/deploy/apk"
cp "$apk" "$out/easyeye-$version.apk"
(cd "$out" && sha256sum "easyeye-$version.apk" > "easyeye-$version.apk.sha256")
cp "$apk" "$root/deploy/apk/easyeye.apk"
echo "已生成 $out/easyeye-$version.apk"
cat "$out/easyeye-$version.apk.sha256"
