<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useTheme } from '@/theme/mode'
import { rgba, token } from '@/theme/tokens'
import { formatClock } from '@/utils/tz'

// 时间轴（docs/05 §2.4）：canvas 绘制。三档缩放（24 小时 / 1 小时 / 10 分钟），滚轮、双指和按钮都能缩放；
// 24 小时档点击或拖动到某一时刻开始播放，放大后拖动是平移，点击才跳转。中线跟随播放时刻自动滚动。
// 移动片段画成色块，颜色深浅对应峰值强度，向前多显示 2 秒（docs/03 §7.3）。
export interface Range {
  start: number
  end: number
}
export interface MotionRange extends Range {
  /** 峰值强度 0～1 */
  peak?: number
}

const props = defineProps<{
  /** 这一天的开始和结束（毫秒，家庭时区的 0 点到次日 0 点） */
  from: number
  to: number
  recordings: Range[]
  motion: MotionRange[]
  /** 当前播放时刻 */
  position?: number
  timeZone: string
}>()
const emit = defineEmits<{ seek: [number] }>()
const { t } = useI18n()

// canvas 里用不了 CSS 变量，颜色按当前主题从设计变量取，切换主题时重画
const { resolved } = useTheme()
const colors = computed(() => {
  const v = (name: string) => token(resolved.value, name)
  return {
    track: v('line'),
    recording: rgba(v('rec-bar')),
    motion: v('motion'),
    tick: v('line-strong'),
    label: v('muted'),
    hover: rgba(v('text'), 0.45),
    playhead: v('st-recording'),
    font: v('mono'),
  }
})
const TRACK_TOP = 28
const TRACK_HEIGHT = 32
const MOTION_LEAD = 2000
/** 三档缩放：可见范围（毫秒）、刻度间隔、标签间隔 */
const ZOOMS = [
  { span: 24 * 3600_000, tick: 3600_000, label: 2 * 3600_000, key: '24h' },
  { span: 3600_000, tick: 5 * 60_000, label: 10 * 60_000, key: '1h' },
  { span: 10 * 60_000, tick: 60_000, label: 2 * 60_000, key: '10m' },
] as const

const wrap = ref<HTMLElement>()
const canvas = ref<HTMLCanvasElement>()
const width = ref(0)
const hover = ref<number>()
const zoom = ref(0)
/** 可见范围的开始；24 小时档总是这一天的 0 点 */
const viewStart = ref(props.from)

const dayspan = computed(() => props.to - props.from)
const span = computed(() => Math.min(ZOOMS[zoom.value]!.span, dayspan.value))
const viewEnd = computed(() => viewStart.value + span.value)
const clampStart = (s: number) => Math.min(props.to - span.value, Math.max(props.from, s))
const xOf = (time: number) => ((time - viewStart.value) / span.value) * width.value
const timeAt = (x: number) => viewStart.value + Math.min(1, Math.max(0, x / width.value)) * span.value

// 换了日期：回到 24 小时档
watch(
  () => props.from,
  () => {
    zoom.value = 0
    viewStart.value = props.from
  },
)

// 放大后播放时刻移出可见范围时，把它移回中间（播放时自动滚动）
watch(
  () => props.position,
  (p) => {
    if (p === undefined || zoom.value === 0 || panning) return
    const margin = span.value * 0.1
    if (p < viewStart.value + margin || p > viewEnd.value - margin)
      viewStart.value = clampStart(p - span.value / 2)
  },
)

function setZoom(z: number, anchor?: number) {
  z = Math.min(ZOOMS.length - 1, Math.max(0, z))
  if (z === zoom.value) return
  // 缩放时保持锚点（鼠标位置、双指中点或播放时刻）在屏幕上的位置不变
  const a = anchor ?? props.position ?? viewStart.value + span.value / 2
  const ratio = (a - viewStart.value) / span.value
  zoom.value = z
  viewStart.value = clampStart(a - ratio * span.value)
}

function motionColor(peak = 0.2): string {
  // 峰值 0.01 → 浅；0.3 以上 → 最深
  const k = Math.min(1, Math.max(0, (peak - 0.01) / 0.29))
  return rgba(colors.value.motion, 0.45 + k * 0.55)
}

function draw() {
  const c = canvas.value
  if (!c || !width.value) return
  const dpr = window.devicePixelRatio || 1
  const h = TRACK_TOP + TRACK_HEIGHT + 26
  c.width = Math.round(width.value * dpr)
  c.height = Math.round(h * dpr)
  c.style.height = `${h}px`
  const g = c.getContext('2d')
  if (!g) return
  g.setTransform(dpr, 0, 0, dpr, 0, 0)
  g.clearRect(0, 0, width.value, h)

  g.fillStyle = colors.value.track
  g.fillRect(0, TRACK_TOP, width.value, TRACK_HEIGHT)
  const bar = (start: number, end: number, color: string, top = TRACK_TOP, height = TRACK_HEIGHT) => {
    const x0 = Math.max(0, xOf(start))
    const x1 = Math.min(width.value, xOf(end))
    if (x1 <= x0 && !(x0 < width.value && xOf(end) >= 0)) return
    g.fillStyle = color
    // 很短的片段也至少画 2 像素，否则看不见
    g.fillRect(x0, top, Math.max(2, x1 - x0), height)
  }
  for (const r of props.recordings) bar(r.start, r.end, colors.value.recording)
  // 移动片段画在录像条的下半部分，两者重叠时都能看到
  for (const m of props.motion)
    bar(m.start - MOTION_LEAD, m.end, motionColor(m.peak), TRACK_TOP + TRACK_HEIGHT / 2, TRACK_HEIGHT / 2)

  // 刻度和标签。窄屏时标签间隔加倍
  const z = ZOOMS[zoom.value]!
  let labelEvery = z.label
  while ((labelEvery / span.value) * width.value < 44) labelEvery *= 2
  g.font = `11px ${colors.value.font}`
  g.textBaseline = 'top'
  const first = props.from + Math.ceil((viewStart.value - props.from) / z.tick) * z.tick
  for (let time = first; time <= viewEnd.value + 1; time += z.tick) {
    const x = Math.round(xOf(time)) + 0.5
    g.strokeStyle = colors.value.tick
    g.beginPath()
    g.moveTo(x, TRACK_TOP + TRACK_HEIGHT)
    g.lineTo(x, TRACK_TOP + TRACK_HEIGHT + 5)
    g.stroke()
    if ((time - props.from) % labelEvery === 0) {
      const label = time >= props.to ? '24:00' : formatClock(time, props.timeZone).slice(0, 5)
      g.fillStyle = colors.value.label
      g.textAlign = x < 20 ? 'left' : x > width.value - 20 ? 'right' : 'center'
      g.fillText(label, x, TRACK_TOP + TRACK_HEIGHT + 8)
    }
  }

  const mark = (time: number | undefined, color: string, w: number) => {
    if (time === undefined || time < viewStart.value || time > viewEnd.value) return
    const x = Math.round(xOf(time))
    g.fillStyle = color
    g.fillRect(x - w / 2, TRACK_TOP - 4, w, TRACK_HEIGHT + 8)
  }
  mark(hover.value, colors.value.hover, 1)
  mark(props.position, colors.value.playhead, 2)
}

let ro: ResizeObserver | undefined
onMounted(() => {
  const measure = () => {
    width.value = wrap.value?.clientWidth ?? 0
    draw()
  }
  if (typeof ResizeObserver === 'function' && wrap.value) {
    ro = new ResizeObserver(measure)
    ro.observe(wrap.value)
  }
  measure()
})
onBeforeUnmount(() => ro?.disconnect())
watch(
  () => [
    props.from,
    props.to,
    props.recordings,
    props.motion,
    props.position,
    hover.value,
    zoom.value,
    viewStart.value,
    colors.value,
  ],
  draw,
  { deep: true },
)

function xFromEvent(e: PointerEvent | WheelEvent): number {
  const rect = canvas.value!.getBoundingClientRect()
  return e.clientX - rect.left
}

// 指针：24 小时档拖动就是选时刻；放大后拖动超过 4 像素算平移，否则松开时跳转。两根手指捏合缩放
const pointers = new Map<number, number>()
let downX = 0
let downStart = 0
let panning = false
let pinchDist = 0

function onDown(e: PointerEvent) {
  canvas.value?.setPointerCapture?.(e.pointerId)
  pointers.set(e.pointerId, e.clientX)
  if (pointers.size === 2) {
    const [a, b] = [...pointers.values()]
    pinchDist = Math.abs(a! - b!)
    return
  }
  downX = xFromEvent(e)
  downStart = viewStart.value
  panning = false
  hover.value = timeAt(downX)
}
function onMove(e: PointerEvent) {
  if (pointers.has(e.pointerId)) pointers.set(e.pointerId, e.clientX)
  if (pointers.size === 2) {
    const [a, b] = [...pointers.values()]
    const d = Math.abs(a! - b!)
    const rect = canvas.value!.getBoundingClientRect()
    const mid = timeAt((a! + b!) / 2 - rect.left)
    if (pinchDist && d > pinchDist * 1.6) {
      setZoom(zoom.value + 1, mid)
      pinchDist = d
    } else if (pinchDist && d < pinchDist / 1.6) {
      setZoom(zoom.value - 1, mid)
      pinchDist = d
    }
    return
  }
  const x = xFromEvent(e)
  if (pointers.size === 1 && zoom.value > 0 && (panning || Math.abs(x - downX) > 4)) {
    panning = true
    hover.value = undefined
    viewStart.value = clampStart(downStart - ((x - downX) / width.value) * span.value)
    return
  }
  // 鼠标悬停显示时刻；触摸只在按下时显示
  if (e.pointerType === 'mouse' || pointers.size === 1) hover.value = timeAt(x)
}
function onUp(e: PointerEvent) {
  if (!pointers.has(e.pointerId)) return
  const wasPinch = pointers.size === 2
  pointers.delete(e.pointerId)
  if (wasPinch || pointers.size > 0) return
  const wasPan = panning
  panning = false
  if (e.pointerType !== 'mouse') hover.value = undefined
  if (!wasPan) emit('seek', timeAt(xFromEvent(e)))
}
function onCancel(e: PointerEvent) {
  pointers.delete(e.pointerId)
  panning = false
}
function onLeave(e: PointerEvent) {
  if (!pointers.size && e.pointerType === 'mouse') hover.value = undefined
}

// 滚轮：缩放（以鼠标位置为中心）；触控板的横向滚动：平移
let wheelAcc = 0
function onWheel(e: WheelEvent) {
  e.preventDefault()
  if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) {
    if (zoom.value > 0) viewStart.value = clampStart(viewStart.value + (e.deltaX / width.value) * span.value)
    return
  }
  wheelAcc += e.deltaY
  if (Math.abs(wheelAcc) < 60) return
  setZoom(zoom.value + (wheelAcc < 0 ? 1 : -1), timeAt(xFromEvent(e)))
  wheelAcc = 0
}

// 键盘：左右键前后 10 秒（Shift 1 分钟），+ - 缩放
function onKey(e: KeyboardEvent) {
  if (e.key === '+' || e.key === '=') setZoom(zoom.value + 1)
  else if (e.key === '-') setZoom(zoom.value - 1)
  else if (props.position === undefined) return
  else if (e.key === 'ArrowLeft')
    emit('seek', Math.max(props.from, props.position - (e.shiftKey ? 60_000 : 10_000)))
  else if (e.key === 'ArrowRight')
    emit('seek', Math.min(props.to, props.position + (e.shiftKey ? 60_000 : 10_000)))
  else return
  e.preventDefault()
}

const bubble = computed(() => {
  const time = hover.value ?? props.position
  if (time === undefined || time < viewStart.value || time > viewEnd.value || !width.value) return undefined
  const x = Math.min(width.value - 36, Math.max(36, xOf(time)))
  return { x, text: formatClock(time, props.timeZone), hover: hover.value !== undefined }
})
</script>

<template>
  <div class="timeline-wrap">
    <div
      ref="wrap"
      class="timeline"
      tabindex="0"
      data-test="timeline"
      :data-zoom="ZOOMS[zoom]!.key"
      :data-view-start="viewStart"
      @keydown="onKey"
    >
      <div v-if="bubble" class="bubble" :class="{ hover: bubble.hover }" :style="{ left: `${bubble.x}px` }">
        {{ bubble.text }}
      </div>
      <canvas
        ref="canvas"
        class="canvas"
        :class="{ zoomed: zoom > 0 }"
        @pointerdown="onDown"
        @pointermove="onMove"
        @pointerup="onUp"
        @pointercancel="onCancel"
        @pointerleave="onLeave"
        @wheel="onWheel"
      />
    </div>
    <div class="zoom" role="group" :aria-label="t('playback.zoom')">
      <button
        v-for="(z, i) in ZOOMS"
        :key="z.key"
        type="button"
        :class="{ active: zoom === i }"
        :data-test="`zoom-${z.key}`"
        @click="setZoom(i)"
      >
        {{ t(`playback.zooms.${z.key}`) }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.timeline-wrap {
  position: relative;
}
.zoom {
  display: flex;
  justify-content: flex-end;
  gap: 2px;
  margin-top: 4px;
}
.zoom button {
  padding: 1px 8px;
  font-size: 12px;
  color: var(--ee-muted);
  background: transparent;
  border: 1px solid var(--ee-line);
  border-radius: 4px;
  cursor: pointer;
}
.zoom button.active {
  color: var(--ee-primary-text);
  background: var(--ee-surface);
  border-color: var(--ee-line-strong);
}
.timeline {
  position: relative;
  outline: none;
  touch-action: none;
  user-select: none;
}
.canvas {
  display: block;
  width: 100%;
  cursor: pointer;
}
.canvas.zoomed {
  cursor: grab;
}
.bubble {
  position: absolute;
  top: 0;
  transform: translateX(-50%);
  padding: 1px 6px;
  font: 12px var(--ee-mono);
  color: var(--ee-surface);
  background: var(--ee-text);
  border-radius: 4px;
  pointer-events: none;
}
.bubble.hover {
  background: var(--ee-muted);
}
</style>
