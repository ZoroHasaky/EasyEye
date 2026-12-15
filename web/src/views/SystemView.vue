<script setup lang="ts">
import { NAlert, NButton, NEmpty, NProgress, NSpin } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'
import ManageShell from '@/components/ManageShell.vue'
import RecordingsClearDialog from '@/components/RecordingsClearDialog.vue'
import StorageDialog from '@/components/StorageDialog.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { formatBytes, formatDateTime } from '@/utils/format'

type SystemStatus = components['schemas']['SystemStatus']
type CameraSystemStatus = components['schemas']['CameraSystemStatus']

// 系统仪表盘（重构布局）：
// 顶部全宽存储分析主卡（分色堆叠条 + 图例与水位）+ 三栏主机遥测 Bento 卡（CPU / 内存 / 运行与媒体服务）+ 摄像头遥测表。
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

function state(c: CameraSystemStatus): { text: string; kind: string; tone?: string } {
  if (!c.enabled) return { text: t('camera.disabled'), kind: '' }
  const s = c.status
  if (!s.online) return { text: t('camera.offline'), kind: '' }
  if (s.recording) return { text: t('camera.recording'), kind: 'recording', tone: 'ok' }
  return { text: t('camera.online'), kind: 'online' }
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
const storageDialog = ref(false)
const clearDialog = ref(false)
const deletedBytes = computed(() => storage.value?.deletedCamerasBytes ?? 0)
const tz = computed(() => status.value?.timezone)

const storageWarning = computed(() => {
  const a = cams.alert
  if (a?.level !== 'warning') return ''
  return a.deletedBefore
    ? t('alert.warning', { time: formatDateTime(a.deletedBefore, tz.value) })
    : t('alert.warningNoTime')
})
</script>

<template>
  <ManageShell :title="t('system.title')" :subtitle="t('manage.systemSummary')">
    <template #actions>
      <span class="ee-pill live-tick">
        <span class="ee-dot online" />
        {{ t('system.refresh') }}
      </span>
    </template>

    <div v-if="loading" class="center"><NSpin /></div>
    <NEmpty v-else-if="!status" :description="error" class="center" data-test="status-error">
      <template #extra>
        <NButton @click="load">{{ t('common.retry') }}</NButton>
      </template>
    </NEmpty>
    <template v-else>
      <NAlert v-if="status.recordingPaused" type="error" data-test="paused">
        {{ t('system.paused') }}
      </NAlert>
      <NAlert v-else-if="storageWarning" type="warning" data-test="storage-warning">
        {{ storageWarning }}
      </NAlert>

      <!-- 全宽存储分析主卡（仅管理员可见） -->
      <div v-if="storage" class="ee-card storage-hero" data-test="storage-card">
        <div class="hero-top">
          <div class="hero-title-group">
            <span class="icon-badge"><AppIcon name="storage" :size="20" /></span>
            <div>
              <div class="hero-title">{{ t('system.storage') }}</div>
              <div class="hero-dir ee-mono">{{ storage.dir }}</div>
            </div>
          </div>
          <div class="hero-actions">
            <NButton size="small" data-test="clear-recordings" @click="clearDialog = true">
              <template #icon><AppIcon name="delete" :size="16" /></template>
              {{ t('system.clear.title') }}
            </NButton>
            <NButton size="small" data-test="change-storage" @click="storageDialog = true">
              <template #icon><AppIcon name="settings" :size="16" /></template>
              {{ t('system.changeStorage') }}
            </NButton>
          </div>
        </div>

        <div class="hero-num">
          <strong class="ee-tabular">{{ formatBytes(storage.recordingsBytes) }}</strong>
          <span v-if="storage.limitBytes" class="hero-cap" data-test="storage-limit">
            {{ t('system.used') }} / {{ t('system.limitOf', { limit: formatBytes(storage.limitBytes) }) }} ·
            {{ t('system.capacity', { total: formatBytes(storage.totalBytes) }) }}
          </span>
          <span v-else class="hero-cap">
            {{ t('system.used') }} / {{ t('system.capacity', { total: formatBytes(storage.totalBytes) }) }}
          </span>
        </div>

        <div v-if="storageBar" class="bar">
          <span class="b-other" :style="{ width: `${storageBar.used}%` }" />
          <span class="b-rec" :style="{ width: `${storageBar.recordings}%` }" />
        </div>

        <div class="legend-grid">
          <div class="leg">
            <span class="l-dot rec" />
            <span class="l-k">{{ t('system.legendRec') }}</span>
            <strong class="l-v ee-tabular">{{ formatBytes(storage.recordingsBytes) }}</strong>
          </div>
          <div class="leg">
            <span class="l-dot other" />
            <span class="l-k">{{ t('system.legendOther') }}</span>
            <strong class="l-v ee-tabular">{{ formatBytes(storageBar?.other ?? 0) }}</strong>
          </div>
          <div class="leg">
            <span class="l-dot free" />
            <span class="l-k">{{ t('system.legendFree') }}</span>
            <strong class="l-v ee-tabular">{{ formatBytes(storage.freeBytes) }}</strong>
          </div>
          <div class="leg">
            <span class="l-dot warn" />
            <span class="l-k">{{ t('system.thresholdLabel') }}</span>
            <strong class="l-v ee-tabular">{{ formatBytes(storage.thresholdBytes) }}</strong>
          </div>
        </div>

        <div
          v-if="estimatedDays !== undefined"
          class="estimate-bar"
          :class="{ warn: estimateShort }"
          data-test="estimate"
        >
          <AppIcon :name="estimateShort ? 'warning' : 'info'" :size="16" />
          <span>
            {{
              estimateShort
                ? t('system.estimateShort', { days: Math.floor(estimatedDays) })
                : t('system.estimate', { days: Math.floor(estimatedDays) })
            }}
          </span>
        </div>
      </div>

      <!-- 三栏主机负载 Bento 卡 -->
      <div class="metrics-row">
        <div class="ee-card metric-card" data-test="cpu-card">
          <div class="m-head">
            <span class="m-title">{{ t('system.cpu') }}</span>
            <span class="m-icon"><AppIcon name="speed" :size="17" /></span>
          </div>
          <div class="big ee-tabular">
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

        <div class="ee-card metric-card" data-test="memory-card">
          <div class="m-head">
            <span class="m-title">{{ t('system.memory') }}</span>
            <span class="m-icon"><AppIcon name="computer" :size="17" /></span>
          </div>
          <template v-if="memory">
            <div class="big ee-tabular">{{ memory.pct }}<small>%</small></div>
            <NProgress type="line" :percentage="memory.pct" :show-indicator="false" :height="6" />
            <div class="c-sub ee-tabular">
              {{
                t('system.memoryDetail', { used: formatBytes(memory.used), total: formatBytes(memory.total) })
              }}
            </div>
          </template>
          <div v-else class="big">{{ t('system.unknown') }}</div>
        </div>

        <div class="ee-card metric-card" data-test="uptime-card">
          <div class="m-head">
            <span class="m-title">{{ t('system.uptime') }}</span>
            <span class="m-icon"><AppIcon name="sensors" :size="17" /></span>
          </div>
          <div class="big ee-tabular">{{ uptime }}</div>
          <div class="c-sub engine-line">
            <span>{{ t('system.version', { v: status.version }) }}</span>
            <span>·</span>
            <span>{{ t('system.mediaEngine') }}</span>
            <span class="ee-spill" :class="status.mediaEngine === 'ok' ? 'ok' : 'bad'" data-test="engine">{{
              status.mediaEngine === 'ok' ? t('system.engineOk') : t('system.engineDown')
            }}</span>
          </div>
        </div>
      </div>

      <!-- 摄像头实时遥测表 -->
      <div class="ee-card table-card">
        <div class="t-head">
          <span class="t-title">{{ t('system.cameras') }}</span>
          <span class="c-sub ee-tabular">{{ status.cameras.length }}</span>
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
            <span>
              <span class="ee-spill" :class="state(c).tone">
                <span class="ee-dot" :class="state(c).kind" />{{ state(c).text }}
              </span>
            </span>
            <span class="ee-mono stream-cell">{{ stream(c.id) }}</span>
            <span class="ee-mono">{{ bitrate(c) }}</span>
            <span>{{
              c.status.viewers ? t('system.viewers', { n: c.status.viewers }) : t('system.unknown')
            }}</span>
            <template v-if="isAdmin">
              <span class="ee-tabular">{{
                c.recordingsBytes === undefined ? t('system.unknown') : formatBytes(c.recordingsBytes)
              }}</span>
              <span class="ee-mono ee-muted">{{
                c.oldestRecording ? formatDateTime(c.oldestRecording, tz) : t('system.unknown')
              }}</span>
            </template>
          </div>
          <!-- 已删除的摄像头留下的录像（docs/03 §6.5），可以在“删除录像”中删除 -->
          <div v-if="isAdmin && deletedBytes > 0" class="tr admin" data-test="sys-row-deleted">
            <span class="name ee-muted">{{ t('system.clear.deletedCameras') }}</span>
            <span>{{ t('system.unknown') }}</span>
            <span>{{ t('system.unknown') }}</span>
            <span>{{ t('system.unknown') }}</span>
            <span>{{ t('system.unknown') }}</span>
            <span class="ee-tabular">{{ formatBytes(deletedBytes) }}</span>
            <span class="ee-muted">{{ t('system.unknown') }}</span>
          </div>
          <div v-if="status.cameras.length === 0" class="tr empty">{{ t('live.empty') }}</div>
        </div>
      </div>
    </template>
    <StorageDialog v-model:show="storageDialog" @saved="load" />
    <RecordingsClearDialog
      v-if="status && storage"
      v-model:show="clearDialog"
      :cameras="status.cameras"
      :deleted-bytes="deletedBytes"
      :time-zone="tz"
      @cleared="load"
    />
  </ManageShell>
</template>

<style scoped>
.center {
  min-height: 36vh;
  display: grid;
  place-items: center;
}
.live-tick {
  font-size: 12px;
  color: var(--ee-muted);
}

/* 存储主卡 */
.storage-hero {
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.hero-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.hero-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}
.hero-title-group {
  display: flex;
  align-items: center;
  gap: 12px;
}
.icon-badge {
  flex: none;
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 12px;
}
.hero-title {
  font-size: 15px;
  font-weight: 600;
}
.hero-dir {
  font-size: 12px;
  color: var(--ee-muted);
}
.hero-num {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 10px;
}
.hero-num strong {
  font-size: 32px;
  line-height: 36px;
  font-weight: 700;
  letter-spacing: -0.5px;
}
.hero-cap {
  font-size: 13px;
  color: var(--ee-muted);
}
.bar {
  position: relative;
  height: 11px;
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-pill);
  overflow: hidden;
}
.bar span {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  border-radius: inherit;
}
.b-other {
  background: var(--ee-line-strong);
}
.b-rec {
  background: var(--ee-primary);
}
.legend-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}
.leg {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 8px 10px;
  font-size: 12px;
  background: var(--ee-field);
  border-radius: var(--ee-r-md);
}
.l-dot {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.l-dot.rec {
  background: var(--ee-primary);
}
.l-dot.other {
  background: var(--ee-line-strong);
}
.l-dot.free {
  background: var(--ee-st-online);
}
.l-dot.warn {
  background: var(--ee-st-waiting);
}
.l-k {
  color: var(--ee-muted);
}
.l-v {
  margin-left: auto;
  font-weight: 600;
}
.estimate-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  font-size: 13px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: var(--ee-r-md);
}
.estimate-bar.warn {
  color: var(--ee-warning);
  background: var(--ee-warning-soft);
}

/* 三栏负载卡 */
.metrics-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--ee-s4);
}
.metric-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 16px 18px;
}
.m-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.m-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--ee-muted);
}
.m-icon {
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 9px;
}
.big {
  font-size: 28px;
  line-height: 32px;
  font-weight: 700;
  letter-spacing: -0.4px;
}
.big small {
  margin-left: 3px;
  font-size: 14px;
  font-weight: 500;
  color: var(--ee-muted);
}
.c-sub {
  font-size: 12px;
  color: var(--ee-muted);
}
.engine-line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

/* 摄像头遥测表 */
.table-card {
  overflow: hidden;
}
.t-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--ee-line);
  background: var(--ee-surface-subtle);
}
.t-title {
  font-size: 15px;
  font-weight: 600;
}
.table {
  overflow-x: auto;
}
.tr {
  display: grid;
  grid-template-columns: 1.2fr 1fr 1.4fr 1fr 0.8fr;
  align-items: center;
  gap: 12px;
  min-width: 640px;
  padding: 12px 18px;
  border-bottom: 1px solid var(--ee-line);
  font-size: 14px;
}
.tr.admin {
  grid-template-columns: 1.15fr 1fr 1.35fr 0.9fr 0.75fr 0.95fr 1.35fr;
  min-width: 880px;
}
.tr:last-child {
  border-bottom: none;
}
.tr.th {
  padding: 10px 18px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ee-muted);
  background: var(--ee-surface-subtle);
}
.name {
  font-weight: 600;
}
.stream-cell {
  font-size: 12px;
}
.empty {
  display: block;
  color: var(--ee-muted);
  text-align: center;
}
@media (max-width: 1060px) {
  .legend-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .metrics-row {
    grid-template-columns: 1fr;
  }
}
</style>
