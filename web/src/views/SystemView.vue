<script setup lang="ts">
import { NAlert, NButton, NEmpty, NProgress, NSpin } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import ThresholdDialog from '@/components/ThresholdDialog.vue'
import { formatBytes, formatDateTime } from '@/utils/format'

type SystemStatus = components['schemas']['SystemStatus']
type CameraSystemStatus = components['schemas']['CameraSystemStatus']

// 系统状态（docs/05 §2.2、01 D-03，渲染图 design/mockups/png/web-06-system.png）。所有人可见，
// 存储容量、各摄像头的录像占用只有管理员看得到（接口不返回）。存储设置、外网访问、关于在 M2-W4 等加入。
const { t, te } = useI18n()
const session = useSessionStore()
const cams = useCamerasStore()

const REFRESH_MS = 5000

const status = ref<SystemStatus>()
const error = ref('')
const loading = ref(true)

async function load() {
  try {
    const { data, error: e } = await api.GET('/system/status')
    if (e || !data) throw toApiError(e)
    status.value = data
    error.value = ''
  } catch (e) {
    error.value = errorMessage(toApiError(e), t, te)
  } finally {
    loading.value = false
  }
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void load()
  // 摄像头列表用于显示主码流的编码和分辨率
  if (!cams.loaded) void cams.load().catch(() => undefined)
  timer = setInterval(() => {
    if (!document.hidden) void load()
  }, REFRESH_MS)
})
onBeforeUnmount(() => clearInterval(timer))

const storage = computed(() => status.value?.storage)
const storageBar = computed(() => {
  const s = storage.value
  if (!s || !s.totalBytes) return undefined
  const other = Math.max(0, s.totalBytes - s.freeBytes - s.recordingsBytes)
  return {
    recordings: (s.recordingsBytes / s.totalBytes) * 100,
    used: ((s.recordingsBytes + other) / s.totalBytes) * 100,
    other,
  }
})

// 各摄像头的估算天数相同（按所有摄像头的码率之和计算），取第一个有值的
const estimatedDays = computed(
  () => status.value?.cameras.find((c) => c.estimatedDays !== undefined)?.estimatedDays,
)
const estimateShort = computed(() => {
  const d = estimatedDays.value
  if (d === undefined) return false
  return cams.cameras.some((c) => c.enabled && c.recordEnabled && c.retentionDays > d)
})

const memory = computed(() => {
  const m = status.value?.memory
  if (!m) return undefined
  const used = m.totalBytes - m.availableBytes
  return { used, total: m.totalBytes, pct: Math.round((used / m.totalBytes) * 100) }
})

const uptime = computed(() => {
  const s = status.value?.uptimeSeconds ?? 0
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  return d > 0 ? t('system.uptimeValue', { d, h }) : t('system.uptimeHours', { h, m })
})

function state(c: CameraSystemStatus): { text: string; kind: string } {
  if (!c.enabled) return { text: t('camera.disabled'), kind: 'off' }
  const s = c.status
  if (!s.online) return { text: t('camera.offline'), kind: 'off' }
  if (s.recording) return { text: t('camera.recording'), kind: 'rec' }
  return { text: t('camera.online'), kind: 'ok' }
}

function stream(id: number): string {
  const v = cams.byId(id)?.streamInfo.main?.video
  return v ? `${v.codec === 'H264' ? 'H.264' : 'H.265'} · ${v.width}×${v.height}` : t('system.unknown')
}

function bitrate(c: CameraSystemStatus): string {
  const k = c.status.bitrateKbps
  if (!c.enabled || !c.status.online || !k) return t('system.unknown')
  return k >= 1000 ? `${(k / 1000).toFixed(1)} Mbps` : `${k} kbps`
}

const isAdmin = computed(() => session.user?.role === 'admin')
const thresholdDialog = ref(false)
const tz = computed(() => status.value?.timezone)
</script>

<template>
  <section class="page">
    <header class="head">
      <h1>{{ t('system.title') }}</h1>
    </header>
    <div v-if="loading" class="center"><NSpin /></div>
    <NEmpty v-else-if="!status" :description="error" class="center" data-test="status-error">
      <template #extra>
        <NButton @click="load">{{ t('common.retry') }}</NButton>
      </template>
    </NEmpty>
    <template v-else>
      <NAlert v-if="status.recordingPaused" type="error" class="paused" data-test="paused">
        {{ t('system.paused') }}
      </NAlert>
      <div class="cards">
        <div v-if="storage" class="card wide" data-test="storage-card">
          <div class="c-title">{{ t('system.storage') }} · {{ storage.dir }}</div>
          <div class="big">
            {{ formatBytes(storage.recordingsBytes) }}
            <small
              >{{ t('system.used') }} /
              {{ t('system.capacity', { total: formatBytes(storage.totalBytes) }) }}</small
            >
          </div>
          <div v-if="storageBar" class="bar">
            <span class="b-other" :style="{ width: `${storageBar.used}%` }" />
            <span class="b-rec" :style="{ width: `${storageBar.recordings}%` }" />
          </div>
          <div class="c-sub">
            {{
              t('system.storageDetail', {
                free: formatBytes(storage.freeBytes),
                other: formatBytes(storageBar?.other ?? 0),
                threshold: formatBytes(storage.thresholdBytes),
              })
            }}
            <NButton
              text
              type="primary"
              size="small"
              data-test="change-threshold"
              @click="thresholdDialog = true"
            >
              {{ t('system.changeThreshold') }}
            </NButton>
          </div>
          <div
            v-if="estimatedDays !== undefined"
            class="c-sub"
            :class="{ warn: estimateShort }"
            data-test="estimate"
          >
            {{
              estimateShort
                ? t('system.estimateShort', { days: Math.floor(estimatedDays) })
                : t('system.estimate', { days: Math.floor(estimatedDays) })
            }}
          </div>
        </div>
        <div class="card" data-test="cpu-card">
          <div class="c-title">{{ t('system.cpu') }}</div>
          <div class="big">
            {{ status.cpuPercent === undefined ? t('system.unknown') : Math.round(status.cpuPercent)
            }}<small v-if="status.cpuPercent !== undefined">%</small>
          </div>
          <NProgress
            v-if="status.cpuPercent !== undefined"
            type="line"
            :percentage="Math.min(100, Math.round(status.cpuPercent))"
            :show-indicator="false"
            :height="6"
          />
        </div>
        <div class="card" data-test="memory-card">
          <div class="c-title">{{ t('system.memory') }}</div>
          <template v-if="memory">
            <div class="big">{{ memory.pct }}<small>%</small></div>
            <div class="c-sub">
              {{
                t('system.memoryDetail', { used: formatBytes(memory.used), total: formatBytes(memory.total) })
              }}
            </div>
          </template>
          <div v-else class="big">{{ t('system.unknown') }}</div>
        </div>
        <div class="card" data-test="uptime-card">
          <div class="c-title">{{ t('system.uptime') }}</div>
          <div class="big">{{ uptime }}</div>
          <div class="c-sub">
            {{ t('system.version', { v: status.version }) }} · {{ t('system.mediaEngine') }}
            <span :class="status.mediaEngine === 'ok' ? 'ok' : 'bad'" data-test="engine">
              {{ status.mediaEngine === 'ok' ? t('system.engineOk') : t('system.engineDown') }}
            </span>
          </div>
        </div>
      </div>

      <div class="table-card">
        <div class="t-head">
          <span class="t-title">{{ t('system.cameras') }}</span>
          <span class="c-sub">{{ t('system.refresh') }}</span>
        </div>
        <div class="table">
          <div class="tr th" :class="{ admin: isAdmin }">
            <span>{{ t('system.columns.name') }}</span>
            <span>{{ t('system.columns.status') }}</span>
            <span>{{ t('system.columns.stream') }}</span>
            <span>{{ t('system.columns.bitrate') }}</span>
            <span>{{ t('system.columns.viewers') }}</span>
            <template v-if="isAdmin">
              <span>{{ t('system.columns.storage') }}</span>
              <span>{{ t('system.columns.oldest') }}</span>
            </template>
          </div>
          <div
            v-for="c in status.cameras"
            :key="c.id"
            class="tr"
            :class="{ admin: isAdmin }"
            :data-test="`sys-row-${c.id}`"
          >
            <span class="name">{{ c.name }}</span>
            <span><i class="dot" :class="state(c).kind" />{{ state(c).text }}</span>
            <span>{{ stream(c.id) }}</span>
            <span class="mono">{{ bitrate(c) }}</span>
            <span>{{
              c.status.viewers ? t('system.viewers', { n: c.status.viewers }) : t('system.unknown')
            }}</span>
            <template v-if="isAdmin">
              <span>{{
                c.recordingsBytes === undefined ? t('system.unknown') : formatBytes(c.recordingsBytes)
              }}</span>
              <span>{{
                c.oldestRecording ? formatDateTime(c.oldestRecording, tz) : t('system.unknown')
              }}</span>
            </template>
          </div>
          <div v-if="status.cameras.length === 0" class="tr empty">{{ t('live.empty') }}</div>
        </div>
      </div>
    </template>
    <ThresholdDialog v-model:show="thresholdDialog" @saved="load" />
  </section>
</template>

<style scoped>
.page {
  max-width: 1280px;
  margin: 0 auto;
}
.head {
  margin-bottom: 16px;
}
h1 {
  margin: 0;
  font-size: 22px;
}
.center {
  min-height: 40vh;
  display: grid;
  place-items: center;
}
.paused {
  margin-bottom: 16px;
}
.cards {
  display: grid;
  grid-template-columns: 1.6fr 1fr 1fr 1fr;
  gap: 16px;
  margin-bottom: 16px;
}
.card,
.table-card {
  padding: 18px 20px;
  background: #14171d;
  border: 1px solid #242a35;
  border-radius: 10px;
}
.c-title {
  color: var(--ee-text-2);
  margin-bottom: 8px;
}
.big {
  font-size: 30px;
  font-weight: 600;
  margin-bottom: 8px;
}
.big small {
  margin-left: 4px;
  font-size: 14px;
  font-weight: normal;
  color: var(--ee-text-2);
}
.c-sub {
  font-size: 13px;
  color: var(--ee-text-2);
  line-height: 1.6;
}
.c-sub.warn {
  color: #f5a524;
}
.bar {
  position: relative;
  height: 8px;
  margin: 4px 0 10px;
  background: #242a35;
  border-radius: 4px;
  overflow: hidden;
}
.bar span {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
}
.b-other {
  background: #5c6371;
}
.b-rec {
  background: #4f8cff;
}
.ok {
  color: #34c37b;
}
.bad {
  color: #f07178;
}
.t-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  margin-bottom: 8px;
}
.t-title {
  font-weight: 600;
}
.table {
  overflow-x: auto;
}
.tr {
  display: grid;
  grid-template-columns: 1.2fr 1fr 1.4fr 1fr 0.8fr;
  gap: 12px;
  min-width: 640px;
  padding: 10px 0;
  border-bottom: 1px solid #242a35;
  font-size: 14px;
}
.tr.admin {
  grid-template-columns: 1.2fr 1fr 1.4fr 1fr 0.8fr 1fr 1.3fr;
  min-width: 900px;
}
.tr:last-child {
  border-bottom: none;
}
.th {
  font-size: 13px;
  color: var(--ee-text-2);
}
.name {
  font-weight: 600;
}
.mono {
  font-family: ui-monospace, Menlo, Consolas, monospace;
}
.empty {
  display: block;
  color: var(--ee-text-2);
}
.dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-right: 6px;
  border-radius: 50%;
  vertical-align: middle;
  background: #6b7280;
}
.dot.rec {
  background: #f05252;
}
.dot.ok {
  background: #34c37b;
}
@media (max-width: 1000px) {
  .cards {
    grid-template-columns: 1fr 1fr;
  }
  .card.wide {
    grid-column: 1 / -1;
  }
}
</style>
