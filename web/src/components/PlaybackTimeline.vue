<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { formatClock } from '@/utils/tz'

// 24 小时时间轴（docs/05 §2.4，M1-W3）：canvas 绘制，点击或拖动到某一时刻开始播放，触摸也可以用。
// 三档缩放、移动片段跳转在 M2-W3 加入。
export interface Range {
  start: number
  end: number
}

const props = defineProps<{
  /** 这一天的开始和结束（毫秒，家庭时区的 0 点到次日 0 点） */
  from: number
  to: number
  recordings: Range[]
  motion: Range[]
  /** 当前播放时刻 */
  position?: number
  timeZone: string
}>()
const emit = defineEmits<{ seek: [number] }>()

const COLORS = {
  track: '#1b2029',
  recording: '#3b5bab',
  motion: '#e6a23c',
  tick: '#3a4150',
  label: '#7d8596',
  playhead: '#ffffff',
}
const TRACK_TOP = 28
const TRACK_HEIGHT = 32

const wrap = ref<HTMLElement>()
const canvas = ref<HTMLCanvasElement>()
const width = ref(0)
const hover = ref<number>()
const dragging = ref(false)

const span = computed(() => props.to - props.from)
const xOf = (t: number) => ((t - props.from) / span.value) * width.value
const timeAt = (x: number) => props.from + Math.min(1, Math.max(0, x / width.value)) * span.value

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

  g.fillStyle = COLORS.track
  g.fillRect(0, TRACK_TOP, width.value, TRACK_HEIGHT)
  const bar = (r: Range, color: string) => {
    const x0 = Math.max(0, xOf(r.start))
    const x1 = Math.min(width.value, xOf(r.end))
    if (x1 <= x0) return
    g.fillStyle = color
    // 很短的录像也至少画 2 像素，否则看不见
    g.fillRect(x0, TRACK_TOP, Math.max(2, x1 - x0), TRACK_HEIGHT)
  }
  for (const r of props.recordings) bar(r, COLORS.recording)
  for (const r of props.motion) bar(r, COLORS.motion)

  // 刻度：每小时一条短线，宽度够时每 2 小时（窄屏每 6 小时）一个标签
  const hours = Math.round(span.value / 3600_000)
  const labelEvery = width.value / hours >= 40 ? 2 : 6
  g.font = '11px ui-monospace, Menlo, Consolas, monospace'
  g.textBaseline = 'top'
  for (let i = 0; i <= hours; i++) {
    const t = props.from + i * 3600_000
    const x = Math.round(xOf(t)) + 0.5
    g.strokeStyle = COLORS.tick
    g.beginPath()
    g.moveTo(x, TRACK_TOP + TRACK_HEIGHT)
    g.lineTo(x, TRACK_TOP + TRACK_HEIGHT + 5)
    g.stroke()
    if (i % labelEvery === 0) {
      const label = i === hours ? '24:00' : formatClock(t, props.timeZone).slice(0, 5)
      g.fillStyle = COLORS.label
      g.textAlign = i === 0 ? 'left' : i === hours ? 'right' : 'center'
      g.fillText(label, x, TRACK_TOP + TRACK_HEIGHT + 8)
    }
  }

  const mark = (t: number | undefined, color: string, w: number) => {
    if (t === undefined || t < props.from || t > props.to) return
    const x = Math.round(xOf(t))
    g.fillStyle = color
    g.fillRect(x - w / 2, TRACK_TOP - 4, w, TRACK_HEIGHT + 8)
  }
  mark(hover.value, 'rgb(255 255 255 / 45%)', 1)
  mark(props.position, COLORS.playhead, 2)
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
watch(() => [props.from, props.to, props.recordings, props.motion, props.position, hover.value], draw, {
  deep: true,
})

function xFromEvent(e: PointerEvent): number {
  const rect = canvas.value!.getBoundingClientRect()
  return e.clientX - rect.left
}

function onDown(e: PointerEvent) {
  dragging.value = true
  canvas.value?.setPointerCapture?.(e.pointerId)
  hover.value = timeAt(xFromEvent(e))
}
function onMove(e: PointerEvent) {
  // 鼠标悬停显示时刻；触摸只在拖动时显示
  if (e.pointerType === 'mouse' || dragging.value) hover.value = timeAt(xFromEvent(e))
}
function onUp(e: PointerEvent) {
  if (!dragging.value) return
  dragging.value = false
  const t = timeAt(xFromEvent(e))
  if (e.pointerType !== 'mouse') hover.value = undefined
  emit('seek', t)
}
function onLeave(e: PointerEvent) {
  if (!dragging.value && e.pointerType === 'mouse') hover.value = undefined
}

// 键盘：左右键前后 10 秒（Shift 1 分钟）
function onKey(e: KeyboardEvent) {
  if (props.position === undefined) return
  const step = e.shiftKey ? 60_000 : 10_000
  if (e.key === 'ArrowLeft') emit('seek', Math.max(props.from, props.position - step))
  else if (e.key === 'ArrowRight') emit('seek', Math.min(props.to, props.position + step))
  else return
  e.preventDefault()
}

const bubble = computed(() => {
  const t = hover.value ?? props.position
  if (t === undefined || t < props.from || t > props.to || !width.value) return undefined
  const x = Math.min(width.value - 36, Math.max(36, xOf(t)))
  return { x, text: formatClock(t, props.timeZone), hover: hover.value !== undefined }
})
</script>

<template>
  <div ref="wrap" class="timeline" tabindex="0" data-test="timeline" @keydown="onKey">
    <div v-if="bubble" class="bubble" :class="{ hover: bubble.hover }" :style="{ left: `${bubble.x}px` }">
      {{ bubble.text }}
    </div>
    <canvas
      ref="canvas"
      class="canvas"
      @pointerdown="onDown"
      @pointermove="onMove"
      @pointerup="onUp"
      @pointercancel="dragging = false"
      @pointerleave="onLeave"
    />
  </div>
</template>

<style scoped>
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
.bubble {
  position: absolute;
  top: 0;
  transform: translateX(-50%);
  padding: 1px 6px;
  font:
    12px ui-monospace,
    Menlo,
    Consolas,
    monospace;
  color: #0d0f13;
  background: #fff;
  border-radius: 4px;
  pointer-events: none;
}
.bubble.hover {
  background: #c9d6f2;
}
</style>
