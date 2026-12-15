<script setup lang="ts">
import { NButton, NCheckbox, NEmpty, NModal, NSpin, useDialog, useMessage } from 'naive-ui'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import type { Range } from '@/components/PlaybackTimeline.vue'
import { formatBytes } from '@/utils/format'
import { dayOf, formatClock, formatDayShort } from '@/utils/tz'

type Status = components['schemas']['RecordingFile']['status']
interface RecordingFile {
  id: number
  start: number
  end: number
  sizeBytes: number
  status: Status
}

// 删除录像（docs/05 §2.4，docs/03 §6.5）：列出这一天的录像文件（约 15 分钟一段），勾选后整段删除。
// 正在写入的那一段不能选；正在播放的那一段默认勾上。按住 Shift 点击可以连选。
const props = defineProps<{
  show: boolean
  cameraId: number
  cameraName: string
  /** 这一天的范围（家庭时区） */
  from: number
  to: number
  timeZone: string
  position?: number
  motion: Range[]
}>()
const emit = defineEmits<{ 'update:show': [boolean]; deleted: [] }>()
const { t, te } = useI18n()
const message = useMessage()
const dialogs = useDialog()

const files = ref<RecordingFile[]>([])
const selected = ref(new Set<number>())
const loading = ref(false)
const loadError = ref('')
const busy = ref(false)
const error = ref('')

const day = computed(() => dayOf(props.from, props.timeZone))
const deletable = computed(() => files.value.filter((f) => f.status !== 'recording'))
const chosen = computed(() => files.value.filter((f) => selected.value.has(f.id)))
const allChecked = computed(
  () => deletable.value.length > 0 && chosen.value.length === deletable.value.length,
)
const someChecked = computed(() => chosen.value.length > 0 && !allChecked.value)
const bytes = (list: RecordingFile[]) => list.reduce((s, f) => s + f.sizeBytes, 0)

// 按住 Shift 点击时，把上一次点的那一行到这一行都设成同样的状态。
// 复选框的事件里没有键盘状态，在行上先（捕获阶段）记下来
let last: number | undefined
let shift = false

watch(
  () => props.show,
  async (open) => {
    if (!open) return
    files.value = []
    selected.value = new Set()
    last = undefined
    error.value = ''
    loadError.value = ''
    loading.value = true
    const id = props.cameraId
    try {
      const { data, error: e } = await api.GET('/cameras/{id}/recordings', {
        params: {
          path: { id },
          query: { from: new Date(props.from).toISOString(), to: new Date(props.to).toISOString() },
        },
      })
      if (e || !data) throw toApiError(e)
      files.value = data.map((f) => ({ ...f, start: Date.parse(f.start), end: Date.parse(f.end) }))
      const playing = files.value.find((f) => isPlaying(f) && f.status !== 'recording')
      if (playing) selected.value = new Set([playing.id])
    } catch (e) {
      loadError.value = errorMessage(toApiError(e), t, te)
    } finally {
      loading.value = false
    }
  },
  { immediate: true },
)

function isPlaying(f: RecordingFile) {
  const p = props.position
  return p !== undefined && p >= f.start && p <= f.end
}
const hasMotion = (f: RecordingFile) => props.motion.some((m) => m.start < f.end && m.end > f.start)

/** 时:分；不在这一天的带上日期，例如前一天晚上开始、跨过零点的录像 */
function at(ms: number) {
  if (ms === props.to) return '24:00'
  const hm = formatClock(ms, props.timeZone).slice(0, 5)
  const d = dayOf(ms, props.timeZone)
  return d === day.value ? hm : `${formatDayShort(d).split(' ')[0]} ${hm}`
}
const rangeText = (f: RecordingFile) =>
  `${at(f.start)} – ${f.status === 'recording' ? t('playback.delete.now') : at(f.end)}`

function onRowClick(e: MouseEvent) {
  shift = e.shiftKey
}
function toggle(i: number, on: boolean) {
  const next = new Set(selected.value)
  const lo = shift && last !== undefined ? Math.min(last, i) : i
  const hi = shift && last !== undefined ? Math.max(last, i) : i
  for (const f of files.value.slice(lo, hi + 1)) {
    if (f.status === 'recording') continue
    if (on) next.add(f.id)
    else next.delete(f.id)
  }
  selected.value = next
  last = i
}
function toggleAll(on: boolean) {
  selected.value = new Set(on ? deletable.value.map((f) => f.id) : [])
}

const span = computed(() => {
  const list = chosen.value
  if (!list.length) return undefined
  return { from: at(Math.min(...list.map((f) => f.start))), to: at(Math.max(...list.map((f) => f.end))) }
})
const summary = computed(() =>
  span.value
    ? t('playback.delete.summary', {
        n: chosen.value.length,
        size: formatBytes(bytes(chosen.value)),
        ...span.value,
      })
    : t('playback.delete.none'),
)

function confirm() {
  if (!span.value) return
  dialogs.warning({
    title: t('playback.delete.title'),
    content: t('playback.delete.confirm', {
      camera: props.cameraName,
      n: chosen.value.length,
      size: formatBytes(bytes(chosen.value)),
      ...span.value,
    }),
    positiveText: t('common.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => void remove(),
  })
}

async function remove() {
  busy.value = true
  error.value = ''
  try {
    const { data, error: e } = await api.POST('/cameras/{id}/recordings/delete', {
      params: { path: { id: props.cameraId } },
      body: { ids: chosen.value.map((f) => f.id) },
    })
    if (e || !data) throw toApiError(e)
    message.success(t('playback.delete.done', { n: data.files, size: formatBytes(data.bytes) }))
    if (data.skipped > 0) message.warning(t('playback.delete.skipped', { n: data.skipped }))
    emit('deleted')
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
    :title="t('playback.delete.title')"
    class="rec-delete-dialog"
    data-test="rec-delete-dialog"
    @update:show="emit('update:show', $event)"
  >
    <div class="sub">{{ cameraName }} · {{ formatDayShort(day) }}</div>
    <p class="help">{{ t('playback.delete.help') }}</p>

    <div v-if="loading" class="center"><NSpin size="small" /></div>
    <p v-else-if="loadError" class="error" data-test="rec-load-error">{{ loadError }}</p>
    <NEmpty v-else-if="!files.length" :description="t('playback.noRecordingDay')" class="center" />
    <template v-else>
      <div class="row all">
        <NCheckbox
          :checked="allChecked"
          :indeterminate="someChecked"
          :disabled="!deletable.length"
          data-test="rec-all"
          @update:checked="toggleAll"
        >
          <span class="label">
            <span class="time">{{ t('playback.delete.all') }}</span>
            <span v-if="deletable.length" class="size ee-tabular">{{ formatBytes(bytes(deletable)) }}</span>
          </span>
        </NCheckbox>
      </div>
      <div class="list">
        <div
          v-for="(f, i) in files"
          :key="f.id"
          class="row"
          :class="{ playing: isPlaying(f) }"
          :data-test="`rec-row-${f.id}`"
          @click.capture="onRowClick"
        >
          <NCheckbox
            :checked="selected.has(f.id)"
            :disabled="f.status === 'recording'"
            @update:checked="(on: boolean) => toggle(i, on)"
          >
            <span class="label">
              <span class="time ee-tabular">{{ rangeText(f) }}</span>
              <span class="size ee-tabular">{{
                f.status === 'recording' ? '' : formatBytes(f.sizeBytes)
              }}</span>
              <span class="tags">
                <span v-if="isPlaying(f)" class="ee-spill ok">{{ t('playback.delete.playing') }}</span>
                <span v-if="hasMotion(f)" class="ee-spill">{{ t('playback.delete.motion') }}</span>
                <span v-if="f.status === 'damaged'" class="ee-spill warn">{{
                  t('playback.delete.damaged')
                }}</span>
                <span v-if="f.status === 'recording'" class="ee-muted">{{
                  t('playback.delete.recording')
                }}</span>
              </span>
            </span>
          </NCheckbox>
        </div>
      </div>
    </template>

    <p v-if="error" class="error" data-test="rec-delete-error">{{ error }}</p>
    <template #footer>
      <div class="footer">
        <span class="summary ee-tabular" data-test="rec-summary">{{ summary }}</span>
        <NButton @click="emit('update:show', false)">{{ t('common.cancel') }}</NButton>
        <NButton
          type="error"
          :disabled="!chosen.length"
          :loading="busy"
          data-test="rec-delete"
          @click="confirm"
        >
          {{ t('common.delete') }}
        </NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.sub {
  font-size: 13px;
  font-weight: 600;
}
.help {
  margin: 4px 0 12px;
  color: var(--ee-muted);
  font-size: 12px;
  line-height: 1.65;
}
.center {
  display: grid;
  place-items: center;
  padding: 24px 0;
}
.list {
  max-height: min(50vh, 420px);
  overflow-y: auto;
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.row {
  padding: 8px 12px;
}
.list .row + .row {
  border-top: 1px solid var(--ee-line);
}
.row.all {
  padding: 4px 12px 8px;
}
.row.playing {
  background: var(--ee-surface-subtle);
}
.row :deep(.n-checkbox) {
  width: 100%;
  align-items: center;
}
.row :deep(.n-checkbox__label) {
  flex: 1;
  min-width: 0;
}
/* 窄屏上标记放不下时整体换到第二行 */
.label {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
}
.time {
  flex: none;
  min-width: 112px;
}
.size {
  flex: none;
  min-width: 64px;
  color: var(--ee-muted);
  font-size: 12px;
}
.tags {
  flex: 1 0 auto;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}
.error {
  margin-top: 12px;
  color: var(--ee-danger);
}
.footer {
  display: flex;
  align-items: center;
  gap: 8px;
}
.summary {
  flex: 1;
  min-width: 0;
  color: var(--ee-muted);
  font-size: 12px;
}
</style>

<style>
.rec-delete-dialog {
  width: min(560px, calc(100vw - 32px));
}
</style>
