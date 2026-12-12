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

// 实况（docs/05 §2.3，渲染图 design/mockups/png/web2-01-live-light.png、web2-02-live-single-light.png、
// web2-m1-live-light.png）。
// - 宫格铺满窗口，每格 16:9；布局 4、9、16 保存在本地。宫格默认子码流。
// - 单画面：双击一格、点格子上的“放大”，或者布局选 1。摄像头放在地址的 ?camera= 中，可以直接打开或刷新。
//   画面上不压按钮，操作在画面下面一行；下面是摄像头信息和管理员的开关，右侧切换摄像头。默认主码流。
// - 手机：截图卡片列表，点卡片才开始播放（进入单画面），不一上来就拉好几路流。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const message = useMessage()
const cams = useCamerasStore()
const session = useSessionStore()
const phone = useMediaQuery(PHONE_QUERY)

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
const tiles: Record<number, Player | null> = {}

const isAdmin = computed(() => session.user?.role === 'admin')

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

// 宫格中只显示启用的摄像头；停用的只在单画面右侧的列表里灰显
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
  <PageHeader :title="t('nav.live')">
    <div v-if="roomsInUse.length" class="ee-fpills rooms" :aria-label="t('live.rooms')">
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
    <template v-if="cams.cameras.length && !phone" #actions>
      <span class="ee-muted count" data-test="online-count">
        {{ t('live.onlineCount', { online: cams.onlineCount, total: cams.cameras.length }) }}
      </span>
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
        data-test="grid-fullscreen"
        @click="toggleFullscreen()"
      />
    </template>
  </PageHeader>

  <div class="ee-body live-body" :class="{ fill: !current && !phone }">
    <div v-if="loading" class="center"><NSpin /></div>
    <section v-else-if="loadError" class="center">
      <NEmpty :description="loadError" data-test="load-error">
        <template #extra>
          <NButton @click="load">{{ t('common.retry') }}</NButton>
        </template>
      </NEmpty>
    </section>
    <section v-else-if="cams.cameras.length === 0" class="center">
      <NEmpty :description="t('live.empty')" size="large" data-test="empty">
        <template #extra>
          <div class="ee-muted">{{ isAdmin ? t('live.emptyHelp') : t('live.emptyMember') }}</div>
          <RouterLink v-if="isAdmin" :to="{ name: 'cameras', query: { add: '1' } }">
            <NButton type="primary" class="add-first">{{ t('live.addCamera') }}</NButton>
          </RouterLink>
        </template>
      </NEmpty>
    </section>

    <!-- 单画面 -->
    <div v-else-if="current" class="split">
      <div class="col">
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
        <div class="vbar">
          <RoundIconButton
            icon="arrow_back"
            :label="t('live.back')"
            variant="plain"
            data-test="back"
            @click="back"
          />
          <h2>{{ current.name }}</h2>
          <span class="ee-spill" :class="{ ok: status(current).kind === 'recording' }">
            <span class="ee-dot" :class="status(current).kind" />{{ status(current).text }}
          </span>
          <span v-if="subNoAudio" class="ee-muted hint" data-test="sub-no-audio">{{
            t('player.subNoAudio')
          }}</span>
          <span class="ee-grow" />
          <RoundIconButton
            :icon="muted ? 'volume_off' : 'volume_up'"
            :label="muted ? t('player.unmute') : t('player.mute')"
            :active="!muted"
            :size="40"
            :icon-size="20"
            data-test="mute"
            @click="muted = !muted"
          />
          <RoundIconButton
            icon="photo_camera"
            :label="t('player.screenshot')"
            :size="40"
            :icon-size="20"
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
            :size="40"
            :icon-size="20"
            data-test="fullscreen"
            @click="toggleFullscreen()"
          />
        </div>
        <div class="cards">
          <div class="ee-card info" data-test="camera-info">
            <div class="card-h">{{ t('live.info') }}</div>
            <div class="irow">
              <span class="k">{{ t('live.mainStream') }}</span>
              <span class="v">{{ describeStream(current.streamInfo.main) ?? t('system.unknown') }}</span>
            </div>
            <div class="irow">
              <span class="k">{{ t('live.subStream') }}</span>
              <span class="v">{{
                hasSub(current)
                  ? (describeStream(current.streamInfo.sub) ?? t('system.unknown'))
                  : t('live.noSub')
              }}</span>
            </div>
            <div class="irow">
              <span class="k">{{ t('live.bitrate') }}</span>
              <span class="v ee-mono">{{
                current.status?.online && current.status.bitrateKbps
                  ? formatBitrate(current.status.bitrateKbps)
                  : t('system.unknown')
              }}</span>
            </div>
            <div class="irow">
              <span class="k">{{ t('live.via') }}</span>
              <span class="v">{{ playingVia ?? t('system.unknown') }}</span>
            </div>
          </div>
          <div v-if="isAdmin" class="ee-card info" data-test="camera-settings">
            <div class="card-h">
              {{ t('live.settings') }}
              <span class="ee-grow" />
              <RouterLink :to="{ name: 'cameras' }" class="ee-link more">{{
                t('live.moreSettings')
              }}</RouterLink>
            </div>
            <div class="srow">
              <AppIcon name="videocam" />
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
              <AppIcon name="sensors" />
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
      </div>
      <aside class="ee-card switcher">
        <div class="card-h">
          {{ t('live.switchCamera') }}
          <small class="ee-muted">{{
            t('live.onlineCount', { online: cams.onlineCount, total: cams.cameras.length })
          }}</small>
        </div>
        <div class="crows">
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
              <AppIcon v-else name="videocam_off" :size="20" />
            </span>
            <span class="crow-text">
              <span class="nm">{{ c.name }}</span>
              <span class="sub"
                ><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }} · {{ roomName(c) }}</span
              >
            </span>
          </button>
        </div>
      </aside>
    </div>

    <!-- 手机：截图卡片，点了才播放 -->
    <div v-else-if="phone" class="cards-list">
      <div
        v-for="c in gridCams"
        :key="c.id"
        class="ccard"
        role="button"
        tabindex="0"
        :data-test="`card-${c.id}`"
        @click="open(c)"
        @keydown.enter="open(c)"
      >
        <span class="thumb">
          <img v-if="c.status?.online" :src="snapshotUrl(c.id)" alt="" loading="lazy" />
          <AppIcon v-else name="videocam_off" :size="22" />
          <span class="opill"><span class="ee-dot" :class="status(c).kind" />{{ status(c).text }}</span>
        </span>
        <span class="cinfo">
          <span class="nm">{{ c.name }}</span>
          <span class="room"><AppIcon name="meeting_room" :size="14" />{{ roomName(c) }}</span>
          <span class="bot">
            <span v-if="c.status?.online" class="chip"
              ><AppIcon name="play_arrow" :size="14" />{{ t('live.live') }}</span
            >
            <span v-else class="ee-muted off-text">{{ t('live.offlineCard') }}</span>
            <RoundIconButton
              icon="history"
              :label="t('live.playback')"
              variant="plain"
              :size="28"
              :icon-size="16"
              @click.stop="playback(c)"
            />
          </span>
        </span>
      </div>
    </div>

    <!-- 宫格 -->
    <div v-else ref="stage" class="stage" :class="{ fs: fullscreen }">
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
            <AppIcon name="add" :size="24" />
            <span>{{ t('live.addCamera') }}</span>
          </RouterLink>
        </div>
      </div>
      <div v-if="pages > 1" class="pager">
        <RoundIconButton
          icon="chevron_left"
          :label="t('live.prevPage')"
          :disabled="page === 0"
          @click="page--"
        />
        <span class="ee-muted">{{ t('live.page', { page: page + 1, pages }) }}</span>
        <RoundIconButton
          icon="chevron_right"
          :label="t('live.nextPage')"
          :disabled="page >= pages - 1"
          @click="page++"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.center {
  min-height: 100%;
  display: grid;
  place-items: center;
}
.add-first {
  margin-top: 16px;
}
.count {
  font-size: 13px;
  white-space: nowrap;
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

/* 宫格铺满主体区域：不滚动，每格保持 16:9，按可用的宽和高算出每列的宽度。
   容器查询的单位按上层的容器算，所以尺寸容器是外面的 .wall-box，不是 .wall 自己 */
.live-body.fill {
  overflow: hidden;
}
.stage {
  height: 100%;
  display: flex;
  flex-direction: column;
  gap: var(--ee-s3);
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
.stage.fs {
  padding: 12px;
  background: var(--ee-player-canvas);
}
.stage.fs .wall {
  align-content: center;
}
.add-tile {
  aspect-ratio: 16 / 9;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 13px;
  color: var(--ee-muted);
  text-decoration: none;
  border: 1px dashed var(--ee-line-strong);
  border-radius: 14px;
}
.add-tile:hover {
  color: var(--ee-primary-text);
  border-color: var(--ee-primary);
}
.pager {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--ee-s3);
  font-size: 13px;
}

/* 单画面：左边画面和下面的卡片，右边切换摄像头 */
.split {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 340px;
  gap: var(--ee-s4);
  align-items: start;
}
.col {
  display: flex;
  flex-direction: column;
  gap: var(--ee-s3);
  min-width: 0;
}
/* 画面宽度按窗口高度限制（减去标题栏、下面一行操作和边距），操作栏不会被挤出窗口 */
.single-stage {
  width: 100%;
  max-width: calc((100vh - 72px - 60px - 24px) * 16 / 9);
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
.vbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--ee-s2);
  min-height: 48px;
}
.vbar h2 {
  margin: 0 var(--ee-s1);
  font-size: var(--ee-fs-section);
  line-height: var(--ee-lh-section);
  font-weight: 600;
}
.hint {
  font-size: 12px;
}
.pb-btn {
  height: 40px;
}
.cards {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: var(--ee-s4);
}
.info {
  padding: 0 var(--ee-s4) 10px;
}
.card-h {
  display: flex;
  align-items: center;
  gap: var(--ee-s2);
  padding: 14px 0 6px;
  font-size: var(--ee-fs-card);
  line-height: var(--ee-lh-card);
  font-weight: 600;
}
.card-h small {
  font-size: 12px;
  font-weight: 400;
}
.more {
  font-size: 13px;
}
.irow {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  min-height: 34px;
}
.irow .k {
  flex: 1;
  color: var(--ee-muted);
}
.irow .v {
  font-weight: 500;
  text-align: right;
}
.srow {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  min-height: 52px;
}
.srow > .app-icon {
  color: var(--ee-primary-text);
}
.st {
  font-weight: 500;
}
.sd {
  font-size: 12px;
  line-height: 16px;
  color: var(--ee-muted);
}
.switcher {
  position: sticky;
  top: 0;
  max-height: calc(100vh - 72px - 24px);
  display: flex;
  flex-direction: column;
  padding: 0 var(--ee-s2) var(--ee-s2);
}
.switcher .card-h {
  padding: 14px var(--ee-s2) 6px;
}
.crows {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
.crow {
  display: flex;
  align-items: center;
  gap: var(--ee-s3);
  width: 100%;
  padding: 7px;
  font: inherit;
  color: inherit;
  text-align: left;
  background: none;
  border: 1px solid transparent;
  border-radius: var(--ee-r-md);
  cursor: pointer;
}
.crow:hover {
  background: var(--ee-hover);
}
.crow.on {
  background: var(--ee-primary-soft);
  border-color: var(--ee-primary);
}
.crow.disabled {
  opacity: 0.5;
  cursor: default;
}
.th {
  flex: none;
  display: grid;
  place-items: center;
  width: 104px;
  aspect-ratio: 16 / 9;
  color: var(--ee-player-muted);
  background: var(--ee-stage);
  border-radius: var(--ee-r-sm);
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
  font-size: 12px;
  line-height: 16px;
  color: var(--ee-muted);
}

/* 手机的截图卡片 */
.cards-list {
  display: flex;
  flex-direction: column;
  gap: var(--ee-s3);
}
.ccard {
  display: flex;
  flex: none;
  height: 98px;
  overflow: hidden;
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-lg);
  cursor: pointer;
}
.thumb {
  position: relative;
  flex: none;
  display: grid;
  place-items: center;
  height: 100%;
  aspect-ratio: 16 / 9;
  color: var(--ee-player-muted);
  background: var(--ee-stage);
}
.thumb img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.opill {
  position: absolute;
  top: 6px;
  left: 6px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  font-size: 10px;
  line-height: 14px;
  font-weight: 500;
  color: #fff;
  background: var(--ee-player-pill);
  border-radius: var(--ee-r-pill);
}
.opill .ee-dot {
  width: 6px;
  height: 6px;
}
.cinfo {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  padding: 9px 12px;
}
.cinfo .nm {
  font-size: var(--ee-fs-card);
  line-height: var(--ee-lh-card);
}
.room {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 2px;
  font-size: 12px;
  line-height: 16px;
  color: var(--ee-muted);
}
.bot {
  margin-top: auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.chip {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 4px 8px 4px 6px;
  font-size: 11px;
  line-height: 14px;
  font-weight: 500;
  background: var(--ee-field);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-sm);
}
.chip .app-icon {
  color: var(--ee-primary-text);
}
.off-text {
  font-size: 12px;
}

/* 窄一些的桌面窗口：切换摄像头的列表放到下面 */
@media (max-width: 1100px) {
  .split {
    grid-template-columns: minmax(0, 1fr);
  }
  .switcher {
    position: static;
    max-height: none;
  }
}
@media (max-width: 599px) {
  .single-stage {
    max-width: none;
  }
  .cards {
    grid-template-columns: 1fr;
  }
}
</style>
