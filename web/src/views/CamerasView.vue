<script setup lang="ts">
import {
  NAlert,
  NButton,
  NCheckbox,
  NDropdown,
  NEmpty,
  NSpin,
  NSwitch,
  useDialog,
  useMessage,
} from 'naive-ui'
import { computed, h, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import CameraDialog from '@/components/CameraDialog.vue'
import ManageShell from '@/components/ManageShell.vue'
import MaskEditor from '@/components/MaskEditor.vue'
import RoomsDialog from '@/components/RoomsDialog.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import RoundIconButton from '@/components/ui/RoundIconButton.vue'
import { useCamerasStore, type Camera } from '@/stores/cameras'
import { cameraState } from '@/utils/camera'
import { formatBytes } from '@/utils/format'
import { snapshotUrl } from '@/utils/snapshot'

type SystemStatus = components['schemas']['SystemStatus']

// 管理 · 摄像头（重构布局）：
// 位于 ManageShell 右侧工作台，顶部 3 项状态概览 KPI，下方焕新卡片列表支持拖拽排序、直切录像/侦测与屏蔽区域管理。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const message = useMessage()
const dialogs = useDialog()
const cams = useCamerasStore()

const loading = ref(!cams.loaded)
const loadError = ref('')
const dialog = ref(false)
const editing = ref<Camera>()
const maskCamera = ref<Camera>()
const maskDialog = ref(false)
const roomsDialog = ref(false)
const busyId = ref<number>()
const status = ref<SystemStatus>()

async function load() {
  loadError.value = ''
  try {
    await cams.load()
  } catch (e) {
    loadError.value = errorMessage(toApiError(e), t, te)
  } finally {
    loading.value = false
  }
}

async function loadStatus() {
  const { data } = await api.GET('/system/status')
  status.value = data
}

onMounted(() => {
  void load()
  void loadStatus().catch(() => undefined)
})

watch(
  () => route.query.add,
  (v) => {
    if (v === '1') {
      editing.value = undefined
      dialog.value = true
    }
  },
  { immediate: true },
)
watch(dialog, (open) => {
  if (!open && route.query.add) {
    const q = { ...route.query }
    delete q.add
    void router.replace({ query: q })
  }
})

function openAdd() {
  editing.value = undefined
  dialog.value = true
}

function openEdit(c: Camera) {
  editing.value = c
  dialog.value = true
}

function openMasks(c: Camera) {
  maskCamera.value = c
  maskDialog.value = true
}

async function onSaved(c: Camera, created: boolean) {
  await load()
  if (created) {
    message.success(t('cameras.added'))
    await router.push({ name: 'live', query: { camera: String(c.id) } })
  } else {
    message.success(t('common.saved'))
  }
}

async function patch(c: Camera, body: components['schemas']['CameraInput']) {
  busyId.value = c.id
  try {
    const { error } = await api.PATCH('/cameras/{id}', { params: { path: { id: c.id } }, body })
    if (error) throw toApiError(error)
    await load()
  } catch (e) {
    message.error(errorMessage(toApiError(e), t, te))
  } finally {
    busyId.value = undefined
  }
}

async function remove(c: Camera, withRecordings: boolean) {
  const { error, response } = await api.DELETE('/cameras/{id}', {
    params: { path: { id: c.id }, query: withRecordings ? { deleteRecordings: true } : undefined },
  })
  if (error || !response.ok) {
    message.error(errorMessage(toApiError(error), t, te))
    return
  }
  message.success(t('cameras.deleted'))
  await load()
  void loadStatus().catch(() => undefined)
}

const usedBytes = (c: Camera) => status.value?.cameras.find((s) => s.id === c.id)?.recordingsBytes

// 删除摄像头时可以选择同时删除它的录像（docs/03 §6.5）；默认保留，按原来的保留天数清理
function confirmRemove(c: Camera) {
  const withRecordings = ref(false)
  const bytes = usedBytes(c)
  dialogs.warning({
    title: t('cameras.deleteTitle'),
    content: () =>
      // 对话框挂在页面之外，样式写在行内
      h('div', [
        h('p', { style: 'margin: 0 0 10px' }, t('cameras.deleteConfirm', { name: c.name })),
        h(
          NCheckbox,
          {
            checked: withRecordings.value,
            'onUpdate:checked': (v: boolean) => (withRecordings.value = v),
            'data-test': 'delete-recordings',
          },
          () =>
            bytes
              ? t('cameras.deleteWithRecordingsSize', { size: formatBytes(bytes) })
              : t('cameras.deleteWithRecordings'),
        ),
        h(
          'p',
          { style: 'margin: 8px 0 0; font-size: 12px; line-height: 1.6; color: var(--ee-muted)' },
          withRecordings.value ? t('cameras.deleteRecordingsHint') : t('cameras.deleteKeepHint'),
        ),
      ]),
    positiveText: t('common.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => remove(c, withRecordings.value),
  })
}

// 清空一台摄像头的录像。正在写入的那一段录完后才能删
async function clearRecordings(c: Camera) {
  const { data, error } = await api.POST('/recordings/clear', { body: { cameraIds: [c.id] } })
  if (error || !data) {
    message.error(errorMessage(toApiError(error), t, te))
    return
  }
  message.success(t('cameras.cleared', { n: data.files, size: formatBytes(data.bytes) }))
  if (data.skipped > 0) message.info(t('cameras.clearSkipped'))
  void loadStatus().catch(() => undefined)
}

function confirmClear(c: Camera) {
  const bytes = usedBytes(c)
  dialogs.warning({
    title: t('cameras.clearTitle'),
    content: bytes
      ? t('cameras.clearConfirmSize', { name: c.name, size: formatBytes(bytes) })
      : t('cameras.clearConfirm', { name: c.name }),
    positiveText: t('cameras.clear'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => clearRecordings(c),
  })
}

async function saveOrder(ids: number[]) {
  const { error, response } = await api.PUT('/cameras/order', { body: { ids } })
  if (error || !response.ok) {
    message.error(errorMessage(toApiError(error), t, te))
    return
  }
  await load()
}

function move(from: number, to: number) {
  const ids = cams.cameras.map((c) => c.id)
  if (to < 0 || to >= ids.length || from === to) return
  const [id] = ids.splice(from, 1)
  ids.splice(to, 0, id!)
  void saveOrder(ids)
}

// 拖动排序：按住左侧手柄拖动整行，放下时保存顺序
const armed = ref<number>()
const dragFrom = ref<number>()
const dragOver = ref<number>()
function onDragStart(i: number, e: DragEvent) {
  dragFrom.value = i
  e.dataTransfer?.setData('text/plain', String(cams.cameras[i]?.id ?? ''))
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
}
function onDragOver(i: number, e: DragEvent) {
  if (dragFrom.value === undefined) return
  e.preventDefault()
  dragOver.value = i
}
function onDrop(i: number) {
  const from = dragFrom.value
  onDragEnd()
  if (from !== undefined) move(from, i)
}
function onDragEnd() {
  armed.value = dragFrom.value = dragOver.value = undefined
}
const dropClass = (i: number) => {
  const from = dragFrom.value
  if (from === undefined || dragOver.value !== i || from === i) return undefined
  return from > i ? 'drop-before' : 'drop-after'
}

const moreOptions = (c: Camera, i: number) => [
  { key: 'up', label: t('common.moveUp'), disabled: i === 0 },
  { key: 'down', label: t('common.moveDown'), disabled: i === cams.cameras.length - 1 },
  { key: 'enabled', label: c.enabled ? t('cameras.disable') : t('cameras.enable') },
  { type: 'divider', key: 'd1' },
  { key: 'clear', label: t('cameras.clear'), props: { style: 'color: var(--ee-danger)' } },
  { key: 'delete', label: t('common.delete'), props: { style: 'color: var(--ee-danger)' } },
]
function onMore(c: Camera, i: number, key: string) {
  if (key === 'up') move(i, i - 1)
  else if (key === 'down') move(i, i + 1)
  else if (key === 'enabled') void patch(c, { enabled: !c.enabled })
  else if (key === 'clear') confirmClear(c)
  else if (key === 'delete') confirmRemove(c)
}

function stateOf(c: Camera): { text: string; kind: string; tone?: string } {
  const s = cameraState(c)
  if (s.kind === 'online' && c.recordEnabled)
    return { text: t('camera.recordingPaused'), kind: s.kind, tone: 'warn' }
  return { text: t(s.key), kind: s.kind, tone: s.kind === 'recording' ? 'ok' : undefined }
}

function streamText(c: Camera): string {
  const v = c.streamInfo.main?.video
  if (!v) return t('cameras.noProbe')
  return `${v.codec === 'H264' ? 'H.264' : 'H.265'} · ${v.width}×${v.height}`
}

function usedText(c: Camera): string {
  const bytes = status.value?.cameras.find((s) => s.id === c.id)?.recordingsBytes
  const days = t('cameras.retention', { days: c.retentionDays })
  return bytes === undefined ? days : `${days} · ${formatBytes(bytes)}`
}

const inactiveCount = computed(() => Math.max(0, cams.cameras.length - cams.onlineCount))
const editBitrate = computed(() => {
  const id = editing.value?.id
  return (
    status.value?.cameras.find((c) => c.id === id)?.averageBitrateKbps ?? editing.value?.status?.bitrateKbps
  )
})
</script>

<template>
  <ManageShell :title="t('cameras.title')" :subtitle="t('manage.camerasSummary')">
    <template #actions>
      <NButton data-test="manage-rooms" @click="roomsDialog = true">
        <template #icon><AppIcon name="meeting_room" :size="18" /></template>
        {{ t('cameras.rooms') }}
      </NButton>
      <NButton type="primary" data-test="add-camera" @click="openAdd">
        <template #icon><AppIcon name="add" :size="18" /></template>
        {{ t('cameras.add') }}
      </NButton>
    </template>

    <div v-if="loading" class="center"><NSpin /></div>
    <NAlert v-else-if="loadError" type="error" data-test="load-error">
      {{ loadError }}
      <NButton text type="primary" @click="load">{{ t('common.retry') }}</NButton>
    </NAlert>
    <NEmpty v-else-if="cams.cameras.length === 0" :description="t('cameras.empty')" class="center" />
    <template v-else>
      <!-- 顶部 3 栏状态摘要 KPI -->
      <div class="kpi-strip">
        <div class="ee-card kpi">
          <span class="kpi-label">{{ t('manage.statTotal') }}</span>
          <strong class="kpi-val ee-tabular">{{ cams.cameras.length }}</strong>
        </div>
        <div class="ee-card kpi">
          <span class="kpi-label"><span class="ee-dot online" />{{ t('manage.statOnline') }}</span>
          <strong class="kpi-val ok ee-tabular">{{ cams.onlineCount }}</strong>
        </div>
        <div class="ee-card kpi">
          <span class="kpi-label"><span class="ee-dot" />{{ t('manage.statInactive') }}</span>
          <strong class="kpi-val ee-tabular">{{ inactiveCount }}</strong>
        </div>
      </div>

      <div class="ee-card table">
        <div class="tr th">
          <span />
          <span>{{ t('cameras.columns.name') }}</span>
          <span>{{ t('cameras.columns.room') }}</span>
          <span>{{ t('cameras.columns.status') }}</span>
          <span>{{ t('cameras.columns.record') }}</span>
          <span>{{ t('cameras.columns.motion') }}</span>
          <span />
        </div>
        <div
          v-for="(c, i) in cams.cameras"
          :key="c.id"
          class="tr"
          :class="[{ disabled: !c.enabled, dragging: dragFrom === i }, dropClass(i)]"
          :draggable="armed === i"
          :data-test="`row-${c.id}`"
          @dragstart="onDragStart(i, $event)"
          @dragover="onDragOver(i, $event)"
          @drop.prevent="onDrop(i)"
          @dragend="onDragEnd"
        >
          <span
            class="handle"
            :title="t('cameras.dragHint')"
            @pointerdown="armed = i"
            @pointerup="armed = dragFrom === undefined ? undefined : armed"
          >
            <AppIcon name="drag_indicator" :size="18" />
          </span>
          <span class="cam">
            <span class="thumb">
              <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
              <AppIcon v-else name="videocam_off" :size="18" />
            </span>
            <span class="cam-text">
              <span class="name">{{ c.name }}</span>
              <span class="ee-muted stream ee-mono">{{ streamText(c) }}</span>
            </span>
          </span>
          <span>
            <span class="room-chip" :class="{ empty: !cams.roomName(c.roomId) }">
              {{ cams.roomName(c.roomId) ?? t('live.noRoom') }}
            </span>
          </span>
          <span>
            <span class="ee-spill" :class="stateOf(c).tone">
              <span class="ee-dot" :class="stateOf(c).kind" />{{ stateOf(c).text }}
            </span>
          </span>
          <span class="record">
            <NSwitch
              :value="c.recordEnabled"
              :loading="busyId === c.id"
              :data-test="`record-${c.id}`"
              @update:value="(v: boolean) => patch(c, { recordEnabled: v })"
            />
            <span class="ee-muted ee-tabular">{{ usedText(c) }}</span>
          </span>
          <span>
            <NSwitch
              :value="c.motionEnabled"
              :loading="busyId === c.id"
              :data-test="`motion-${c.id}`"
              @update:value="(v: boolean) => patch(c, { motionEnabled: v })"
            />
          </span>
          <span class="ops">
            <RoundIconButton
              icon="edit"
              :label="t('common.edit')"
              variant="plain"
              :size="34"
              :icon-size="17"
              :data-test="`edit-${c.id}`"
              @click="openEdit(c)"
            />
            <span class="mask-btn">
              <RoundIconButton
                icon="highlight_alt"
                :label="t('masks.button')"
                variant="plain"
                :size="34"
                :icon-size="17"
                :data-test="`masks-${c.id}`"
                @click="openMasks(c)"
              />
              <i v-if="c.motionMasks.length" class="count">{{ c.motionMasks.length }}</i>
            </span>
            <NDropdown
              trigger="click"
              placement="bottom-end"
              :options="moreOptions(c, i)"
              @select="(key: string) => onMore(c, i, key)"
            >
              <RoundIconButton
                icon="more_horiz"
                :label="t('common.more')"
                variant="plain"
                :size="34"
                :icon-size="17"
                :data-test="`more-${c.id}`"
              />
            </NDropdown>
          </span>
        </div>
      </div>
      <p class="ee-muted note">{{ t('cameras.orderHint') }}</p>
    </template>

    <CameraDialog
      v-model:show="dialog"
      :camera="editing"
      :rooms="cams.rooms"
      :free-bytes="status?.storage?.freeBytes"
      :bitrate-kbps="editBitrate"
      @saved="onSaved"
    />
    <RoomsDialog v-model:show="roomsDialog" :rooms="cams.rooms" @changed="load" />
    <MaskEditor v-model:show="maskDialog" :camera="maskCamera" @saved="load" />
  </ManageShell>
</template>

<style scoped>
.center {
  min-height: 36vh;
  display: grid;
  place-items: center;
}
.kpi-strip {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--ee-s3);
}
.kpi {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 14px 18px;
}
.kpi-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--ee-muted);
}
.kpi-val {
  font-size: 24px;
  line-height: 28px;
  font-weight: 700;
}
.kpi-val.ok {
  color: var(--ee-success);
}
.table {
  overflow-x: auto;
}
.tr {
  display: grid;
  grid-template-columns: 20px minmax(230px, 1.5fr) 100px 116px minmax(190px, 1fr) 82px 124px;
  align-items: center;
  gap: 14px;
  min-width: 920px;
  min-height: 70px;
  padding: 10px 16px;
  border-top: 1px solid var(--ee-line);
  transition: background-color 0.12s ease;
}
.tr:not(.th):hover {
  background: var(--ee-surface-subtle);
}
.tr.th {
  min-height: 40px;
  border-top: 0;
  font-size: var(--ee-fs-caption);
  font-weight: 600;
  color: var(--ee-muted);
  background: var(--ee-surface-subtle);
}
.tr.dragging {
  opacity: 0.4;
}
.tr.drop-before {
  box-shadow: inset 0 2px 0 var(--ee-primary);
}
.tr.drop-after {
  box-shadow: inset 0 -2px 0 var(--ee-primary);
}
.handle {
  display: grid;
  place-items: center;
  color: var(--ee-muted);
  cursor: grab;
  touch-action: none;
}
.cam {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.thumb {
  flex: none;
  display: grid;
  place-items: center;
  width: 88px;
  aspect-ratio: 16 / 9;
  color: var(--ee-player-muted);
  background: var(--ee-stage);
  border-radius: var(--ee-r-sm);
  overflow: hidden;
}
.thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.cam-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.name {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.stream {
  font-size: 11px;
  line-height: 16px;
}
.room-chip {
  display: inline-flex;
  align-items: center;
  padding: 3px 9px;
  font-size: 12px;
  font-weight: 500;
  background: var(--ee-field);
  border-radius: var(--ee-r-sm);
}
.room-chip.empty {
  color: var(--ee-muted);
  font-weight: 400;
}
.tr.disabled .cam {
  opacity: 0.52;
}
.record {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: var(--ee-fs-caption);
}
.ops {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
}
.mask-btn {
  position: relative;
  display: inline-flex;
}
.count {
  position: absolute;
  top: -4px;
  right: -4px;
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  font-size: 10px;
  font-style: normal;
  line-height: 16px;
  font-weight: 600;
  text-align: center;
  color: var(--ee-on-primary);
  background: var(--ee-primary);
  border-radius: 8px;
  pointer-events: none;
}
.note {
  margin: 0;
  font-size: var(--ee-fs-caption);
}
@media (max-width: 599px) {
  .kpi-strip {
    grid-template-columns: 1fr;
  }
}
</style>
