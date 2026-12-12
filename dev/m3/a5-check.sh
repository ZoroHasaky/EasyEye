#!/usr/bin/env bash
# M3-A5 回放检查：在已登录、停在主页的设备上，用 uiautomator 操作回放页并记录结果。
# 服务器用 dev/m3/a1.sh cams 在 fn 上启动，等几分钟让虚拟摄像头录下录像和移动片段。
# 用法：bash dev/m3/a5-check.sh [输出目录]，结果写入 <输出目录>/a5.log 和截图。
set -uo pipefail
export MSYS_NO_PATHCONV=1
ADB=${ADB:-/d/develops/Android/SDK/platform-tools/adb.exe}
OUT=${1:-dev/data/a5}
mkdir -p "$OUT"
LOG=$OUT/a5.log
: > "$LOG"
log() { echo "$(date +%T) $*" >> "$LOG"; }
dump() { $ADB shell uiautomator dump /sdcard/ui.xml > /dev/null; $ADB exec-out cat /sdcard/ui.xml; }
center() { sed -E 's/.*bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]".*/\1 \2 \3 \4/' | awk '{print int(($1+$3)/2), int(($2+$4)/2)}'; }
# 每个节点一行：text、resource-id、bounds。Compose 的文字常在带 testTag 节点的子节点上
nodes() { dump | sed 's/<node/\n<node/g' | grep -oE 'text="[^"]*" resource-id="[^"]*"|bounds="[^"]*"' | paste - -; }
bounds() { nodes | grep "resource-id=\"$1\"" | head -1 | grep -oE 'bounds="[^"]*"'; }
tap_id() { local p; p=$(bounds "$1" | center); [ -n "$p" ] && $ADB shell input tap $p; }
# 节点自己的文字；没有时取它下面第一个有文字的子节点
txt() { nodes | awk -v id="resource-id=\"$1\"" 'f && /text="[^"]+"/ {print; exit} index($0, id) {f=1; if ($0 ~ /text="[^"]+"/) {print; exit}}' | grep -oE 'text="[^"]*"' | sed 's/text=//'; }
has() { [ -n "$(bounds "$1")" ] && echo 有 || echo 无; }
shot() { $ADB exec-out screencap -p > "$OUT/$1.png"; }
# 屏幕高度。模拟器改过分辨率时 wm size 有两行（Physical、Override），取后一行
HEIGHT=$($ADB shell wm size | tr -d '\r' | grep -oE '[0-9]+' | tail -1)
# 向上滚动，直到控件完整显示（最多 6 次）。节点的范围只算露出来的部分，所以拿滚动区域的下沿来比：
# 控件的下沿高于它才是完整显示，贴着它的是只露出一条边。只露出一条边时点它的中心离屏幕底部的
# 导航栏、平板的任务栏太近，点不中。页面里没有滚动区域（全屏）时不用滚动
show() {
  local xml vb b
  for _ in 1 2 3 4 5 6; do
    xml=$(dump | sed 's/<node/\n<node/g')
    vb=$(echo "$xml" | grep 'scrollable="true"' | grep -oE 'bounds="[^"]*"' | sed -E 's/.*\]\[[0-9]+,([0-9]+)\]"/\1/' | sort -n | tail -1)
    b=$(echo "$xml" | grep "resource-id=\"$1\"" | head -1 | grep -oE 'bounds="[^"]*"' | sed -E 's/.*\]\[[0-9]+,([0-9]+)\]"/\1/')
    [ -n "$b" ] && [ "$b" -lt "${vb:-$(( HEIGHT + 1 ))}" ] && return
    # 在画面下方的内容区里滑动：画面本身不滚动
    $ADB shell input swipe 1000 $(( HEIGHT * 3 / 4 )) 1000 $(( HEIGHT * 5 / 8 )) 300; sleep 0.5
  done
}
tap() { show "$1"; tap_id "$1"; }
# 当前播放时刻：读视频左上角的时间戳（“日期 时刻”），页面滚动后它仍在屏幕上
now() { txt stamp | tr -d '"' | awk '{print $2}'; }
# 时钟（HH:MM:SS）换算成秒
secs() { echo "$1" | tr -d '"' | awk -F: '{print $1*3600+$2*60+$3}'; }

log "打开回放标签"
tap_id tab-playback; sleep 6
log "摄像头: $(txt pb-camera) 时钟: $(now) 状态: $(txt pb-status)"
log "副标题: $(dump | grep -oE 'text="[0-9]+月[0-9]+日[^"]*"')"
shot 01-playback

a=$(secs "$(now)"); sleep 4; b=$(secs "$(now)")
log "1× 播放 4 秒，时钟前进 $((b - a)) 秒"

log "倍速"
tap speed; sleep 1
log "倍速: $(txt speed)"
a=$(secs "$(now)"); sleep 4; b=$(secs "$(now)")
log "2× 播放 4 秒，时钟前进 $((b - a)) 秒"
tap speed; tap speed; tap speed; sleep 1
log "回到: $(txt speed)"

log "暂停"
tap play; sleep 2
a=$(now); sleep 3
log "暂停 3 秒前后: $a / $(now)"
tap play; sleep 2

log "上一个移动"
before=$(now)
tap prev-seg; sleep 4
log "跳转: $before → $(now)，提示: $(txt pb-status)"
shot 02-prev

show timeline
log "时间轴点击（24 小时档的 1/4 处，06:00；没有录像时从之后的第一段开始）"
tl=$(bounds timeline | sed -E 's/bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]"/\1 \2 \3 \4/')
read -r x0 y0 x1 y1 <<< "$tl"
$ADB shell input tap $(( x0 + (x1 - x0) / 4 )) $(( (y0 + y1) / 2 )); sleep 5
log "点击后时钟: $(now) 状态: $(txt pb-status)"

log "缩放到 10 分钟"
tap zoom-2; sleep 1
log "点击时间轴右侧 3/4 处"
$ADB shell input tap $(( x0 + (x1 - x0) * 3 / 4 )) $(( (y0 + y1) / 2 )); sleep 4
log "时钟: $(now)"
log "拖动平移（不跳转）"
c1=$(secs "$(now)")
$ADB shell input swipe $(( x0 + (x1 - x0) / 2 )) $(( (y0 + y1) / 2 )) $(( x0 + (x1 - x0) * 3 / 4 )) $(( (y0 + y1) / 2 )) 400; sleep 2
c2=$(secs "$(now)")
log "平移前后时钟差 $((c2 - c1)) 秒（只是播放的时间，没有跳转）"
shot 03-zoom
tap zoom-0

log "日历"
tap_id calendar; sleep 2
log "日历: $(dump | grep -oE 'text="[0-9]+ 年 [0-9]+ 月"')"
shot 04-calendar
$ADB shell input keyevent 4; sleep 1

log "换摄像头（保留时刻）"
before=$(now)
# 点标题右侧的摄像头名称，在弹出的面板里选第二台（客厅）
tap_id pb-camera; sleep 2; tap_id pb-cam-2; sleep 6
log "摄像头: $(txt pb-camera) 时钟: $before → $(now)"

log "进入后台再回来"
$ADB shell input keyevent 3; sleep 5
$ADB shell am start -n com.easyeye.app/.MainActivity > /dev/null; sleep 6
log "回来后时钟: $(now) 状态: $(txt pb-status)"

log "从实况进入回放"
tap_id tab-live; sleep 3
# 卡片列表点卡片；显示方式是多画面时没有卡片，点那一格进入单画面
tap_id camera-3 || tap_id tile-3; sleep 4
tap playback; sleep 7
log "回放页: $(txt pb-camera) 返回按钮: $(has back) 时钟: $(now)"
tap_id back; sleep 2
tap_id back; sleep 2
log "完成"
