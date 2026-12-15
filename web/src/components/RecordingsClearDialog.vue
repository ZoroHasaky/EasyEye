<script setup lang="ts">
import { NButton, NCheckbox, NModal, useDialog, useMessage } from 'naive-ui'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import { formatBytes, formatDateTime } from '@/utils/format'

type CameraSystemStatus = components['schemas']['CameraSystemStatus']

// 系统页“删除录像”（docs/05 §2.5，docs/03 §6.5）：按摄像头删除全部录像，包括已删除的摄像头留下的；全选即删除所有录像。
// 正在写入的那一段不删，录完后可以再删。
const props = defineProps<{
  show: boolean
  cameras: CameraSystemStatus[]
  /** 已删除的摄像头留下的录像占用的空间 */
  deletedBytes: number
  timeZone?: string
}>()
const emit = defineEmits<{ 'update:show': [boolean]; cleared: [] }>()
const { t, te } = useI18n()
const message = useMessage()
const dialogs = useDialog()

const DELETED = 0 // “已删除的摄像头”一行的键，摄像头 ID 从 1 开始
const selected = ref(new Set<number>())
const busy = ref(false)
const error = ref('')

const rows = computed(() => {
  const list = props.cameras.map((c) => ({
    key: c.id,
    name: c.name,
    bytes: c.recordingsBytes ?? 0,
    oldest: c.oldestRecording,
  }))
  if (props.deletedBytes > 0) {
    list.push({
      key: DELETED,
      name: t('system.clear.deletedCameras'),
      bytes: props.deletedBytes,
      oldest: undefined,
    })
  }
  return list
})
const available = computed(() => rows.value.filter((r) => r.bytes > 0))
const chosen = computed(() => available.value.filter((r) => selected.value.has(r.key)))
const allChecked = computed(
  () => available.value.length > 0 && chosen.value.length === available.value.length,
)
const someChecked = computed(() => chosen.value.length > 0 && !allChecked.value)
const chosenBytes = computed(() => chosen.value.reduce((s, r) => s + r.bytes, 0))

watch(
  () => props.show,
  (open) => {
    if (!open) return
    selected.value = new Set()
    error.value = ''
  },
  { immediate: true },
)

function toggle(key: number, on: boolean) {
  const next = new Set(selected.value)
  if (on) next.add(key)
  else next.delete(key)
  selected.value = next
}
function toggleAll(on: boolean) {
  selected.value = new Set(on ? available.value.map((r) => r.key) : [])
}

function confirm() {
  if (!chosen.value.length) return
  const size = formatBytes(chosenBytes.value)
  dialogs.warning({
    title: t('system.clear.title'),
    content: allChecked.value
      ? t('system.clear.confirmAll', { size })
      : t('system.clear.confirm', { n: chosen.value.length, size }),
    positiveText: t('common.delete'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => void remove(),
  })
}

async function remove() {
  busy.value = true
  error.value = ''
  try {
    const keys = chosen.value.map((r) => r.key)
    const { data, error: e } = await api.POST('/recordings/clear', {
      body: { cameraIds: keys.filter((k) => k !== DELETED), deletedCameras: keys.includes(DELETED) },
    })
    if (e || !data) throw toApiError(e)
    message.success(t('system.clear.done', { n: data.files, size: formatBytes(data.bytes) }))
    if (data.skipped > 0) message.info(t('system.clear.skipped'))
    emit('cleared')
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
    :title="t('system.clear.title')"
    class="rec-clear-dialog"
    data-test="rec-clear-dialog"
    @update:show="emit('update:show', $event)"
  >
    <p class="help">{{ t('system.clear.help') }}</p>
    <div class="row all">
      <NCheckbox
        :checked="allChecked"
        :indeterminate="someChecked"
        :disabled="!available.length"
        data-test="clear-all"
        @update:checked="toggleAll"
      >
        <span class="label">
          <span class="name">{{ t('system.clear.all') }}</span>
        </span>
      </NCheckbox>
    </div>
    <div class="list">
      <div v-for="r in rows" :key="r.key" class="row" :data-test="`clear-row-${r.key}`">
        <NCheckbox
          :checked="selected.has(r.key)"
          :disabled="r.bytes <= 0"
          @update:checked="(on: boolean) => toggle(r.key, on)"
        >
          <span class="label">
            <span class="name">{{ r.name }}</span>
            <span class="size ee-tabular">{{ formatBytes(r.bytes) }}</span>
            <span class="oldest ee-muted">{{
              r.oldest ? t('system.clear.oldest', { time: formatDateTime(r.oldest, timeZone) }) : ''
            }}</span>
          </span>
        </NCheckbox>
      </div>
    </div>

    <p v-if="error" class="error" data-test="clear-error">{{ error }}</p>
    <template #footer>
      <div class="footer">
        <span class="summary ee-tabular" data-test="clear-summary">{{
          chosen.length
            ? t('system.clear.summary', { n: chosen.length, size: formatBytes(chosenBytes) })
            : t('system.clear.none')
        }}</span>
        <NButton @click="emit('update:show', false)">{{ t('common.cancel') }}</NButton>
        <NButton
          type="error"
          :disabled="!chosen.length"
          :loading="busy"
          data-test="clear-delete"
          @click="confirm"
        >
          {{ t('common.delete') }}
        </NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.help {
  margin: 0 0 12px;
  color: var(--ee-muted);
  font-size: 12px;
  line-height: 1.65;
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
.row :deep(.n-checkbox) {
  width: 100%;
  align-items: center;
}
.row :deep(.n-checkbox__label) {
  flex: 1;
  min-width: 0;
}
.label {
  display: flex;
  align-items: center;
  gap: 12px;
}
.name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.size {
  flex: none;
  min-width: 64px;
  text-align: right;
}
.oldest {
  flex: none;
  min-width: 150px;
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
.rec-clear-dialog {
  width: min(560px, calc(100vw - 32px));
}
</style>
