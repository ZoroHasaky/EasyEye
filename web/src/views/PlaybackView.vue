<script setup lang="ts">
import { NButton, NButtonGroup, NEmpty, NSpin, useMessage } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import PageHeader from '@/components/PageHeader.vue'
import PlaybackTimeline, { type MotionRange, type Range } from '@/components/PlaybackTimeline.vue'
import RecordingCalendar from '@/components/RecordingCalendar.vue'
import { PlaybackController, SPEEDS, type PlaybackState } from '@/player/playback'
import { saveScreenshot } from '@/player/screenshot'
import { useCamerasStore, type Camera } from '@/stores/cameras'
import { snapshotUrl } from '@/utils/snapshot'
import { addDays, dayOf, formatClock, formatDay, startOfDay } from '@/utils/tz'

// 录像回放（docs/05 §2.4，渲染图 design/mockups/png/web-02-playback.png）。
// 地址：/playback/:cameraId?date=YYYY-MM-DD&t=<毫秒>，刷新或分享时回到同一位置。
// 日期按家庭时区划分（docs/05 §1.3），时区取自日历接口。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const message = useMessage()
const cams = useCamerasStore()

const TIMELINE_REFRESH_MS = 30_000
const POSITION_TICK_MS = 250

const loading = ref(!cams.loaded)
const loadError = ref('')
// 家庭时区在日历接口返回后才知道。在此之前不请求时间轴、不开始播放，否则人在外地时第一次请求会用错日期
const timeZone = ref(Intl.DateTimeFormat().resolvedOptions().timeZone)
const tzKnown = ref(false)
const month = ref('')
const calendarDays = ref<string[]>([])
const calendarLoading = ref(false)
const recordings = ref<Range[]>([])
const motion = ref<MotionRange[]>([])
const timelineError = ref('')
const state = ref<PlaybackState>('idle')
const playError = ref('')
const position = ref<number>()
const speed = ref(1)
const muted = ref(true)
const video = ref<HTMLVideoElement>()
const stage = ref<HTMLElement>()
const player = shallowRef<PlaybackController>()

const cameraId = computed(() => {
  const n = Number(route.params.cameraId)
  return Number.isInteger(n) && n > 0 ? n : undefined
})
const camera = computed(() => (cameraId.value ? cams.byId(cameraId.value) : undefined))
const today = computed(() => dayOf(Date.now(), timeZone.value))
const date = computed(() => {
  const d = route.query.date
  return typeof d === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(d) ? d : today.value
})
const dayFrom = computed(() => startOfDay(date.value, timeZone.value))
const dayTo = computed(() => startOfDay(addDays(date.value, 1), timeZone.value))

function go(query: Record<string, string | undefined>, id = cameraId.value) {
  const q = { ...route.query, ...query }
  for (const k of Object.keys(q)) if (q[k] === undefined) delete q[k]
  void router.replace({ name: 'playback', params: { cameraId: id ? String(id) : undefined }, query: q })
}

async function loadCameras() {
  loadError.value = ''
  try {
    await cams.load()
  } catch (e) {
    loadError.value = errorMessage(toApiError(e), t, te)
  } finally {
    loading.value = false
  }
}

// 没有选摄像头时选第一个
watch(
  () => [cams.loaded, cameraId.value] as const,
  ([loaded, id]) => {
    if (loaded && !id && cams.cameras[0]) go({}, cams.cameras[0].id)
  },
  { immediate: true },
)

async function loadCalendar() {
  const id = cameraId.value
  if (!id || !month.value) return
  calendarLoading.value = true
  try {
    const { data, error } = await api.GET('/cameras/{id}/calendar', {
      params: { path: { id }, query: { month: month.value } },
    })
    if (error || !data) throw toApiError(error)
    if (id !== cameraId.value) return
    calendarDays.value = data.days
    if (data.timezone !== timeZone.value) timeZone.value = data.timezone
  } catch {
    calendarDays.value = []
  } finally {
    calendarLoading.value = false
    // 日历接口失败时按浏览器的时区继续，页面仍然可用
    tzKnown.value = true
  }
}

async function loadTimeline() {
  const id = cameraId.value
  if (!id) return
  const from = dayFrom.value
  const to = dayTo.value
  try {
    const { data, error } = await api.GET('/cameras/{id}/timeline', {
      params: { path: { id }, query: { from: new Date(from).toISOString(), to: new Date(to).toISOString() } },
    })
    if (error || !data) throw toApiError(error)
    if (id !== cameraId.value || from !== dayFrom.value) return
    const conv = (r: { start: string; end: string }) => ({
      start: Date.parse(r.start),
      end: Date.parse(r.end),
    })
    recordings.value = data.recordings.map(conv)
    motion.value = data.motionEvents.map((m) => ({ ...conv(m), peak: m.peak }))
    hasMotion.value ||= motion.value.length > 0
    timelineError.value = ''
  } catch (e) {
    timelineError.value = errorMessage(toApiError(e), t, te)
  }
}

// 选的日期所在的月份；切换日期或摄像头时更新日历
watch(
  [date, cameraId],
  () => {
    month.value = date.value.slice(0, 7)
  },
  { immediate: true },
)
watch([month, cameraId], loadCalendar, { immediate: true })
watch([cameraId, dayFrom, tzKnown], () => {
  recordings.value = []
  motion.value = []
  if (tzKnown.value) void loadTimeline()
})

// 播放器跟随摄像头
watch(
  [cameraId, video, tzKnown],
  ([id, v, known]) => {
    player.value?.destroy()
    player.value = undefined
    position.value = undefined
    state.value = 'idle'
    if (!id || !v || !known) return
    player.value = new PlaybackController(v, {
      cameraId: id,
      onChange: (s) => {
        state.value = s.state
        playError.value = s.error && s.state === 'error' ? errorMessage(s.error, t, te) : ''
      },
    })
    player.value.setRate(speed.value)
    start()
  },
  { flush: 'post' },
)

/** 打开页面或换了摄像头、日期后开始播放：地址中有 t 时从 t 开始，否则从这一天第一段录像开始。 */
function start() {
  const tq = Number(route.query.t)
  const at = Number.isFinite(tq) && tq >= dayFrom.value && tq < dayTo.value ? tq : dayFrom.value
  void player.value?.seek(at)
}

function seek(at: number) {
  void player.value?.seek(at)
  position.value = at
}

function selectDay(d: string) {
  if (d === date.value) return
  go({ date: d, t: undefined })
}

// 换了日期：当前播放位置不在这一天时（从日历选的），从这一天开始播放；播过 0 点自动换日期时不打断
watch(dayFrom, (from) => {
  const p = position.value
  if (p === undefined || p < from || p >= dayTo.value) start()
})

function selectCamera(c: Camera) {
  if (c.id === cameraId.value) return
  // 换摄像头时保留日期和当前时刻，方便对照同一时间不同角度的画面
  go({ t: position.value === undefined ? undefined : String(Math.round(position.value)) }, c.id)
}

watch(speed, (s) => player.value?.setRate(s))
watch(muted, (m) => {
  if (video.value) video.value.muted = m
})

// 播放位置：定时读取。播到第二天时切换日期，时间轴跟着走
let tick: ReturnType<typeof setInterval> | undefined
let lastUrlUpdate = 0
onMounted(() => {
  void loadCameras()
  tick = setInterval(() => {
    const p = player.value?.position()
    if (p === undefined || state.value === 'loading') return
    position.value = p
    if (p >= dayTo.value) {
      go({ date: dayOf(p, timeZone.value), t: String(Math.round(p)) })
      return
    }
    // 地址里的 t 每 5 秒更新一次，刷新页面时回到附近
    const now = Date.now()
    if (now - lastUrlUpdate > 5000) {
      lastUrlUpdate = now
      go({ t: String(Math.round(p)) })
    }
  }, POSITION_TICK_MS)
})

// 今天的时间轴定时刷新（正在录像，结束时间在增长）
let refresh: ReturnType<typeof setInterval> | undefined
watch(
  () => date.value === today.value,
  (isToday) => {
    clearInterval(refresh)
    if (isToday) refresh = setInterval(() => void loadTimeline(), TIMELINE_REFRESH_MS)
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  clearInterval(tick)
  clearInterval(refresh)
  player.value?.destroy()
})

const statusText = computed(() => {
  switch (state.value) {
    case 'loading':
      return t('playback.loading')
    case 'waiting':
      return t('playback.buffering')
    case 'ended':
      return t('playback.ended')
    case 'no_recording':
      return t('playback.noRecording')
    case 'error':
      return playError.value || t('player.error')
  }
  return ''
})

const clock = computed(() =>
  position.value === undefined ? '--:--:--' : formatClock(position.value, timeZone.value),
)
const totalRecorded = computed(() => recordings.value.reduce((s, r) => s + (r.end - r.start), 0))
const recordedText = computed(() => {
  const m = Math.round(totalRecorded.value / 60_000)
  return t('playback.recorded', { h: Math.floor(m / 60), m: m % 60 })
})

// 上一个 / 下一个移动片段（docs/05 §2.4）。这一天的时间轴上没有时向服务端查询，可以跳到别的日期；
// 摄像头没有移动片段时（关闭了侦测）按录像区间跳转。跳到片段开始前 2 秒，看到移动发生的过程（docs/03 §7.3）
const MOTION_LEAD = 2000
const hasMotion = ref(false)
watch(cameraId, () => (hasMotion.value = false))
const jumpList = computed(() => (hasMotion.value ? motion.value : recordings.value))
// 判断“之前、之后”时留出余量：刚跳到片段开始前 2 秒，再按“上一个”应该跳到更早的片段
const isBefore = (r: Range, p: number) => r.start < p - MOTION_LEAD - 1000
const isAfter = (r: Range, p: number) => r.start > p + MOTION_LEAD + 1000

async function jump(dir: -1 | 1) {
  const p = position.value ?? dayFrom.value
  const list = jumpList.value
  const local = dir > 0 ? list.find((r) => isAfter(r, p)) : [...list].reverse().find((r) => isBefore(r, p))
  if (local) {
    seek(hasMotion.value ? local.start - MOTION_LEAD : local.start)
    return
  }
  const id = cameraId.value
  if (!hasMotion.value || !id) return
  const at = new Date(dir > 0 ? p + MOTION_LEAD + 1000 : p - MOTION_LEAD - 1000).toISOString()
  const { data } = await api.GET('/cameras/{id}/motion-events', {
    params: { path: { id }, query: { at, direction: dir > 0 ? 'forward' : 'backward' } },
  })
  const target = data?.[0]
  if (!target || id !== cameraId.value) {
    message.info(t(dir > 0 ? 'playback.noNextMotion' : 'playback.noPrevMotion'))
    return
  }
  const start = Date.parse(target.start) - MOTION_LEAD
  go({ date: dayOf(start, timeZone.value), t: String(start) })
  seek(start)
}
const canPrev = computed(() => {
  const p = position.value
  return p !== undefined && (hasMotion.value || jumpList.value.some((r) => isBefore(r, p)))
})
const canNext = computed(() => {
  const p = position.value ?? dayFrom.value
  return hasMotion.value || jumpList.value.some((r) => isAfter(r, p))
})

async function screenshot() {
  if (video.value && (await saveScreenshot(video.value, camera.value?.name ?? 'camera'))) {
    message.success(t('player.screenshotSaved'))
  }
}

const fullscreen = ref(false)
function onFullscreenChange() {
  fullscreen.value = !!document.fullscreenElement
}
async function toggleFullscreen() {
  if (document.fullscreenElement) {
    await document.exitFullscreen().catch(() => undefined)
    return
  }
  if (stage.value?.requestFullscreen) {
    await stage.value.requestFullscreen().catch(() => undefined)
    return
  }
  ;(
    video.value as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | undefined
  )?.webkitEnterFullscreen?.()
}
function onKey(e: KeyboardEvent) {
  if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement) return
  if (e.key === ' ') {
    player.value?.toggle()
    e.preventDefault()
  }
}
onMounted(() => {
  document.addEventListener('fullscreenchange', onFullscreenChange)
  document.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  document.removeEventListener('keydown', onKey)
})

const showCalendar = ref(false)
function onCalendarSelect(d: string) {
  showCalendar.value = false
  selectDay(d)
}
</script>

<template>
  <PageHeader :title="t('nav.playback')" />
  <div class="ee-body">
    <div v-if="loading" class="center"><NSpin /></div>
    <section v-else-if="loadError" class="center">
      <NEmpty :description="loadError">
        <template #extra>
          <NButton @click="loadCameras">{{ t('common.retry') }}</NButton>
        </template>
      </NEmpty>
    </section>
    <section v-else-if="cams.cameras.length === 0" class="center">
      <NEmpty :description="t('live.empty')" size="large" data-test="empty" />
    </section>
    <div v-else class="playback">
      <aside class="side" :class="{ open: showCalendar }">
        <RecordingCalendar
          v-model:month="month"
          :selected="date"
          :days="calendarDays"
          :today="today"
          :loading="calendarLoading"
          @select="onCalendarSelect"
        />
        <div class="side-title">{{ t('live.cameras') }}</div>
        <div class="cams">
          <button
            v-for="c in cams.cameras"
            :key="c.id"
            type="button"
            class="cam"
            :class="{ active: c.id === cameraId }"
            :data-test="`pb-cam-${c.id}`"
            @click="selectCamera(c)"
          >
            <img
              v-if="c.enabled && c.status?.online"
              class="thumb"
              :src="snapshotUrl(c.id)"
              alt=""
              loading="lazy"
            />
            <span v-else class="thumb" />
            <span class="cam-name">{{ c.name }}</span>
          </button>
        </div>
      </aside>

      <section class="main">
        <div ref="stage" class="stage" :class="{ fs: fullscreen }">
          <video
            ref="video"
            class="video"
            :muted="muted"
            playsinline
            disablepictureinpicture
            data-test="playback-video"
            @click="player?.toggle()"
          />
          <div class="stamp" data-test="stamp">{{ date }} {{ clock }}</div>
          <div v-if="statusText" class="overlay" :class="{ dim: state === 'waiting' || state === 'loading' }">
            <NSpin v-if="state === 'loading' || state === 'waiting'" size="small" />
            <span data-test="playback-status">{{ statusText }}</span>
          </div>
        </div>

        <div class="controls">
          <NButton :disabled="!canPrev" data-test="prev-seg" @click="jump(-1)"
            >‹ {{ t(hasMotion ? 'playback.prevMotion' : 'playback.prev') }}</NButton
          >
          <NButton
            type="primary"
            circle
            class="play"
            :disabled="state === 'no_recording' || state === 'idle'"
            data-test="play"
            :title="state === 'playing' ? t('playback.pause') : t('playback.play')"
            @click="player?.toggle()"
          >
            {{ state === 'playing' || state === 'waiting' ? '❚❚' : '▶' }}
          </NButton>
          <NButton :disabled="!canNext" data-test="next-seg" @click="jump(1)"
            >{{ t(hasMotion ? 'playback.nextMotion' : 'playback.next') }} ›</NButton
          >
          <div class="now">
            <div class="clock" data-test="clock">{{ clock }}</div>
            <div class="sub">{{ camera?.name }} · {{ formatDay(date) }}</div>
          </div>
          <span class="label">{{ t('playback.speed') }}</span>
          <NButtonGroup size="small">
            <NButton
              v-for="s in SPEEDS"
              :key="s"
              :type="speed === s ? 'primary' : 'default'"
              :data-test="`speed-${s}`"
              @click="speed = s"
            >
              {{ s }}×
            </NButton>
          </NButtonGroup>
          <NButton size="small" data-test="pb-mute" @click="muted = !muted">
            {{ muted ? t('player.unmute') : t('player.mute') }}
          </NButton>
          <NButton size="small" data-test="pb-screenshot" @click="screenshot">{{
            t('player.screenshot')
          }}</NButton>
          <NButton size="small" @click="toggleFullscreen">
            {{ fullscreen ? t('live.exitFullscreen') : t('live.fullscreen') }}
          </NButton>
        </div>

        <div class="timeline-card">
          <div class="tl-head">
            <button type="button" class="day-btn" data-test="day-title" @click="showCalendar = !showCalendar">
              {{ formatDay(date) }}
            </button>
            <span class="tl-sub">{{ recordings.length ? recordedText : t('playback.noRecordingDay') }}</span>
            <span class="legend">
              <i class="lg rec" />{{ t('playback.legendRecording') }} <i class="lg motion" />{{
                t('playback.legendMotion')
              }}
              <i class="lg none" />{{ t('playback.legendNone') }}
            </span>
          </div>
          <div v-if="timelineError" class="tl-error">{{ timelineError }}</div>
          <PlaybackTimeline
            :from="dayFrom"
            :to="dayTo"
            :recordings="recordings"
            :motion="motion"
            :position="position"
            :time-zone="timeZone"
            @seek="seek"
          />
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.center {
  min-height: 100%;
  display: grid;
  place-items: center;
}
.playback {
  display: flex;
  gap: 20px;
  min-height: 100%;
}
.side {
  flex: none;
  width: 300px;
  padding: 16px;
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-lg);
  overflow-y: auto;
}
.side-title {
  margin: 20px 4px 8px;
  padding-top: 16px;
  font-size: 13px;
  color: var(--ee-muted);
  border-top: 1px solid var(--ee-line);
}
.cam {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 6px;
  color: inherit;
  font: inherit;
  text-align: left;
  background: none;
  border: none;
  border-radius: 6px;
  cursor: pointer;
}
.cam:hover,
.cam.active {
  background: var(--ee-hover);
}
.thumb {
  flex: none;
  width: 72px;
  height: 40px;
  border-radius: 4px;
  object-fit: cover;
  background: var(--ee-stage);
}
.cam-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.stage {
  position: relative;
  aspect-ratio: 16 / 9;
  max-height: calc(100vh - 360px);
  color: var(--ee-player-text);
  background: var(--ee-stage);
  border-radius: 8px;
  overflow: hidden;
}
.stage.fs {
  max-height: none;
  border-radius: 0;
}
.video {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
}
.stamp {
  position: absolute;
  top: 12px;
  left: 14px;
  font: 14px var(--ee-mono);
  color: #fff;
  text-shadow: 0 1px 2px rgb(0 0 0 / 80%);
  pointer-events: none;
}
.overlay {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  background: var(--ee-stage);
  pointer-events: none;
}
.overlay.dim {
  background: var(--ee-player-scrim);
}
.controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
.play {
  width: 44px;
  height: 44px;
}
.now {
  margin-right: auto;
  min-width: 0;
}
.clock {
  font: 600 22px var(--ee-mono);
}
.sub {
  font-size: 13px;
  color: var(--ee-muted);
}
.label {
  font-size: 13px;
  color: var(--ee-muted);
}
.timeline-card {
  padding: 14px 20px 10px;
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: 8px;
}
.tl-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 12px;
  margin-bottom: 6px;
}
.day-btn {
  padding: 0;
  color: inherit;
  font: inherit;
  font-weight: 600;
  background: none;
  border: none;
  cursor: default;
}
.tl-sub {
  font-size: 13px;
  color: var(--ee-muted);
}
.legend {
  margin-left: auto;
  font-size: 13px;
  color: var(--ee-muted);
}
.lg {
  display: inline-block;
  width: 12px;
  height: 8px;
  margin: 0 4px 0 10px;
  border-radius: 2px;
}
.lg.rec {
  background: var(--ee-rec-bar);
}
.lg.none {
  background: var(--ee-line);
}
.lg.motion {
  background: var(--ee-motion);
}
.tl-error {
  font-size: 13px;
  color: var(--ee-danger);
}
/* 手机竖屏：从上到下为视频、时间轴；日历和摄像头列表收在日期按钮里（docs/05 §2.4） */
@media (max-width: 760px) {
  .playback {
    flex-direction: column;
    gap: 12px;
  }
  .side {
    display: none;
    width: auto;
  }
  .side.open {
    display: block;
    order: 3;
  }
  .stage {
    max-height: none;
  }
  .timeline-card {
    padding: 10px 12px 6px;
  }
  .day-btn {
    color: var(--ee-primary-text);
    cursor: pointer;
  }
  .day-btn::after {
    content: ' ▾';
  }
  .legend,
  .label {
    display: none;
  }
  .now {
    flex-basis: 100%;
    order: -1;
  }
}
</style>
