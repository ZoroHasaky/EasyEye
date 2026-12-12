<script setup lang="ts">
import { NAlert, NButton, NEmpty, NPopconfirm, NSpin, NSwitch, useMessage } from 'naive-ui'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import CameraDialog from '@/components/CameraDialog.vue'
import ManageTabs from '@/components/ManageTabs.vue'
import MaskEditor from '@/components/MaskEditor.vue'
import PageHeader from '@/components/PageHeader.vue'
import RoomsDialog from '@/components/RoomsDialog.vue'
import { useCamerasStore, type Camera } from '@/stores/cameras'
import { snapshotUrl } from '@/utils/snapshot'

type SystemStatus = components['schemas']['SystemStatus']

// 摄像头管理（管理员，docs/05 §2.5）：列表、添加、修改、删除、排序、启用和录像开关。
// ?add=1 直接打开添加对话框（实时预览页的“添加摄像头”）。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const message = useMessage()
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

// 码率和剩余空间用于在修改对话框中估算录像占用的空间，拿不到时不显示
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
    // 添加完成后跳到这台摄像头的预览画面（docs/05 §2.5）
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

async function remove(c: Camera) {
  const { error, response } = await api.DELETE('/cameras/{id}', { params: { path: { id: c.id } } })
  if (error || !response.ok) {
    message.error(errorMessage(toApiError(error), t, te))
    return
  }
  message.success(t('cameras.deleted'))
  await load()
}

async function move(i: number, d: -1 | 1) {
  const ids = cams.cameras.map((c) => c.id)
  const j = i + d
  if (j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j]!, ids[i]!]
  const { error, response } = await api.PUT('/cameras/order', { body: { ids } })
  if (error || !response.ok) {
    message.error(errorMessage(toApiError(error), t, te))
    return
  }
  await load()
}

function stateOf(c: Camera): { text: string; kind: string } {
  if (!c.enabled) return { text: t('camera.disabled'), kind: 'off' }
  if (!c.status) return { text: t('camera.connecting'), kind: 'wait' }
  if (!c.status.online) return { text: t('camera.offline'), kind: 'off' }
  if (c.status.recording) return { text: t('camera.recording'), kind: 'rec' }
  return { text: c.recordEnabled ? t('camera.recordingPaused') : t('camera.online'), kind: 'ok' }
}

function streamText(c: Camera): string {
  const v = c.streamInfo.main?.video
  if (!v) return '-'
  return `${v.codec === 'H264' ? 'H.264' : 'H.265'} · ${v.width}×${v.height}`
}

const editBitrate = computed(() => {
  const id = editing.value?.id
  return (
    status.value?.cameras.find((c) => c.id === id)?.averageBitrateKbps ?? editing.value?.status?.bitrateKbps
  )
})
</script>

<template>
  <PageHeader :title="t('nav.manage')"><ManageTabs /></PageHeader>
  <section class="ee-body">
    <header class="head">
      <h2>{{ t('cameras.title') }}</h2>
      <span class="summary">
        {{ t('cameras.summary', { total: cams.cameras.length, online: cams.onlineCount }) }}
      </span>
      <div class="actions">
        <NButton data-test="manage-rooms" @click="roomsDialog = true">{{ t('cameras.rooms') }}</NButton>
        <NButton type="primary" data-test="add-camera" @click="openAdd"> + {{ t('cameras.add') }} </NButton>
      </div>
    </header>

    <div v-if="loading" class="center"><NSpin /></div>
    <NAlert v-else-if="loadError" type="error" data-test="load-error">
      {{ loadError }}
      <NButton text type="primary" @click="load">{{ t('common.retry') }}</NButton>
    </NAlert>
    <NEmpty v-else-if="cams.cameras.length === 0" :description="t('cameras.empty')" class="center" />
    <div v-else class="table">
      <div class="tr th">
        <span class="c-thumb" />
        <span class="c-name">{{ t('cameras.columns.name') }}</span>
        <span class="c-room">{{ t('cameras.columns.room') }}</span>
        <span class="c-status">{{ t('cameras.columns.status') }}</span>
        <span class="c-stream">{{ t('cameras.columns.stream') }}</span>
        <span class="c-record">{{ t('cameras.columns.record') }}</span>
        <span class="c-enabled">{{ t('cameras.columns.enabled') }}</span>
        <span class="c-ops">{{ t('cameras.columns.actions') }}</span>
      </div>
      <div v-for="(c, i) in cams.cameras" :key="c.id" class="tr" :data-test="`row-${c.id}`">
        <span class="c-thumb">
          <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
        </span>
        <span class="c-name">{{ c.name }}</span>
        <span class="c-room">{{ cams.roomName(c.roomId) ?? '-' }}</span>
        <span class="c-status"><span class="dot" :class="stateOf(c).kind" />{{ stateOf(c).text }}</span>
        <span class="c-stream">{{ streamText(c) }}</span>
        <span class="c-record">
          <NSwitch
            :value="c.recordEnabled"
            size="small"
            :loading="busyId === c.id"
            :data-test="`record-${c.id}`"
            @update:value="(v: boolean) => patch(c, { recordEnabled: v })"
          />
          <span class="muted">{{ t('cameras.retention', { days: c.retentionDays }) }}</span>
        </span>
        <span class="c-enabled">
          <NSwitch
            :value="c.enabled"
            size="small"
            :loading="busyId === c.id"
            :data-test="`enabled-${c.id}`"
            @update:value="(v: boolean) => patch(c, { enabled: v })"
          />
        </span>
        <span class="c-ops">
          <NButton
            size="tiny"
            quaternary
            :disabled="i === 0"
            :title="t('common.moveUp')"
            @click="move(i, -1)"
          >
            ↑
          </NButton>
          <NButton
            size="tiny"
            quaternary
            :disabled="i === cams.cameras.length - 1"
            :title="t('common.moveDown')"
            @click="move(i, 1)"
          >
            ↓
          </NButton>
          <NButton size="tiny" quaternary type="primary" :data-test="`edit-${c.id}`" @click="openEdit(c)">
            {{ t('common.edit') }}
          </NButton>
          <NButton
            size="tiny"
            quaternary
            :title="t('masks.button')"
            :data-test="`masks-${c.id}`"
            @click="openMasks(c)"
          >
            {{ t('masks.button')
            }}<template v-if="c.motionMasks.length"> · {{ c.motionMasks.length }}</template>
          </NButton>
          <NPopconfirm @positive-click="remove(c)">
            <template #trigger>
              <NButton size="tiny" quaternary type="error" :data-test="`delete-${c.id}`">
                {{ t('common.delete') }}
              </NButton>
            </template>
            {{ t('cameras.deleteConfirm', { name: c.name }) }}
          </NPopconfirm>
        </span>
      </div>
    </div>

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
  </section>
</template>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 48px;
  margin-bottom: 8px;
}
h2 {
  margin: 0;
  font-size: var(--ee-fs-section);
  line-height: var(--ee-lh-section);
  font-weight: 600;
}
.summary {
  color: var(--ee-muted);
}
.actions {
  margin-left: auto;
  display: flex;
  gap: 8px;
}
.center {
  min-height: 40vh;
  display: grid;
  place-items: center;
}
.table {
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-lg);
  overflow-x: auto;
}
.tr {
  display: grid;
  grid-template-columns: 96px minmax(120px, 1.2fr) 100px 110px 150px 170px 64px 200px;
  align-items: center;
  gap: 12px;
  min-width: 1040px;
  padding: 8px 16px;
  border-bottom: 1px solid var(--ee-line);
}
.tr:last-child {
  border-bottom: none;
}
.th {
  font-size: 13px;
  color: var(--ee-muted);
}
.c-thumb {
  width: 96px;
  height: 54px;
  border-radius: 4px;
  overflow: hidden;
  background: var(--ee-stage);
}
.th .c-thumb {
  height: auto;
  background: none;
}
.c-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.c-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.c-record {
  display: flex;
  align-items: center;
  gap: 8px;
}
.muted {
  font-size: 12px;
  color: var(--ee-muted);
}
.c-ops {
  display: flex;
  gap: 2px;
}
.dot {
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 6px;
  border-radius: 50%;
  vertical-align: middle;
  background: var(--ee-st-idle);
}
.dot.rec {
  background: var(--ee-st-recording);
}
.dot.ok {
  background: var(--ee-st-online);
}
.dot.wait {
  background: var(--ee-st-waiting);
}
</style>
