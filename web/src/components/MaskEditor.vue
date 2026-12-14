<script setup lang="ts">
import { NAlert, NButton, NModal, NSpin, useMessage } from 'naive-ui'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { Camera } from '@/stores/cameras'
import { snapshotUrl } from '@/utils/snapshot'

type Point = { x: number; y: number }

// 屏蔽区域编辑器（docs/05 §2.5）：在最新截图上点击添加多边形的顶点，可以拖动顶点、删除多边形。
const props = defineProps<{ show: boolean; camera?: Camera }>()
const emit = defineEmits<{ 'update:show': [boolean]; saved: [Camera] }>()
const { t, te } = useI18n()
const message = useMessage()

const MAX_MASKS = 16
const ASPECT = 16 / 9
const MAX_POINTS = 32

const masks = ref<Point[][]>([])
const drawing = ref<Point[]>([])
const selected = ref(-1)
const imgLoaded = ref(false)
const imgFailed = ref(false)
const busy = ref(false)
const error = ref('')
const stamp = ref(0)
const svg = ref<SVGSVGElement>()

watch(
  () => props.show,
  (open) => {
    if (!open) return
    masks.value = (props.camera?.motionMasks ?? []).map((m) => m.map((p) => ({ ...p })))
    drawing.value = []
    selected.value = -1
    error.value = ''
    imgLoaded.value = false
    imgFailed.value = false
    stamp.value = Date.now()
  },
)
const src = computed(() => (props.camera ? snapshotUrl(props.camera.id, stamp.value) + '&fresh=true' : ''))

function toPoint(e: PointerEvent | MouseEvent): Point {
  const r = svg.value!.getBoundingClientRect()
  const clamp = (v: number) => Math.min(1, Math.max(0, Math.round(v * 1000) / 1000))
  return { x: clamp((e.clientX - r.left) / r.width), y: clamp((e.clientY - r.top) / r.height) }
}

let dragging: { mask: number; point: number } | null = null
let moved = false
function startDrag(e: PointerEvent, mask: number, point: number) {
  e.stopPropagation()
  if (mask < 0) {
    if (point === 0 && drawing.value.length >= 3) finish()
    return
  }
  dragging = { mask, point }
  moved = false
  selected.value = mask
  ;(e.target as Element).setPointerCapture(e.pointerId)
}
function onMove(e: PointerEvent) {
  if (!dragging) return
  moved = true
  const m = masks.value[dragging.mask]
  if (m) m[dragging.point] = toPoint(e)
}
function endDrag() {
  dragging = null
}

function onClick(e: MouseEvent) {
  if (moved) {
    moved = false
    return
  }
  if (drawing.value.length >= MAX_POINTS) return
  if (!drawing.value.length && masks.value.length >= MAX_MASKS) {
    error.value = t('masks.tooMany', { n: MAX_MASKS })
    return
  }
  selected.value = -1
  drawing.value.push(toPoint(e))
}

function finish() {
  if (drawing.value.length >= 3) {
    masks.value.push(drawing.value)
    selected.value = masks.value.length - 1
  }
  drawing.value = []
}
function undo() {
  if (drawing.value.length) drawing.value.pop()
}
function removeSelected() {
  if (selected.value < 0) return
  masks.value.splice(selected.value, 1)
  selected.value = -1
}
function clearAll() {
  masks.value = []
  drawing.value = []
  selected.value = -1
}
function addTimestamp() {
  masks.value.push([
    { x: 0, y: 0 },
    { x: 0.4, y: 0 },
    { x: 0.4, y: 0.09 },
    { x: 0, y: 0.09 },
  ])
  selected.value = masks.value.length - 1
}

const pts = (m: Point[]) => m.map((p) => `${p.x * 1000},${p.y * 1000}`).join(' ')

async function save() {
  if (!props.camera) return
  if (drawing.value.length >= 3) finish()
  busy.value = true
  error.value = ''
  try {
    const { data, error: e } = await api.PUT('/cameras/{id}/motion-masks', {
      params: { path: { id: props.camera.id } },
      body: { masks: masks.value },
    })
    if (e || !data) throw toApiError(e)
    message.success(t('common.saved'))
    emit('saved', data)
    emit('update:show', false)
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <NModal
    :show="show"
    preset="card"
    :title="t('masks.title', { name: camera?.name ?? '' })"
    class="mask-dialog"
    :mask-closable="false"
    data-test="mask-dialog"
    @update:show="emit('update:show', $event)"
  >
    <p class="help">{{ t('masks.help') }}</p>
    <div class="canvas">
      <img :src="src" alt="" draggable="false" @load="imgLoaded = true" @error="imgFailed = true" />
      <div v-if="!imgLoaded && !imgFailed" class="overlay"><NSpin size="small" /></div>
      <div v-else-if="imgFailed" class="overlay">{{ t('masks.noSnapshot') }}</div>
      <svg
        ref="svg"
        viewBox="0 0 1000 1000"
        preserveAspectRatio="none"
        data-test="mask-canvas"
        @click="onClick"
        @pointermove="onMove"
        @pointerup="endDrag"
      >
        <polygon
          v-for="(m, i) in masks"
          :key="i"
          :points="pts(m)"
          class="mask"
          :class="{ selected: i === selected }"
          :data-test="`mask-${i}`"
          @click.stop="selected = i"
        />
        <polyline v-if="drawing.length" :points="pts(drawing)" class="drawing" />
        <template v-for="(m, i) in masks" :key="'v' + i">
          <ellipse
            v-for="(p, j) in m"
            :key="j"
            :cx="p.x * 1000"
            :cy="p.y * 1000"
            rx="9"
            :ry="9 * ASPECT"
            class="vertex"
            :class="{ selected: i === selected }"
            @pointerdown="startDrag($event, i, j)"
            @click.stop
          />
        </template>
        <ellipse
          v-for="(p, j) in drawing"
          :key="'d' + j"
          :cx="p.x * 1000"
          :cy="p.y * 1000"
          :rx="j === 0 ? 13 : 9"
          :ry="(j === 0 ? 13 : 9) * ASPECT"
          class="vertex drawing-vertex"
          @pointerdown="startDrag($event, -1, j)"
          @click.stop
        />
      </svg>
    </div>
    <div class="tools">
      <NButton size="small" :disabled="drawing.length < 3" data-test="mask-finish" @click="finish">{{
        t('masks.finish')
      }}</NButton>
      <NButton size="small" :disabled="!drawing.length" @click="undo">{{ t('masks.undo') }}</NButton>
      <NButton size="small" :disabled="selected < 0" data-test="mask-delete" @click="removeSelected">{{
        t('masks.delete')
      }}</NButton>
      <NButton size="small" data-test="mask-timestamp" @click="addTimestamp">{{
        t('masks.timestamp')
      }}</NButton>
      <NButton size="small" :disabled="!masks.length && !drawing.length" @click="clearAll">{{
        t('masks.clear')
      }}</NButton>
      <span class="count ee-tabular">{{ t('masks.count', { n: masks.length }) }}</span>
    </div>
    <NAlert v-if="error" type="error" :show-icon="false" class="error" data-test="mask-error">{{
      error
    }}</NAlert>
    <template #footer>
      <div class="footer">
        <NButton @click="emit('update:show', false)">{{ t('common.cancel') }}</NButton>
        <NButton type="primary" :loading="busy" data-test="mask-save" @click="save">{{
          t('common.save')
        }}</NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.help {
  margin: 0 0 12px;
  padding: 10px 12px;
  color: var(--ee-muted);
  font-size: 13px;
  line-height: 1.6;
  background: var(--ee-field);
  border-radius: var(--ee-r-md);
}
.canvas {
  position: relative;
  aspect-ratio: 16 / 9;
  background: var(--ee-stage);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
  overflow: hidden;
  user-select: none;
}
.canvas img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: fill;
}
.overlay {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--ee-player-muted);
  font-size: 13px;
}
svg {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  cursor: crosshair;
  touch-action: none;
}
.mask {
  fill: rgb(239 68 68 / 35%);
  stroke: var(--ee-st-recording);
  stroke-width: 3;
  vector-effect: non-scaling-stroke;
  cursor: pointer;
}
.mask.selected {
  fill: rgb(239 68 68 / 50%);
  stroke: #fff;
}
.drawing {
  fill: none;
  stroke: var(--ee-st-waiting);
  stroke-width: 2;
  stroke-dasharray: 6 4;
  vector-effect: non-scaling-stroke;
}
.vertex {
  fill: #fff;
  stroke: var(--ee-st-recording);
  stroke-width: 2;
  vector-effect: non-scaling-stroke;
  cursor: move;
}
.vertex:not(.selected) {
  opacity: 0.7;
}
.drawing-vertex {
  stroke: var(--ee-st-waiting);
  cursor: pointer;
}
.tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
  padding: 10px 12px;
  background: var(--ee-surface-subtle);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.count {
  margin-left: auto;
  padding: 2px 9px;
  font-size: 12px;
  font-weight: 500;
  color: var(--ee-muted);
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-pill);
}
.error {
  margin-top: 12px;
}
.footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>

<style>
.mask-dialog {
  width: min(880px, calc(100vw - 32px));
}
</style>
