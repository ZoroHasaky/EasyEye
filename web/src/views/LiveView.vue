<script setup lang="ts">
import { NButton, NEmpty, NSpin, NSwitch, useMessage } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import CameraPlayer from '@/components/CameraPlayer.vue'
import PageHeader from '@/components/PageHeader.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import RoundIconButton from '@/components/ui/RoundIconButton.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import { hasSub, type Stream } from '@/player/caps'
import { useCamerasStore, type Camera } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { cameraState, describeStream, formatBitrate } from '@/utils/camera'
import { PHONE_QUERY, useMediaQuery } from '@/utils/media'
import { snapshotUrl } from '@/utils/snapshot'

// 实况工作台（重构布局）：
// - 桌面端：左侧可折叠房间与设备导航栏 + 右侧满屏监控墙；切入单画面时无缝复用左侧设备栏，右侧呈现大画幅播放器、一体化控制坞与双栏信息/开关卡。
// - 手机端：大画幅 16:9 截图卡片列表，点卡片进入单画面才开始拉流。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const message = useMessage()
const cams = useCamerasStore()
const session = useSessionStore()
const phone = useMediaQuery(PHONE_QUERY)
const compactDesktop = useMediaQuery('(max-width: 979px)')

const LAYOUTS = [1, 4, 9, 16] as const
type Layout = (typeof LAYOUTS)[number]
type GridLayout = Exclude<Layout, 1>
const LAYOUT_KEY = 'easyeye.live.layout'

function savedLayout(): GridLayout {
  const n = Number(localStorage.getItem(LAYOUT_KEY))
  return n === 9 || n === 16 ? n : 4
}

type Player = InstanceType<typeof CameraPlayer>

const loading = ref(!cams.loaded)
const loadError = ref('')
const layout = ref<GridLayout>(savedLayout())
const room = ref<number | 'all'>('all')
const page = ref(0)
const selectedId = ref<number>()
const stream = ref<Stream>('main')
const muted = ref(true)
const stage = ref<HTMLElement>()
const fullscreen = ref(false)
const single = ref<Player>()
const sidebarOpen = ref(true)
const tiles: Record<number, Player | null> = {}

const isAdmin = computed(() => session.user?.role === 'admin')
const showSidebar = computed(() => !phone.value && !compactDesktop.value && sidebarOpen.value)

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
onMounted(load)

// 宫格中只显示启用的摄像头；停用的在左侧设备列表中灰显
const enabledCams = computed(() => cams.cameras.filter((c) => c.enabled))
const roomsInUse = computed(() => cams.rooms.filter((r) => enabledCams.value.some((c) => c.roomId === r.id)))
const roomCount = (id: number) => enabledCams.value.filter((c) => c.roomId === id).length
const gridCams = computed(() =>
  room.value === 'all' ? enabledCams.value : enabledCams.value.filter((c) => c.roomId === room.value),
)
const pages = computed(() => Math.max(1, Math.ceil(gridCams.value.length / layout.value)))
const pageCams = computed(() =>
  gridCams.value.slice(page.value * layout.value, (page.value + 1) * layout.value),
)
// 最后一页不满时，管理员看到一个“添加摄像头”的格子
const showAddTile = computed(
  () => isAdmin.value && page.value === pages.value - 1 && pageCams.value.length < layout.value,
)
// 宫格的行数：放不满时按实际的格子数算，画面才不会被压小
const gridCols = computed(() => Math.sqrt(layout.value))
const gridRows = computed(() => {
  const n = pageCams.value.length + (showAddTile.value ? 1 : 0)
  return Math.max(1, Math.min(gridCols.value, Math.ceil(n / gridCols.value)))
})
const onlinePct = computed(() =>
  cams.cameras.length ? Math.round((cams.onlineCount / cams.cameras.length) * 100) : 0,
)
const activeRoomTitle = computed(() =>
  room.value === 'all' ? t('live.roomAllTitle') : (cams.roomName(room.value) ?? t('live.roomAllTitle')),
)

watch(room, () => (page.value = 0))
watch(pages, (n) => {
  if (page.value >= n) page.value = n - 1
})

const current = computed(() => (selectedId.value === undefined ? undefined : cams.byId(selectedId.value)))

// 地址中的 ?camera= 与单画面同步
watch(
  () => route.query.camera,
  (q) => {
    const id = Number(q)
    if (Number.isInteger(id) && id > 0) {
      if (selectedId.value !== id) {
        selectedId.value = id
        stream.value = 'main'
        muted.value = true
      }
    } else {
      selectedId.value = undefined
    }
  },
  { immediate: true },
)

function open(c: Camera) {
  if (!c.enabled) return
  void router.replace({ query: { ...route.query, camera: String(c.id) } })
}

function back() {
  const q = { ...route.query }
  delete q.camera
  void router.replace({ query: q })
}

// 布局选 1 就是单画面：打开当前这一页的第一台；在单画面选别的布局回到宫格
function setLayout(n: Layout) {
  if (n === 1) {
    const c = current.value ?? pageCams.value[0] ?? gridCams.value[0]
    if (c) open(c)
    return
  }
  layout.value = n
  localStorage.setItem(LAYOUT_KEY, String(n))
  page.value = 0
  if (current.value) back()
}
const layoutValue = computed<Layout>(() => (current.value ? 1 : layout.value))
const layoutOptions = computed(() =>
  LAYOUTS.map((n) => ({
    value: n,
    title: n === 1 ? t('live.single') : t('live.layout', { n }),
    test: `layout-${n}`,
  })),
)

function setRoom(r: number | 'all') {
  room.value = r
  if (current.value) back()
}

// 子码流不转换音频，单画面用流畅画质时 AAC 音频的摄像头没有声音（docs/05 §1.1）
const subNoAudio = computed(
  () => stream.value === 'sub' && current.value?.streamInfo.main?.audio?.codec === 'AAC',
)
const streamOptions = computed(() => [
  { value: 'main' as Stream, label: t('player.main'), test: 'stream-main' },
  { value: 'sub' as Stream, label: t('player.sub'), test: 'stream-sub' },
])

async function screenshot(p: Player | null | undefined) {
  if (await p?.screenshot()) message.success(t('player.screenshotSaved'))
}

function playback(c: Camera) {
  void router.push({ name: 'playback', params: { cameraId: String(c.id) } })
}

// 全屏（Fullscreen API）。iPhone 的 Safari 不支持元素全屏，改用视频自带的全屏。
function onFullscreenChange() {
  fullscreen.value = !!document.fullscreenElement
}
async function toggleFullscreen() {
  if (document.fullscreenElement) {
    await document.exitFullscreen().catch(() => undefined)
    return
  }
  const target = stage.value
  if (target?.requestFullscreen) {
    await target.requestFullscreen().catch(() => undefined)
    return
  }
  const v = target?.querySelector('video') as
    (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null
  v?.webkitEnterFullscreen?.()
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && current.value && !document.fullscreenElement) back()
}

onMounted(() => {
  document.addEventListener('fullscreenchange', onFullscreenChange)
  document.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  document.removeEventListener('keydown', onKey)
})

// 单画面下面的摄像头信息
const playingVia = computed(() => {
  const m = single.value?.method
  if (!m || single.value?.state !== 'playing') return undefined
  const network = t(session.info?.connection.external ? 'server.external' : 'server.lan')
  return t('live.viaValue', { method: m === 'webrtc' ? 'WebRTC' : 'LL-HLS', network })
})
const level = (s: number) =>
  t(s <= 3 ? 'cameras.form.low' : s >= 8 ? 'cameras.form.high' : 'cameras.form.medium')
const motionText = (c: Camera) => {
  if (!c.motionEnabled) return t('live.motionOff')
  const lv = level(c.motionSensitivity)
  return c.motionMasks.length
    ? t('live.motionMasks', { level: lv, n: c.motionMasks.length })
    : t('live.motionOn', { level: lv })
}

// 管理员在单画面下面直接开关录像和移动侦测
const busy = ref(false)
async function patch(c: Camera, body: { recordEnabled?: boolean; motionEnabled?: boolean }) {
  busy.value = true
  try {
    const { error } = await api.PATCH('/cameras/{id}', { params: { path: { id: c.id } }, body })
    if (error) throw toApiError(error)
    await cams.load()
  } catch (e) {
    message.error(errorMessage(toApiError(e), t, te))
  } finally {
    busy.value = false
  }
}

const status = (c: Camera) => {
  const s = cameraState(c)
  return { kind: s.kind, text: t(s.key) }
}
const roomName = (c: Camera) => cams.roomName(c.roomId) ?? t('live.noRoom')
</script>

<template>
  <!-- 手机端专用顶部标题栏 -->
  <PageHeader v-if="phone" :title="t('nav.live')">
    <div v-if="!current && roomsInUse.length" class="ee-fpills rooms" :aria-label="t('live.rooms')">
      <button
        type="button"
        class="ee-fpill"
        :class="{ on: room === 'all' }"
        data-test="room-all"
        @click="setRoom('all')"
      >
        {{ t('live.all') }} <i>{{ enabledCams.length }}</i>
      </button>
      <button
        v-for="r in roomsInUse"
        :key="r.id"
        type="button"
        class="ee-fpill"
        :class="{ on: room === r.id }"
        :data-test="`room-${r.id}`"
        @click="setRoom(r.id)"
      >
        {{ r.name }} <i>{{ roomCount(r.id) }}</i>
      </button>
    </div>
  </PageHeader>

  <div v-if="loading" class="center-full"><NSpin /></div>
  <section v-else-if="loadError" class="center-full">
    <NEmpty :description="loadError" data-test="load-error">
      <template #extra>
        <NButton @click="load">{{ t('common.retry') }}</NButton>
      </template>
    </NEmpty>
  </section>
  <section v-else-if="cams.cameras.length === 0" class="center-full">
    <NEmpty :description="t('live.empty')" size="large" data-test="empty">
      <template #extra>
        <div class="ee-muted">{{ isAdmin ? t('live.emptyHelp') : t('live.emptyMember') }}</div>
        <RouterLink v-if="isAdmin" :to="{ name: 'cameras', query: { add: '1' } }">
          <NButton type="primary" class="add-first">{{ t('live.addCamera') }}</NButton>
        </RouterLink>
      </template>
    </NEmpty>
  </section>

  <!-- 手机端主内容：截图卡片或单画面 -->
  <div v-else-if="phone" class="ee-body phone-body">
    <div v-if="current" class="single-col">
      <div class="phone-single-head">
        <RoundIconButton
          icon="arrow_back"
          :label="t('live.back')"
          variant="plain"
          :size="34"
          data-test="back"
          @click="back"
        />
        <h2>{{ current.name }}</h2>
        <span class="ee-spill" :class="{ ok: status(current).kind === 'recording' }">
          <span class="ee-dot" :class="status(current).kind" />{{ status(current).text }}
        </span>
      </div>

      <div ref="stage" class="single-stage" :class="{ fs: fullscreen }">
        <CameraPlayer
          :key="current.id"
          ref="single"
          :camera="current"
          :stream="stream"
          :muted="muted"
          bare
          data-test="single"
          @dblclick="toggleFullscreen()"
        />
      </div>

      <div class="ee-card dock">
        <div class="dock-tools">
          <RoundIconButton
            :icon="muted ? 'volume_off' : 'volume_up'"
            :label="muted ? t('player.unmute') : t('player.mute')"
            :active="!muted"
            :size="38"
            :icon-size="19"
            data-test="mute"
            @click="muted = !muted"
          />
          <RoundIconButton
            icon="photo_camera"
            :label="t('player.screenshot')"
            :size="38"
            :icon-size="19"
            data-test="screenshot"
            @click="screenshot(single)"
          />
          <SegmentedControl v-if="hasSub(current)" v-model="stream" :options="streamOptions" />
          <span class="ee-grow" />
          <NButton size="small" data-test="to-playback" @click="playback(current)">
            <template #icon><AppIcon name="history" :size="16" /></template>
            {{ t('live.playback') }}
          </NButton>
          <RoundIconButton
            :icon="fullscreen ? 'fullscreen_exit' : 'fullscreen'"
            :label="fullscreen ? t('live.exitFullscreen') : t('live.fullscreen')"
            :size="38"
            :icon-size="19"
            data-test="fullscreen"
            @click="toggleFullscreen()"
          />
        </div>
        <div v-if="subNoAudio" class="ee-muted hint" data-test="sub-no-audio">
          {{ t('player.subNoAudio') }}
        </div>
      </div>

      <div class="detail-cards">
        <div class="ee-card info-card" data-test="camera-info">
          <div class="card-h">{{ t('live.info') }}</div>
          <div class="metrics-grid">
            <div class="metric">
              <span class="mk">{{ t('live.mainStream') }}</span>
              <span class="mv">{{ describeStream(current.streamInfo.main) ?? t('system.unknown') }}</span>
            </div>
            <div class="metric">
              <span class="mk">{{ t('live.subStream') }}</span>
              <span class="mv">{{
                hasSub(current)
                  ? (describeStream(current.streamInfo.sub) ?? t('system.unknown'))
                  : t('live.noSub')
              }}</span>
            </div>
            <div class="metric">
              <span class="mk">{{ t('live.bitrate') }}</span>
              <span class="mv ee-mono">{{
                current.status?.online && current.status.bitrateKbps
                  ? formatBitrate(current.status.bitrateKbps)
                  : t('system.unknown')
              }}</span>
            </div>
            <div class="metric">
              <span class="mk">{{ t('live.via') }}</span>
              <span class="mv">{{ playingVia ?? t('system.unknown') }}</span>
            </div>
          </div>
        </div>
        <div v-if="isAdmin" class="ee-card info-card" data-test="camera-settings">
          <div class="card-h">
            {{ t('live.settings') }}
            <span class="ee-grow" />
            <RouterLink :to="{ name: 'cameras' }" class="ee-link more">{{
              t('live.moreSettings')
            }}</RouterLink>
          </div>
          <div class="srow">
            <span class="sbadge"><AppIcon name="videocam" :size="18" /></span>
            <div class="ee-grow">
              <div class="st">{{ t('live.record') }}</div>
              <div class="sd">
                {{
                  current.recordEnabled
                    ? t('live.recordOn', { days: current.retentionDays })
                    : t('live.recordOff')
                }}
              </div>
            </div>
            <NSwitch
              :value="current.recordEnabled"
              :loading="busy"
              data-test="single-record"
              @update:value="(v: boolean) => patch(current!, { recordEnabled: v })"
            />
          </div>
          <div class="srow">
            <span class="sbadge"><AppIcon name="sensors" :size="18" /></span>
            <div class="ee-grow">
              <div class="st">{{ t('live.motion') }}</div>
              <div class="sd">{{ motionText(current) }}</div>
            </div>
            <NSwitch
              :value="current.motionEnabled"
              :loading="busy"
              data-test="single-motion"
              @update:value="(v: boolean) => patch(current!, { motionEnabled: v })"
            />
          </div>
        </div>
      </div>

      <div class="ee-card switcher-card">
        <div class="card-h">{{ t('live.switchCamera') }}</div>
        <div class="roster-list">
          <button
            v-for="c in cams.cameras"
            :key="c.id"
            type="button"
            class="crow"
            :class="{ on: c.id === current.id, disabled: !c.enabled }"
            :disabled="!c.enabled"
            :data-test="`side-${c.id}`"
            @click="open(c)"
          >
            <span class="th">
              <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
              <AppIcon v-else name="videocam_off" :size="18" />
            </span>
            <span class="crow-text">
              <span class="nm">{{ c.name }}</span>
              <span class="sub"
                ><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }} · {{ roomName(c) }}</span
              >
            </span>
          </button>
        </div>
      </div>
    </div>

    <!-- 手机：大画幅 16:9 截图卡片列表，点卡片才进入播放 -->
    <div v-else class="phone-cards">
      <article
        v-for="c in gridCams"
        :key="c.id"
        class="pcard"
        role="button"
        tabindex="0"
        :data-test="`card-${c.id}`"
        @click="open(c)"
        @keydown.enter="open(c)"
      >
        <div class="pcard-thumb">
          <img v-if="c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
          <AppIcon v-else name="videocam_off" :size="26" />
          <span class="opill"><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }}</span>
          <span v-if="c.status?.online" class="play-chip"
            ><AppIcon name="play_arrow" :size="14" />{{ t('live.live') }}</span
          >
        </div>
        <div class="pcard-foot">
          <div class="pcard-meta">
            <span class="nm">{{ c.name }}</span>
            <span class="proom"><AppIcon name="meeting_room" :size="13" />{{ roomName(c) }}</span>
          </div>
          <RoundIconButton
            icon="history"
            :label="t('live.playback')"
            variant="plain"
            :size="34"
            :icon-size="18"
            @click.stop="playback(c)"
          />
        </div>
      </article>
    </div>
  </div>

  <!-- 桌面端主工作台：左侧可折叠房间/设备栏 + 右侧监控墙或单画面舞台 -->
  <div v-else class="live-workspace" :class="{ collapsed: !showSidebar }">
    <aside v-if="showSidebar" class="live-sidebar">
      <div class="side-status">
        <div class="status-line">
          <span class="ee-section-label">{{ t('live.cameras') }}</span>
          <span class="status-count ee-tabular" data-test="online-count">
            {{ t('live.onlineCount', { online: cams.onlineCount, total: cams.cameras.length }) }}
          </span>
        </div>
        <div class="status-bar"><span :style="{ width: `${onlinePct}%` }" /></div>
      </div>

      <div v-if="roomsInUse.length" class="side-section">
        <div class="ee-section-label sec-title">{{ t('live.rooms') }}</div>
        <div class="room-list" :aria-label="t('live.rooms')">
          <button
            type="button"
            class="room-btn"
            :class="{ on: room === 'all' && !current }"
            data-test="room-all"
            @click="setRoom('all')"
          >
            {{ t('live.all') }} <i>{{ enabledCams.length }}</i>
          </button>
          <button
            v-for="r in roomsInUse"
            :key="r.id"
            type="button"
            class="room-btn"
            :class="{ on: room === r.id && !current }"
            :data-test="`room-${r.id}`"
            @click="setRoom(r.id)"
          >
            {{ r.name }} <i>{{ roomCount(r.id) }}</i>
          </button>
        </div>
      </div>

      <div class="side-section side-roster">
        <div class="ee-section-label sec-title">{{ t('live.quickList') }}</div>
        <div class="roster-list">
          <button
            v-for="c in cams.cameras"
            :key="c.id"
            type="button"
            class="crow"
            :class="{ on: c.id === current?.id, disabled: !c.enabled }"
            :disabled="!c.enabled"
            :data-test="`side-${c.id}`"
            @click="open(c)"
          >
            <span class="th">
              <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
              <AppIcon v-else name="videocam_off" :size="16" />
            </span>
            <span class="crow-text">
              <span class="nm">{{ c.name }}</span>
              <span class="sub"
                ><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }} · {{ roomName(c) }}</span
              >
            </span>
          </button>
        </div>
      </div>

      <div v-if="isAdmin" class="side-foot">
        <RouterLink :to="{ name: 'cameras', query: { add: '1' } }" class="side-add">
          <AppIcon name="add" :size="17" />
          <span>{{ t('live.addCamera') }}</span>
        </RouterLink>
      </div>
    </aside>

    <section class="live-stage-wrap">
      <!-- 舞台顶部紧凑工具条 -->
      <header class="stage-bar">
        <div class="bar-left">
          <RoundIconButton
            v-if="!compactDesktop"
            icon="view_agenda"
            :label="t('live.toggleSidebar')"
            variant="plain"
            :size="32"
            :icon-size="16"
            :active="sidebarOpen"
            @click="sidebarOpen = !sidebarOpen"
          />
          <template v-if="current">
            <RoundIconButton
              icon="arrow_back"
              :label="t('live.back')"
              variant="outline"
              :size="32"
              :icon-size="17"
              data-test="back"
              @click="back"
            />
            <h2 class="stage-title">{{ current.name }}</h2>
            <span class="ee-spill" :class="{ ok: status(current).kind === 'recording' }">
              <span class="ee-dot" :class="status(current).kind" />{{ status(current).text }}
            </span>
            <span class="room-tag">{{ roomName(current) }}</span>
          </template>
          <template v-else>
            <h2 class="stage-title">{{ activeRoomTitle }}</h2>
            <div
              v-if="!showSidebar && roomsInUse.length"
              class="ee-fpills rooms"
              :aria-label="t('live.rooms')"
            >
              <button
                type="button"
                class="ee-fpill"
                :class="{ on: room === 'all' }"
                data-test="room-all"
                @click="setRoom('all')"
              >
                {{ t('live.all') }} <i>{{ enabledCams.length }}</i>
              </button>
              <button
                v-for="r in roomsInUse"
                :key="r.id"
                type="button"
                class="ee-fpill"
                :class="{ on: room === r.id }"
                :data-test="`room-${r.id}`"
                @click="setRoom(r.id)"
              >
                {{ r.name }} <i>{{ roomCount(r.id) }}</i>
              </button>
            </div>
          </template>
        </div>

        <div class="bar-right">
          <span v-if="!showSidebar" class="ee-muted bar-count ee-tabular" data-test="online-count">
            {{ t('live.onlineCount', { online: cams.onlineCount, total: cams.cameras.length }) }}
          </span>
          <div v-if="!current && pages > 1" class="bar-pager">
            <RoundIconButton
              icon="chevron_left"
              :label="t('live.prevPage')"
              :size="30"
              :icon-size="16"
              :disabled="page === 0"
              @click="page--"
            />
            <span class="ee-muted ee-tabular">{{ t('live.page', { page: page + 1, pages }) }}</span>
            <RoundIconButton
              icon="chevron_right"
              :label="t('live.nextPage')"
              :size="30"
              :icon-size="16"
              :disabled="page >= pages - 1"
              @click="page++"
            />
          </div>
          <SegmentedControl
            :options="layoutOptions"
            :model-value="layoutValue"
            :label="t('live.layouts')"
            @update:model-value="setLayout"
          >
            <template #default="{ option }">
              <span class="lay" :style="{ '--n': Math.sqrt(option.value) }">
                <i v-for="i in option.value" :key="i" />
              </span>
            </template>
          </SegmentedControl>
          <RoundIconButton
            v-if="!current"
            :icon="fullscreen ? 'fullscreen_exit' : 'fullscreen'"
            :label="fullscreen ? t('live.exitFullscreen') : t('live.fullscreen')"
            :size="34"
            data-test="grid-fullscreen"
            @click="toggleFullscreen()"
          />
        </div>
      </header>

      <!-- 桌面单画面模式 -->
      <div v-if="current" class="single-scroll">
        <div class="single-inner">
          <div ref="stage" class="single-stage" :class="{ fs: fullscreen }">
            <CameraPlayer
              :key="current.id"
              ref="single"
              :camera="current"
              :stream="stream"
              :muted="muted"
              bare
              data-test="single"
              @dblclick="toggleFullscreen()"
            />
          </div>

          <!-- 画面下方一体化控制坞 -->
          <div class="ee-card dock">
            <div class="dock-tools">
              <span
                v-if="describeStream(current.streamInfo[stream] ?? current.streamInfo.main)"
                class="spec-chip ee-mono"
              >
                {{ describeStream(current.streamInfo[stream] ?? current.streamInfo.main) }}
              </span>
              <span v-if="playingVia" class="via-chip">
                <AppIcon name="sensors" :size="15" />{{ playingVia }}
              </span>
              <span v-if="subNoAudio" class="ee-muted hint" data-test="sub-no-audio">{{
                t('player.subNoAudio')
              }}</span>
              <span class="ee-grow" />
              <RoundIconButton
                :icon="muted ? 'volume_off' : 'volume_up'"
                :label="muted ? t('player.unmute') : t('player.mute')"
                :active="!muted"
                :size="38"
                :icon-size="19"
                data-test="mute"
                @click="muted = !muted"
              />
              <RoundIconButton
                icon="photo_camera"
                :label="t('player.screenshot')"
                :size="38"
                :icon-size="19"
                data-test="screenshot"
                @click="screenshot(single)"
              />
              <SegmentedControl v-if="hasSub(current)" v-model="stream" :options="streamOptions" />
              <NButton class="pb-btn" data-test="to-playback" @click="playback(current)">
                <template #icon><AppIcon name="history" :size="18" /></template>
                {{ t('live.playback') }}
              </NButton>
              <RoundIconButton
                :icon="fullscreen ? 'fullscreen_exit' : 'fullscreen'"
                :label="fullscreen ? t('live.exitFullscreen') : t('live.fullscreen')"
                :size="38"
                :icon-size="19"
                data-test="fullscreen"
                @click="toggleFullscreen()"
              />
            </div>
          </div>

          <div class="detail-cards">
            <div class="ee-card info-card" data-test="camera-info">
              <div class="card-h">{{ t('live.info') }}</div>
              <div class="metrics-grid">
                <div class="metric">
                  <span class="mk">{{ t('live.mainStream') }}</span>
                  <span class="mv">{{ describeStream(current.streamInfo.main) ?? t('system.unknown') }}</span>
                </div>
                <div class="metric">
                  <span class="mk">{{ t('live.subStream') }}</span>
                  <span class="mv">{{
                    hasSub(current)
                      ? (describeStream(current.streamInfo.sub) ?? t('system.unknown'))
                      : t('live.noSub')
                  }}</span>
                </div>
                <div class="metric">
                  <span class="mk">{{ t('live.bitrate') }}</span>
                  <span class="mv ee-mono">{{
                    current.status?.online && current.status.bitrateKbps
                      ? formatBitrate(current.status.bitrateKbps)
                      : t('system.unknown')
                  }}</span>
                </div>
                <div class="metric">
                  <span class="mk">{{ t('live.via') }}</span>
                  <span class="mv">{{ playingVia ?? t('system.unknown') }}</span>
                </div>
              </div>
            </div>

            <div v-if="isAdmin" class="ee-card info-card" data-test="camera-settings">
              <div class="card-h">
                {{ t('live.settings') }}
                <span class="ee-grow" />
                <RouterLink :to="{ name: 'cameras' }" class="ee-link more">{{
                  t('live.moreSettings')
                }}</RouterLink>
              </div>
              <div class="srow">
                <span class="sbadge"><AppIcon name="videocam" :size="18" /></span>
                <div class="ee-grow">
                  <div class="st">{{ t('live.record') }}</div>
                  <div class="sd">
                    {{
                      current.recordEnabled
                        ? t('live.recordOn', { days: current.retentionDays })
                        : t('live.recordOff')
                    }}
                  </div>
                </div>
                <NSwitch
                  :value="current.recordEnabled"
                  :loading="busy"
                  data-test="single-record"
                  @update:value="(v: boolean) => patch(current!, { recordEnabled: v })"
                />
              </div>
              <div class="srow">
                <span class="sbadge"><AppIcon name="sensors" :size="18" /></span>
                <div class="ee-grow">
                  <div class="st">{{ t('live.motion') }}</div>
                  <div class="sd">{{ motionText(current) }}</div>
                </div>
                <NSwitch
                  :value="current.motionEnabled"
                  :loading="busy"
                  data-test="single-motion"
                  @update:value="(v: boolean) => patch(current!, { motionEnabled: v })"
                />
              </div>
            </div>
          </div>

          <!-- 窄桌面侧边栏隐藏时，在底部保留设备切换卡 -->
          <div v-if="!showSidebar" class="ee-card switcher-card">
            <div class="card-h">{{ t('live.switchCamera') }}</div>
            <div class="roster-grid">
              <button
                v-for="c in cams.cameras"
                :key="c.id"
                type="button"
                class="crow"
                :class="{ on: c.id === current.id, disabled: !c.enabled }"
                :disabled="!c.enabled"
                :data-test="`side-${c.id}`"
                @click="open(c)"
              >
                <span class="th">
                  <img v-if="c.enabled && c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
                  <AppIcon v-else name="videocam_off" :size="16" />
                </span>
                <span class="crow-text">
                  <span class="nm">{{ c.name }}</span>
                  <span class="sub"
                    ><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }} ·
                    {{ roomName(c) }}</span
                  >
                </span>
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- 桌面宫格监控墙 -->
      <div v-else ref="stage" class="wall-stage" :class="{ fs: fullscreen }">
        <div class="wall-box">
          <div class="wall" :style="{ '--cols': gridCols, '--rows': gridRows }">
            <CameraPlayer
              v-for="c in pageCams"
              :key="c.id"
              :ref="(el) => (tiles[c.id] = el as Player | null)"
              :camera="c"
              stream="sub"
              grid
              :data-test="`tile-${c.id}`"
              @dblclick="open(c)"
            >
              <template #controls>
                <RoundIconButton
                  icon="photo_camera"
                  :label="t('player.screenshot')"
                  variant="overlay"
                  :size="32"
                  class="wide-only"
                  @click="screenshot(tiles[c.id])"
                />
                <RoundIconButton
                  icon="history"
                  :label="t('player.playback')"
                  variant="overlay"
                  :size="32"
                  class="wide-only"
                  @click="playback(c)"
                />
                <RoundIconButton
                  icon="open_in_full"
                  :label="t('player.enlarge')"
                  variant="overlay"
                  :size="32"
                  :data-test="`enlarge-${c.id}`"
                  @click="open(c)"
                />
              </template>
            </CameraPlayer>
            <RouterLink v-if="showAddTile" :to="{ name: 'cameras', query: { add: '1' } }" class="add-tile">
              <span class="add-icon"><AppIcon name="add" :size="22" /></span>
              <span>{{ t('live.addCamera') }}</span>
            </RouterLink>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.center-full {
  flex: 1;
  min-height: 0;
  display: grid;
  place-items: center;
  padding: var(--ee-s6);
}
.add-first {
  margin-top: 16px;
}

/* 桌面端双区工作台 */
.live-workspace {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 264px minmax(0, 1fr);
}
.live-workspace.collapsed {
  grid-template-columns: minmax(0, 1fr);
}
.live-sidebar {
  display: flex;
  flex-direction: column;
  min-height: 0;
  background: var(--ee-surface);
  border-right: 1px solid var(--ee-line);
}
.side-status {
  flex: none;
  padding: 14px 16px 12px;
  border-bottom: 1px solid var(--ee-line);
}
.status-line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}
.status-count {
  font-size: 12px;
  font-weight: 600;
  color: var(--ee-text);
}
.status-bar {
  height: 5px;
  background: var(--ee-field);
  border-radius: var(--ee-r-pill);
  overflow: hidden;
}
.status-bar span {
  display: block;
  height: 100%;
  background: var(--ee-st-online);
  border-radius: inherit;
  transition: width 0.25s ease;
}
.side-section {
  flex: none;
  padding: 12px 10px 4px;
}
.side-roster {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding-bottom: 10px;
}
.sec-title {
  padding: 0 8px 6px;
}
.room-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.room-btn {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  height: 34px;
  padding: 0 10px;
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  color: var(--ee-muted);
  text-align: left;
  background: none;
  border: 0;
  border-radius: 9px;
  cursor: pointer;
  transition:
    background-color 0.15s ease,
    color 0.15s ease;
}
.room-btn:hover {
  color: var(--ee-text);
  background: var(--ee-hover);
}
.room-btn.on {
  font-weight: 600;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
}
.room-btn i {
  font-style: normal;
  font-size: 12px;
  padding: 1px 7px;
  color: var(--ee-muted);
  background: var(--ee-field);
  border-radius: var(--ee-r-pill);
}
.room-btn.on i {
  color: var(--ee-primary-text);
  background: var(--ee-surface);
}
.roster-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.roster-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 6px;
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
  transition:
    background-color 0.15s ease,
    border-color 0.15s ease;
}
.crow:hover {
  background: var(--ee-hover);
}
.crow.on {
  background: var(--ee-primary-soft);
  border-color: var(--ee-primary);
}
.crow.disabled {
  opacity: 0.52;
  cursor: default;
}
.th {
  flex: none;
  display: grid;
  place-items: center;
  width: 66px;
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
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.side-foot {
  flex: none;
  padding: 10px 12px 12px;
  border-top: 1px solid var(--ee-line);
}
.side-add {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 36px;
  font-size: 13px;
  font-weight: 500;
  color: var(--ee-primary-text);
  text-decoration: none;
  background: var(--ee-primary-soft);
  border-radius: 10px;
}
.side-add:hover {
  opacity: 0.9;
}

/* 右侧监控舞台与工具栏 */
.live-stage-wrap {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}
.stage-bar {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--ee-s3);
  min-height: 52px;
  padding: 8px var(--ee-s5);
}
.bar-left,
.bar-right {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.stage-title {
  margin: 0;
  font-size: 17px;
  line-height: 24px;
  font-weight: 600;
  white-space: nowrap;
}
.room-tag {
  padding: 3px 9px;
  font-size: 12px;
  color: var(--ee-muted);
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-pill);
}
.bar-count {
  font-size: 13px;
  white-space: nowrap;
}
.bar-pager {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.rooms {
  overflow-x: auto;
  scrollbar-width: none;
}
/* 宫格布局的小图 */
.lay {
  display: grid;
  grid-template-columns: repeat(var(--n), 1fr);
  gap: 1.5px;
  width: 15px;
  height: 15px;
}
.lay i {
  background: currentcolor;
  border-radius: 1.5px;
}

/* 宫格铺满主体区域 */
.wall-stage {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 0 var(--ee-s5) var(--ee-s5);
}
.wall-box {
  flex: 1;
  min-height: 0;
  container-type: size;
}
.wall {
  --gap: 12px;
  height: 100%;
  display: grid;
  align-content: start;
  justify-content: center;
  gap: var(--gap);
  grid-template-columns: repeat(
    var(--cols),
    min(
      (100cqw - (var(--cols) - 1) * var(--gap)) / var(--cols),
      (100cqh - (var(--rows) - 1) * var(--gap)) / var(--rows) * 16 / 9
    )
  );
}
.wall-stage.fs {
  padding: 12px;
  background: var(--ee-player-canvas);
}
.wall-stage.fs .wall {
  align-content: center;
}
.add-tile {
  aspect-ratio: 16 / 9;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 500;
  color: var(--ee-muted);
  text-decoration: none;
  background: var(--ee-surface);
  border: 1.5px dashed var(--ee-line-strong);
  border-radius: 14px;
  transition:
    border-color 0.15s ease,
    color 0.15s ease,
    background-color 0.15s ease;
}
.add-tile:hover {
  color: var(--ee-primary-text);
  border-color: var(--ee-primary);
  background: var(--ee-primary-soft);
}
.add-icon {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  background: var(--ee-field);
  border-radius: 50%;
}
.add-tile:hover .add-icon {
  background: var(--ee-surface);
}

/* 单画面舞台与控制坞 */
.single-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 0 var(--ee-s5) var(--ee-s6);
}
.single-inner,
.single-col {
  display: flex;
  flex-direction: column;
  gap: var(--ee-s3);
  max-width: 1180px;
  margin: 0 auto;
}
.single-stage {
  width: 100%;
  max-width: calc((100vh - 56px - 52px - 88px - 36px) * 16 / 9);
}
.single-stage.fs {
  max-width: none;
  display: flex;
  align-items: center;
  background: var(--ee-player-canvas);
}
.single-stage.fs > * {
  width: 100%;
  max-height: 100vh;
  border-radius: 0;
}
.dock {
  padding: 10px 14px;
}
.dock-tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.spec-chip {
  display: inline-flex;
  align-items: center;
  padding: 4px 10px;
  font-size: 12px;
  font-weight: 500;
  color: var(--ee-muted);
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-pill);
}
.via-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  font-size: 12px;
  font-weight: 500;
  color: var(--ee-success);
  background: var(--ee-success-soft);
  border-radius: var(--ee-r-pill);
}
.hint {
  font-size: 12px;
  margin-top: 4px;
}
.pb-btn {
  height: 38px;
}
.detail-cards {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--ee-s4);
}
.info-card,
.switcher-card {
  padding: 14px 16px 16px;
}
.card-h {
  display: flex;
  align-items: center;
  gap: var(--ee-s2);
  margin-bottom: 12px;
  font-size: var(--ee-fs-card);
  line-height: var(--ee-lh-card);
  font-weight: 600;
}
.more {
  font-size: 13px;
}
.metrics-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
.metric {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  background: var(--ee-field);
  border-radius: var(--ee-r-md);
}
.mk {
  font-size: 11px;
  color: var(--ee-muted);
}
.mv {
  font-size: 13px;
  font-weight: 600;
  word-break: break-word;
}
.srow {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  padding: 10px 0;
}
.srow + .srow {
  border-top: 1px solid var(--ee-line);
}
.sbadge {
  flex: none;
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  color: var(--ee-primary-text);
  background: var(--ee-primary-soft);
  border-radius: 10px;
}
.st {
  font-size: 14px;
  font-weight: 500;
}
.sd {
  font-size: 12px;
  line-height: 16px;
  color: var(--ee-muted);
}

/* 手机端大画幅截图卡片 */
.phone-single-head {
  display: flex;
  align-items: center;
  gap: 10px;
}
.phone-single-head h2 {
  margin: 0;
  font-size: 17px;
  font-weight: 600;
}
.phone-cards {
  display: flex;
  flex-direction: column;
  gap: var(--ee-s3);
}
.pcard {
  overflow: hidden;
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-lg);
  cursor: pointer;
}
.pcard-thumb {
  position: relative;
  display: grid;
  place-items: center;
  width: 100%;
  aspect-ratio: 16 / 9;
  color: var(--ee-player-muted);
  background: var(--ee-stage);
}
.pcard-thumb img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.opill {
  position: absolute;
  bottom: 10px;
  left: 10px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  font-size: 11px;
  line-height: 15px;
  font-weight: 500;
  color: #fff;
  background: var(--ee-player-pill);
  border: 1px solid var(--ee-player-border-subtle);
  border-radius: var(--ee-r-pill);
}
.play-chip {
  position: absolute;
  right: 10px;
  bottom: 10px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 4px 9px 4px 7px;
  font-size: 11px;
  font-weight: 500;
  color: #fff;
  background: var(--ee-primary);
  border-radius: var(--ee-r-pill);
}
.pcard-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 11px 14px;
}
.pcard-meta {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.pcard-meta .nm {
  font-size: 15px;
  line-height: 21px;
}
.proom {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-top: 2px;
  font-size: 12px;
  color: var(--ee-muted);
}

@media (max-width: 820px) {
  .detail-cards {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 599px) {
  .single-stage {
    max-width: none;
  }
  .metrics-grid {
    grid-template-columns: 1fr;
  }
}
</style>
