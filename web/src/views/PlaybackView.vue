<script setup lang="ts">
import { NButton, NEmpty, NSpin, useMessage } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import PageHeader from '@/components/PageHeader.vue'
import PlaybackTimeline, { type MotionRange, type Range } from '@/components/PlaybackTimeline.vue'
import RecordingCalendar from '@/components/RecordingCalendar.vue'
import RecordingDeleteDialog from '@/components/RecordingDeleteDialog.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import PopPanel from '@/components/ui/PopPanel.vue'
import RoundIconButton from '@/components/ui/RoundIconButton.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import { PlaybackController, SPEEDS, type PlaybackState } from '@/player/playback'
import { saveScreenshot } from '@/player/screenshot'
import { useCamerasStore, type Camera } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { cameraState } from '@/utils/camera'
import { PHONE_QUERY, useMediaQuery } from '@/utils/media'
import { snapshotUrl } from '@/utils/snapshot'
import { addDays, dayOf, formatClock, formatDayShort, formatDuration, startOfDay, weekOf } from '@/utils/tz'

// 录像回放工作台（重构布局）：
// - 宽桌面（>= 1180px）：三区一屏工作台（左栏常驻日历与摄像头列表、中区大画幅视频舞台与日期切换、右栏移动片段流）+ 底部全宽精密时间轴与居中播控坞。
// - 中等桌面（600–1179px）：摄像头与日历收进顶部弹出面板，保持视频 + 事件流 + 底部全宽时间轴坞。
// - 手机（< 600px）：顶部选镜与日历、一周日期条、视频、时刻、时间轴、播控与 2×2 工具格。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const message = useMessage()
const cams = useCamerasStore()
const phone = useMediaQuery(PHONE_QUERY)
const compactStudio = useMediaQuery('(max-width: 1179px)')
const wideStudio = computed(() => !phone.value && !compactStudio.value)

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

// 上一个 / 下一个移动片段（docs/05 §2.4）
const MOTION_LEAD = 2000
const hasMotion = ref(false)
watch(cameraId, () => (hasMotion.value = false))
const jumpList = computed(() => (hasMotion.value ? motion.value : recordings.value))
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
const showCameras = ref(false)
function onCalendarSelect(d: string) {
  showCalendar.value = false
  selectDay(d)
}
function onCameraSelect(c: Camera) {
  showCameras.value = false
  selectCamera(c)
}

const canNextDay = computed(() => date.value < today.value)
const dayLabel = computed(() =>
  date.value === today.value
    ? t('playback.dayToday', { day: formatDayShort(date.value) })
    : formatDayShort(date.value),
)

// 手机上的一周日期；有录像的日期下面有一个点
const week = computed(() => {
  const has = new Set(calendarDays.value)
  return weekOf(date.value).map((d) => ({
    key: d,
    day: Number(d.slice(8)),
    has: has.has(d),
    future: d > today.value,
  }))
})
const weekdays = computed(() => t('playback.weekdays').split(','))

const speedOptions = computed(() => SPEEDS.map((s) => ({ value: s, label: `${s}×`, test: `speed-${s}` })))

// 右侧的移动片段列表：按时间排，录像中断的时段也列出来。正在播的那一段高亮
const MIN_GAP_MS = 60_000
const listItems = computed(() => {
  type Item =
    { kind: 'motion'; start: number; end: number; peak: number } | { kind: 'gap'; start: number; end: number }
  const items: Item[] = motion.value.map((m) => ({
    kind: 'motion',
    start: m.start,
    end: m.end,
    peak: m.peak ?? 0.2,
  }))
  const recs = recordings.value
  for (let i = 1; i < recs.length; i++) {
    const a = recs[i - 1]!.end
    const b = recs[i]!.start
    if (b - a >= MIN_GAP_MS) items.push({ kind: 'gap', start: a, end: b })
  }
  return items.sort((p, q) => p.start - q.start)
})
const playingMotion = computed(() => {
  const p = position.value
  if (p === undefined) return undefined
  return motion.value.find((m) => p >= m.start - MOTION_LEAD && p <= m.end)
})
const hm = (ms: number) => formatClock(ms, timeZone.value).slice(0, 5)
function dayRange(m: Range) {
  const start = Math.max(m.start, dayFrom.value)
  const end = Math.min(m.end, dayTo.value)
  return { from: hm(start), to: end >= dayTo.value ? '24:00' : hm(end), ms: end - start }
}
const motionOpacity = (peak: number) =>
  (0.45 + 0.55 * Math.min(1, Math.max(0, (peak - 0.01) / 0.29))).toFixed(2)
function playMotion(m: Range) {
  seek(Math.max(dayFrom.value, m.start - MOTION_LEAD))
}
const motionDetect = computed(() => camera.value?.motionEnabled !== false)

const playing = computed(() => state.value === 'playing' || state.value === 'waiting')
const status = (c: Camera) => {
  const s = cameraState(c)
  return { kind: s.kind, text: t(s.key) }
}

function cycleSpeed() {
  const i = (SPEEDS as readonly number[]).indexOf(speed.value)
  speed.value = SPEEDS[(i + 1) % SPEEDS.length]!
}

const subText = computed(() => {
  const m = playingMotion.value
  if (m) return t('playback.playingMotion', dayRange(m))
  return recordings.value.length ? recordedText.value : t('playback.noRecordingDay')
})
const motionCount = computed(() => {
  if (!motion.value.length) return ''
  const n = t('playback.motionCount', { n: motion.value.length })
  return date.value === today.value ? `${t('playback.today')} ${n}` : n
})

// 删除录像（管理员，docs/05 §2.4）。删除后重新加载时间轴和日历，并从当前位置重新开始播放：
// 正在播的录像被删了就接着播之后的录像，回放窗口里后面的文件被删了也不会播到一半出错
const session = useSessionStore()
const isAdmin = computed(() => session.user?.role === 'admin')
const showDelete = ref(false)
function onDeleted() {
  void loadTimeline()
  void loadCalendar()
  const p = position.value
  if (p !== undefined) void player.value?.reload(p)
}

// 正在播的片段在列表里保持可见
const motionList = ref<HTMLElement>()
watch(playingMotion, (m) => {
  if (!m) return
  motionList.value?.querySelector(`[data-start="${m.start}"]`)?.scrollIntoView?.({ block: 'nearest' })
})
</script>

<template>
  <!-- 手机端顶部栏：摄像头选择和日历 -->
  <PageHeader v-if="phone" :title="t('nav.playback')" compact>
    <template v-if="cams.cameras.length" #actions>
      <PopPanel v-model:show="showCameras" align="right">
        <template #trigger>
          <button
            type="button"
            class="ee-pill"
            :title="t('playback.camera')"
            data-test="camera-pill"
            @click="showCameras = !showCameras"
          >
            <AppIcon name="videocam" :size="16" class="lead-icon" />
            <span class="pill-name">{{ camera?.name ?? t('playback.camera') }}</span>
            <AppIcon name="expand_more" :size="16" class="ee-muted" />
          </button>
        </template>
        <div class="cam-list">
          <button
            v-for="c in cams.cameras"
            :key="c.id"
            type="button"
            class="crow"
            :class="{ active: c.id === cameraId }"
            :data-test="`pb-cam-${c.id}`"
            @click="onCameraSelect(c)"
          >
            <span class="th">
              <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
              <AppIcon v-else name="videocam_off" :size="16" />
            </span>
            <span class="crow-text">
              <span class="nm">{{ c.name }}</span>
              <span class="sub"><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }}</span>
            </span>
          </button>
        </div>
      </PopPanel>
      <PopPanel v-model:show="showCalendar" align="right">
        <template #trigger>
          <RoundIconButton
            icon="calendar_month"
            :label="t('playback.calendar')"
            data-test="day-title"
            :data-date="date"
            @click="showCalendar = !showCalendar"
          />
        </template>
        <RecordingCalendar
          v-model:month="month"
          class="calendar"
          :selected="date"
          :days="calendarDays"
          :today="today"
          :loading="calendarLoading"
          @select="onCalendarSelect"
        />
      </PopPanel>
      <RoundIconButton
        v-if="isAdmin && camera"
        icon="delete"
        :label="t('playback.delete.title')"
        data-test="delete-recordings"
        @click="showDelete = true"
      />
    </template>
  </PageHeader>

  <div v-if="loading" class="center-full"><NSpin /></div>
  <section v-else-if="loadError" class="center-full">
    <NEmpty :description="loadError">
      <template #extra>
        <NButton @click="loadCameras">{{ t('common.retry') }}</NButton>
      </template>
    </NEmpty>
  </section>
  <section v-else-if="cams.cameras.length === 0" class="center-full">
    <NEmpty :description="t('live.empty')" size="large" data-test="empty" />
  </section>

  <!-- 手机端回放内容 -->
  <div v-else-if="phone" class="ee-body phone-pb">
    <div class="week" data-test="week">
      <span v-for="w in weekdays" :key="w" class="wd">{{ w }}</span>
      <button
        v-for="d in week"
        :key="d.key"
        type="button"
        class="wday"
        :class="{ has: d.has, sel: d.key === date }"
        :disabled="d.future"
        :data-test="`week-${d.key}`"
        @click="selectDay(d.key)"
      >
        {{ d.day }}
      </button>
    </div>

    <div ref="stage" class="stage phone-stage" :class="{ fs: fullscreen }">
      <video
        ref="video"
        class="video"
        :muted="muted"
        playsinline
        disablepictureinpicture
        data-test="playback-video"
        @click="player?.toggle()"
      />
      <div v-if="statusText" class="overlay" :class="{ dim: state === 'waiting' || state === 'loading' }">
        <NSpin v-if="state === 'loading' || state === 'waiting'" size="small" />
        <span data-test="playback-status">{{ statusText }}</span>
      </div>
    </div>

    <div class="now-phone">
      <div class="clock" data-test="clock">{{ clock }}</div>
      <div class="ee-muted">{{ formatDayShort(date) }} · {{ subText }}</div>
    </div>

    <div class="ee-card tl-card">
      <div v-if="timelineError" class="tl-error">{{ timelineError }}</div>
      <PlaybackTimeline
        :from="dayFrom"
        :to="dayTo"
        :recordings="recordings"
        :motion="motion"
        :position="position"
        :time-zone="timeZone"
        :track-height="40"
        zoom-below
        @seek="seek"
      />
    </div>

    <div class="transport">
      <button type="button" class="side-btn" :disabled="!canPrev" data-test="prev-seg" @click="jump(-1)">
        <span class="circle"><AppIcon name="skip_previous" /></span>
        {{ t(hasMotion ? 'playback.prevMotion' : 'playback.prev') }}
      </button>
      <RoundIconButton
        class="play"
        variant="primary"
        :size="60"
        :icon-size="26"
        :icon="playing ? 'pause' : 'play_arrow'"
        :label="playing ? t('playback.pause') : t('playback.play')"
        :disabled="state === 'no_recording' || state === 'idle'"
        data-test="play"
        @click="player?.toggle()"
      />
      <button type="button" class="side-btn" :disabled="!canNext" data-test="next-seg" @click="jump(1)">
        <span class="circle"><AppIcon name="skip_next" /></span>
        {{ t(hasMotion ? 'playback.nextMotion' : 'playback.next') }}
      </button>
    </div>

    <div class="tools">
      <button type="button" class="ee-card tool" data-test="pb-speed" @click="cycleSpeed">
        <span class="badge"><AppIcon name="speed" :size="18" /></span>{{ t('playback.speed') }} {{ speed }}×
      </button>
      <button type="button" class="ee-card tool" data-test="pb-screenshot" @click="screenshot">
        <span class="badge"><AppIcon name="photo_camera" :size="18" /></span>{{ t('player.screenshot') }}
      </button>
      <button type="button" class="ee-card tool" data-test="pb-mute" @click="muted = !muted">
        <span class="badge"><AppIcon :name="muted ? 'volume_off' : 'volume_up'" :size="18" /></span
        >{{ muted ? t('player.unmute') : t('player.mute') }}
      </button>
      <button type="button" class="ee-card tool" @click="toggleFullscreen">
        <span class="badge"><AppIcon name="fullscreen" :size="18" /></span>{{ t('live.fullscreen') }}
      </button>
    </div>
  </div>

  <!-- 桌面端 NVR 回放工作台：上三区工作区 + 底部全宽时间轴与播控坞 -->
  <div v-else class="pb-studio">
    <div class="studio-main" :class="{ wide: wideStudio }">
      <!-- 左栏（宽屏常驻）：月历 + 摄像头切换列表 -->
      <aside v-if="wideStudio" class="ee-card rail-left">
        <div class="rail-cal">
          <div class="ee-section-label rail-title">{{ t('playback.dateSection') }}</div>
          <RecordingCalendar
            v-model:month="month"
            compact
            :selected="date"
            :days="calendarDays"
            :today="today"
            :loading="calendarLoading"
            @select="onCalendarSelect"
          />
        </div>
        <div class="rail-cams">
          <div class="ee-section-label rail-title">{{ t('playback.camerasSection') }}</div>
          <div class="rail-cam-list">
            <button
              v-for="c in cams.cameras"
              :key="c.id"
              type="button"
              class="crow"
              :class="{ active: c.id === cameraId }"
              :data-test="`pb-cam-${c.id}`"
              @click="onCameraSelect(c)"
            >
              <span class="th">
                <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
                <AppIcon v-else name="videocam_off" :size="16" />
              </span>
              <span class="crow-text">
                <span class="nm">{{ c.name }}</span>
                <span class="sub"><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }}</span>
              </span>
            </button>
          </div>
        </div>
      </aside>

      <!-- 中区：上下文日期栏 + 影院级自适应 16:9 画面 -->
      <div class="studio-center">
        <div class="ctx-bar">
          <!-- 中等桌面（无左栏）下用弹出面板选择摄像头 -->
          <PopPanel v-if="!wideStudio" v-model:show="showCameras" align="left">
            <template #trigger>
              <button
                type="button"
                class="ee-pill"
                :title="t('playback.camera')"
                data-test="camera-pill"
                @click="showCameras = !showCameras"
              >
                <AppIcon name="videocam" :size="16" class="lead-icon" />
                <span class="pill-name">{{ camera?.name ?? t('playback.camera') }}</span>
                <AppIcon name="expand_more" :size="16" class="ee-muted" />
              </button>
            </template>
            <div class="cam-list">
              <button
                v-for="c in cams.cameras"
                :key="c.id"
                type="button"
                class="crow"
                :class="{ active: c.id === cameraId }"
                :data-test="`pb-cam-${c.id}`"
                @click="onCameraSelect(c)"
              >
                <span class="th">
                  <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
                  <AppIcon v-else name="videocam_off" :size="16" />
                </span>
                <span class="crow-text">
                  <span class="nm">{{ c.name }}</span>
                  <span class="sub"><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }}</span>
                </span>
              </button>
            </div>
          </PopPanel>
          <div v-else class="ctx-cam">
            <AppIcon name="videocam" :size="17" class="lead-icon" />
            <span class="ctx-name">{{ camera?.name ?? t('playback.camera') }}</span>
            <span v-if="camera" class="ee-spill" :class="{ ok: status(camera).kind === 'recording' }">
              <span class="ee-dot" :class="status(camera).kind" />{{ status(camera).text }}
            </span>
          </div>

          <span class="ee-grow" />

          <RoundIconButton
            v-if="isAdmin && camera"
            icon="delete"
            :label="t('playback.delete.title')"
            :size="30"
            :icon-size="16"
            data-test="delete-recordings"
            @click="showDelete = true"
          />
          <div class="day-stepper">
            <RoundIconButton
              icon="chevron_left"
              :label="t('playback.prevDay')"
              :size="30"
              :icon-size="16"
              data-test="prev-day"
              @click="selectDay(addDays(date, -1))"
            />
            <PopPanel v-if="!wideStudio" v-model:show="showCalendar" align="right">
              <template #trigger>
                <button
                  type="button"
                  class="ee-pill"
                  data-test="day-title"
                  :data-date="date"
                  @click="showCalendar = !showCalendar"
                >
                  <AppIcon name="calendar_month" :size="15" class="lead-icon" />
                  {{ dayLabel }}
                  <AppIcon name="expand_more" :size="15" class="ee-muted" />
                </button>
              </template>
              <RecordingCalendar
                v-model:month="month"
                class="calendar"
                :selected="date"
                :days="calendarDays"
                :today="today"
                :loading="calendarLoading"
                @select="onCalendarSelect"
              />
            </PopPanel>
            <span v-else class="ee-pill day-readout" data-test="day-title" :data-date="date">
              <AppIcon name="calendar_month" :size="15" class="lead-icon" />{{ dayLabel }}
            </span>
            <RoundIconButton
              icon="chevron_right"
              :label="t('playback.nextDay')"
              :size="30"
              :icon-size="16"
              :disabled="!canNextDay"
              data-test="next-day"
              @click="selectDay(addDays(date, 1))"
            />
          </div>
        </div>

        <div class="stage-box">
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
            <div
              v-if="statusText"
              class="overlay"
              :class="{ dim: state === 'waiting' || state === 'loading' }"
            >
              <NSpin v-if="state === 'loading' || state === 'waiting'" size="small" />
              <span data-test="playback-status">{{ statusText }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- 右栏：当日移动片段与录像中断列表 -->
      <aside class="ee-card rail-right" data-test="motion-list">
        <div class="card-h">
          <span>{{ t('playback.motionList') }}</span>
          <small v-if="motionCount" class="mcount">{{ motionCount }}</small>
        </div>
        <div ref="motionList" class="mlist">
          <template v-for="m in listItems" :key="`${m.kind}-${m.start}`">
            <button
              v-if="m.kind === 'motion'"
              type="button"
              class="mrow"
              :class="{ on: playingMotion?.start === m.start }"
              :data-start="m.start"
              data-test="motion-row"
              @click="playMotion(m)"
            >
              <span class="bar" :style="{ opacity: motionOpacity(m.peak) }" />
              <span class="t">{{ dayRange(m).from }} – {{ dayRange(m).to }}</span>
              <span class="d">{{ formatDuration(dayRange(m).ms) }}</span>
            </button>
            <div v-else class="mgap" data-test="motion-gap">
              <AppIcon name="videocam_off" :size="14" />{{ t('playback.gap', dayRange(m)) }}
            </div>
          </template>
          <div v-if="!motion.length" class="mempty">
            {{ motionDetect ? t('playback.noMotion') : t('playback.motionNoDetect') }}
          </div>
        </div>
      </aside>
    </div>

    <!-- 底部全宽时间轴与播放控制坞 -->
    <section class="studio-dock">
      <div class="dock-top">
        <div class="dock-clock">
          <div class="clock" data-test="clock">{{ clock }}</div>
          <div class="dock-sub">
            <div class="day">{{ formatDayShort(date) }}</div>
            <div class="tl-sub ee-muted">{{ subText }}</div>
          </div>
        </div>

        <div class="dock-transport">
          <NButton size="small" :disabled="!canPrev" data-test="prev-seg" @click="jump(-1)">
            <template #icon><AppIcon name="skip_previous" :size="17" /></template>
            {{ t(hasMotion ? 'playback.prevMotion' : 'playback.prev') }}
          </NButton>
          <RoundIconButton
            variant="primary"
            :size="42"
            :icon-size="22"
            :icon="playing ? 'pause' : 'play_arrow'"
            :label="playing ? t('playback.pause') : t('playback.play')"
            :disabled="state === 'no_recording' || state === 'idle'"
            data-test="play"
            @click="player?.toggle()"
          />
          <NButton
            size="small"
            :disabled="!canNext"
            icon-placement="right"
            data-test="next-seg"
            @click="jump(1)"
          >
            <template #icon><AppIcon name="skip_next" :size="17" /></template>
            {{ t(hasMotion ? 'playback.nextMotion' : 'playback.next') }}
          </NButton>
        </div>

        <div class="dock-tools">
          <SegmentedControl v-model="speed" :options="speedOptions" :label="t('playback.speed')" />
          <RoundIconButton
            :icon="muted ? 'volume_off' : 'volume_up'"
            :label="muted ? t('player.unmute') : t('player.mute')"
            :active="!muted"
            :size="36"
            :icon-size="18"
            data-test="pb-mute"
            @click="muted = !muted"
          />
          <RoundIconButton
            icon="photo_camera"
            :label="t('player.screenshot')"
            :size="36"
            :icon-size="18"
            data-test="pb-screenshot"
            @click="screenshot"
          />
          <RoundIconButton
            :icon="fullscreen ? 'fullscreen_exit' : 'fullscreen'"
            :label="fullscreen ? t('live.exitFullscreen') : t('live.fullscreen')"
            :size="36"
            :icon-size="18"
            data-test="pb-fullscreen"
            @click="toggleFullscreen"
          />
        </div>
      </div>

      <div v-if="timelineError" class="tl-error">{{ timelineError }}</div>
      <PlaybackTimeline
        :from="dayFrom"
        :to="dayTo"
        :recordings="recordings"
        :motion="motion"
        :position="position"
        :time-zone="timeZone"
        :track-height="38"
        @seek="seek"
      />
    </section>
  </div>

  <RecordingDeleteDialog
    v-if="isAdmin && camera"
    v-model:show="showDelete"
    :camera-id="camera.id"
    :camera-name="camera.name"
    :from="dayFrom"
    :to="dayTo"
    :time-zone="timeZone"
    :position="position"
    :motion="motion"
    @deleted="onDeleted"
  />
</template>

<style scoped>
.center-full {
  flex: 1;
  min-height: 0;
  display: grid;
  place-items: center;
  padding: var(--ee-s6);
}
.lead-icon {
  color: var(--ee-primary-text);
}
.pill-name {
  max-width: 10em;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 桌面端 NVR 回放工作台：零整页滚动，底部全宽时间轴 */
.pb-studio {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.studio-main {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 288px;
  gap: 14px;
  padding: 14px 18px 12px;
}
.studio-main.wide {
  grid-template-columns: 274px minmax(0, 1fr) 288px;
}

/* 左栏：常驻日历 + 摄像头切换列表 */
.rail-left {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
}
.rail-cal {
  flex: none;
  padding: 12px 12px 10px;
  border-bottom: 1px solid var(--ee-line);
}
.rail-cams {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 10px 8px 8px;
}
.rail-title {
  padding: 0 4px 8px;
}
.rail-cam-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.cam-list {
  width: 280px;
  max-width: calc(100vw - 56px);
  max-height: 55vh;
  margin: calc(-1 * var(--ee-s1));
  overflow-y: auto;
}
.crow {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 6px;
  font: inherit;
  color: inherit;
  text-align: left;
  background: none;
  border: 1px solid transparent;
  border-radius: 10px;
  cursor: pointer;
}
.crow:hover {
  background: var(--ee-hover);
}
.crow.active {
  background: var(--ee-primary-soft);
  border-color: var(--ee-primary);
}
.th {
  flex: none;
  display: grid;
  place-items: center;
  width: 64px;
  aspect-ratio: 16 / 9;
  color: var(--ee-player-muted);
  background: var(--ee-stage);
  border-radius: 6px;
  overflow: hidden;
}
.th img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.crow-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.nm {
  font-size: 13px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sub {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-top: 2px;
  font-size: 11px;
  line-height: 15px;
  color: var(--ee-muted);
}
.calendar {
  width: 272px;
}

/* 中区：上下文工具条 + 影院级自适应视频舞台 */
.studio-center {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
  min-height: 0;
}
.ctx-bar {
  flex: none;
  display: flex;
  align-items: center;
  gap: 10px;
}
.ctx-cam {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.ctx-name {
  font-size: 16px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.day-stepper {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.day-readout {
  cursor: default;
}
.stage-box {
  flex: 1;
  min-height: 0;
  container-type: size;
  display: grid;
  place-items: center;
}
.stage {
  position: relative;
  width: min(100cqw, calc(100cqh * 16 / 9));
  aspect-ratio: 16 / 9;
  color: var(--ee-player-text);
  background: var(--ee-stage);
  border-radius: var(--ee-r-lg);
  overflow: hidden;
}
.phone-stage {
  width: 100%;
}
.stage.fs {
  width: 100%;
  max-width: none;
  border-radius: 0;
}
.video {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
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

/* 右栏：当日移动片段列表 */
.rail-right {
  display: flex;
  flex-direction: column;
  min-height: 0;
  padding: 0 8px 8px;
}
.card-h {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--ee-s2);
  padding: 13px 8px 9px;
  font-size: 14px;
  line-height: 20px;
  font-weight: 600;
  border-bottom: 1px solid var(--ee-line);
  margin-bottom: 6px;
}
.mcount {
  padding: 1px 8px;
  font-size: 11px;
  font-weight: 500;
  color: var(--ee-warning);
  background: var(--ee-warning-soft);
  border-radius: var(--ee-r-pill);
}
.mlist {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
.mrow {
  display: grid;
  grid-template-columns: 4px minmax(0, 1fr) auto;
  align-items: center;
  gap: 10px;
  width: 100%;
  height: 42px;
  padding: 0 10px 0 8px;
  font: inherit;
  color: inherit;
  text-align: left;
  background: none;
  border: 0;
  border-radius: 9px;
  cursor: pointer;
}
.mrow:hover {
  background: var(--ee-hover);
}
.mrow .bar {
  width: 4px;
  height: 20px;
  background: var(--ee-motion);
  border-radius: 2px;
}
.mrow .t {
  font: 500 13px / 18px var(--ee-mono);
}
.mrow .d {
  font-size: 12px;
  color: var(--ee-muted);
}
.mrow.on {
  background: var(--ee-primary-soft);
}
.mrow.on .t {
  font-weight: 600;
  color: var(--ee-primary-text);
}
.mgap {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 30px;
  padding: 0 10px 0 8px;
  font-size: 12px;
  color: var(--ee-muted);
}
.mempty {
  padding: 16px 8px;
  font-size: 13px;
  color: var(--ee-muted);
  text-align: center;
}

/* 底部全宽时间轴与播放控制坞 */
.studio-dock {
  flex: none;
  padding: 10px 20px 8px;
  background: var(--ee-surface);
  border-top: 1px solid var(--ee-line);
}
.dock-top {
  display: grid;
  grid-template-columns: minmax(220px, 1fr) auto minmax(220px, 1fr);
  align-items: center;
  gap: 12px;
  margin-bottom: 6px;
}
.dock-clock {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.clock {
  font: 600 24px / 28px var(--ee-mono);
  letter-spacing: -0.4px;
  white-space: nowrap;
}
.dock-sub {
  min-width: 0;
}
.day {
  font-size: 13px;
  font-weight: 500;
  line-height: 17px;
}
.tl-sub {
  font-size: 12px;
  line-height: 16px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dock-transport {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
}
.dock-tools {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}
.tl-error {
  margin-bottom: 4px;
  font-size: 12px;
  color: var(--ee-danger);
}

/* 窄桌面（860px 以下）：播控行自动换行 */
@media (max-width: 960px) {
  .studio-main {
    grid-template-columns: minmax(0, 1fr);
  }
  .rail-right {
    max-height: 180px;
  }
  .dock-top {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
  }
}

/* 手机端样式 */
.phone-pb {
  display: flex;
  flex-direction: column;
  gap: var(--ee-s3);
}
.week {
  display: grid;
  grid-template-columns: repeat(7, 1fr);
  row-gap: 6px;
  text-align: center;
}
.wd {
  font-size: 12px;
  color: var(--ee-muted);
}
.wday {
  position: relative;
  width: 36px;
  height: 36px;
  margin: 0 auto;
  padding: 0;
  font: inherit;
  font-size: 15px;
  font-weight: 500;
  color: var(--ee-text);
  background: none;
  border: 0;
  border-radius: 50%;
  cursor: pointer;
}
.wday:disabled {
  color: var(--ee-muted);
  opacity: 0.5;
  cursor: default;
}
.wday.sel {
  color: var(--ee-on-primary);
  background: var(--ee-primary);
}
.wday.has::after {
  content: '';
  position: absolute;
  bottom: -6px;
  left: 50%;
  width: 4px;
  height: 4px;
  margin-left: -2px;
  background: var(--ee-primary);
  border-radius: 50%;
}
.now-phone {
  text-align: center;
}
.now-phone .clock {
  font-size: 32px;
  line-height: 38px;
}
.now-phone .ee-muted {
  font-size: 13px;
}
.tl-card {
  padding: 10px 12px 12px;
}
.transport {
  display: flex;
  justify-content: center;
  align-items: flex-start;
  gap: 36px;
  margin-top: 2px;
}
.transport .play {
  margin-top: -6px;
}
.side-btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 0;
  font: inherit;
  font-size: 12px;
  color: var(--ee-muted);
  background: none;
  border: 0;
  cursor: pointer;
}
.side-btn .circle {
  display: grid;
  place-items: center;
  width: 46px;
  height: 46px;
  color: var(--ee-text);
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: 50%;
}
.side-btn:disabled {
  opacity: 0.45;
  cursor: default;
}
.tools {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--ee-s3);
}
.tool {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  font: inherit;
  font-weight: 500;
  color: var(--ee-text);
  text-align: left;
  cursor: pointer;
}
.badge {
  flex: none;
  display: grid;
  place-items: center;
  width: 34px;
  height: 34px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 9px;
}
</style>
