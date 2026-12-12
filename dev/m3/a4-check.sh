#!/usr/bin/env bash
# M3-A4 实时预览检查：在已登录、停在摄像头列表的设备上，用 uiautomator 操作预览页并记录结果。
# 服务器用 dev/m3/a1.sh cams 在 fn 上启动（入户门、客厅、阳台在线，后院连不上，车库停用）。
# 用法：bash dev/m3/a4-check.sh [输出目录]，结果写入 <输出目录>/a4.log 和截图。
set -uo pipefail
export MSYS_NO_PATHCONV=1
ADB=${ADB:-/d/develops/Android/SDK/platform-tools/adb.exe}
OUT=${1:-dev/data/a4}
mkdir -p "$OUT"
LOG=$OUT/a4.log
: > "$LOG"
log() { echo "$(date +%T) $*" >> "$LOG"; }
dump() { $ADB shell uiautomator dump /sdcard/ui.xml > /dev/null; $ADB exec-out cat /sdcard/ui.xml; }
texts() { dump | grep -oE 'text="[^"]+"' | sed 's/text=//' | tr '\n' ' '; }
center() { sed -E 's/.*bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]".*/\1 \2 \3 \4/' | awk '{print int(($1+$3)/2), int(($2+$4)/2)}'; }
by_text() { dump | grep -oE "text=\"$1\"[^>]*bounds=\"[^\"]*\"" | head -1 | center; }
by_id() { dump | grep -oE "resource-id=\"$1\"[^>]*bounds=\"[^\"]*\"" | head -1 | center; }
tap_text() { local p; p=$(by_text "$1"); [ -n "$p" ] && $ADB shell input tap $p; }
tap_id() { local p; p=$(by_id "$1"); [ -n "$p" ] && $ADB shell input tap $p; }
# 切换摄像头的一行在页面下方，先滚动到底。手机上一屏放不下所有摄像头：把这一行滑回开头，再向左找。
# 平板横屏是双栏，没有这一行，点左栏的摄像头卡片
switch_to() {
  local b y x0 y0 x1 y1
  $ADB shell input swipe 1000 1100 1000 300 300; sleep 1
  y=$(dump | grep -oE 'resource-id="switch-[0-9]+"[^>]*bounds="[^"]*"' | head -1 | center | awk '{print $2}')
  if [ -z "$y" ]; then tap_id "camera-$1"; return; fi
  $ADB shell input swipe 300 "$y" 1000 "$y" 200; $ADB shell input swipe 300 "$y" 1000 "$y" 200; sleep 1
  for _ in 1 2 3 4 5 6; do
    b=$(dump | grep -oE "resource-id=\"switch-$1\"[^>]*bounds=\"[^\"]*\"" | head -1 |
      sed -E 's/.*bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]".*/\1 \2 \3 \4/')
    read -r x0 y0 x1 y1 <<< "$b"
    # 露出一半以上才点，只露出一条边时容易点偏
    if [ -n "$b" ] && [ $(( x1 - x0 )) -ge 200 ]; then
      $ADB shell input tap $(( (x0 + x1) / 2 )) $(( (y0 + y1) / 2 )); return
    fi
    $ADB shell input swipe 900 "$y" 400 "$y" 300; sleep 1
  done
}
shot() { $ADB exec-out screencap -p > "$OUT/$1.png"; }
# 预览页上的提示文字（连接中、离线等），没有时为空
overlay() { dump | grep -oE '<node[^>]*resource-id="overlay"[^>]*>' | grep -oE 'text="[^"]*"' | head -1; }
# 等到没有遮罩（出画面），返回用时（毫秒），超时返回 timeout
wait_playing() {
  local t0=$(date +%s%N) limit=${1:-15}
  while :; do
    [ -z "$(overlay)" ] && { echo $(( ($(date +%s%N) - t0) / 1000000 )); return; }
    [ $(( ($(date +%s%N) - t0) / 1000000000 )) -ge "$limit" ] && { echo timeout; return; }
    sleep 0.3
  done
}

# 竖屏
$ADB shell settings put system accelerometer_rotation 0
$ADB shell settings put system user_rotation 0
sleep 2
$ADB logcat -c

log "打开入户门"
tap_text 入户门; sleep 0.5
log "首帧（含 uiautomator 开销）: $(wait_playing) ms"
log "页面: $(texts)"
shot 01-live

log "切换码流"
tap_id stream; sleep 0.5
log "切换后出画面: $(wait_playing) ms; 码流标签: $(dump | grep -oE 'text="(高清|流畅)"' | head -1)"
shot 02-stream

log "打开声音"
tap_id mute; sleep 1
log "声音按钮: $(texts | grep -oE '"(已静音|声音)"' | head -1); 提示: $(dump | grep -oE '<node[^>]*resource-id="hint"[^>]*>' | grep -oE 'text="[^"]*"')"
tap_id mute

log "截图"
tap_id snapshot; sleep 2
log "相册: $($ADB shell 'ls /sdcard/Pictures/易家看/ 2>/dev/null | tail -1')"

log "切换到后院（连不上）"
switch_to 4; sleep 3
log "后院遮罩: $(overlay)"
shot 03-offline

log "切换到车库（停用）"
switch_to 5; sleep 2
log "车库遮罩: $(overlay)"

log "切换到客厅"
switch_to 2; sleep 0.5
log "客厅出画面: $(wait_playing) ms"

log "全屏"
tap_id fullscreen; sleep 3
# 新建的模拟器上第一次有 App 进入全屏时，系统弹出“Viewing full screen”的提示，返回键先被它用掉，
# App 退不出全屏：有这个提示时先点掉
tap_id "com.android.systemui:id/ok" && sleep 1
# 手机上全屏会转成横屏，平板上画面占满窗口。全屏时操作在画面右侧的深色栏里（fs-snapshot 等），
# 下方的快捷操作（snapshot 等）不在界面上
log "全屏后: $($ADB shell dumpsys window | grep -oE 'mCurrentRotation=[^ ]+' | head -1); 截图按钮: $(by_id snapshot)"
shot 04-fullscreen
$ADB shell input keyevent 4; sleep 3
log "返回键退出全屏: $($ADB shell dumpsys window | grep -oE 'mCurrentRotation=[^ ]+' | head -1); 截图按钮: $(by_id snapshot)"

log "进入后台 10 秒"
$ADB shell input keyevent 3; sleep 10
log "后台时 App 的连接（应为 0 个 WHEP 会话）：见服务端日志"
$ADB shell am start -n com.easyeye.app/.MainActivity > /dev/null
log "回到前台出画面: $(wait_playing) ms"

log "返回列表"
tap_id back; sleep 2
# 截断用 awk：cut -c 在这里按字节截，会把一个汉字截成两半
log "列表: $(texts | awk '{ print substr($0, 1, 40) }')"
$ADB logcat -d | grep -E "AndroidVideoDecoder: (Initializing|Decoder format)|MediaCodecVideoRenderer|ExoPlayerImpl: Init" | awk '{ print substr($0, 1, 160) }' >> "$LOG"
log "完成"
