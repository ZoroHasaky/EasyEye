<script setup lang="ts">
import { NButton, NButtonGroup, NEmpty, NInput, NSpin, NTag, useMessage } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import CameraPlayer from '@/components/CameraPlayer.vue'
import PageHeader from '@/components/PageHeader.vue'
import { hasSub, type Stream } from '@/player/caps'
import { useCamerasStore, type Camera } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { snapshotUrl } from '@/utils/snapshot'

// 实时预览（docs/05 §2.3，渲染图 design/mockups/png/web-01-live.png）。
// 宫格默认子码流、单画面默认主码流；单画面的摄像头放在地址的 ?camera= 中，可以直接打开或刷新。
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const message = useMessage()
const cams = useCamerasStore()
const session = useSessionStore()

const LAYOUTS = [1, 4, 9, 16] as const
type Layout = (typeof LAYOUTS)[number]
const LAYOUT_KEY = 'easyeye.live.layout'

function savedLayout(): Layout {
  const n = Number(localStorage.getItem(LAYOUT_KEY))
  return (LAYOUTS as readonly number[]).includes(n) ? (n as Layout) : 4
}

type Player = InstanceType<typeof CameraPlayer>

const loading = ref(!cams.loaded)
const loadError = ref('')
const layout = ref<Layout>(savedLayout())
const room = ref<number | 'all'>('all')
const search = ref('')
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

// 宫格中只显示启用的摄像头；停用的在侧边栏中灰显
const enabledCams = computed(() => cams.cameras.filter((c) => c.enabled))
const roomsInUse = computed(() => cams.rooms.filter((r) => enabledCams.value.some((c) => c.roomId === r.id)))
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

watch([layout, room], () => (page.value = 0))
watch(layout, (n) => localStorage.setItem(LAYOUT_KEY, String(n)))
watch(pages, (n) => {
  if (page.value >= n) page.value = n - 1
})

// 侧边栏：按房间分组，可搜索
const groups = computed(() => {
  const q = search.value.trim().toLowerCase()
  const match = (c: Camera) => !q || c.name.toLowerCase().includes(q)
  const out: { id: number; name: string; cameras: Camera[] }[] = []
  for (const r of cams.rooms) {
    const list = cams.cameras.filter((c) => c.roomId === r.id && match(c))
    if (list.length) out.push({ id: r.id, name: r.name, cameras: list })
  }
  const rest = cams.cameras.filter((c) => !cams.roomName(c.roomId) && match(c))
  if (rest.length) out.push({ id: 0, name: t('live.noRoom'), cameras: rest })
  return out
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

function status(c: Camera): { text: string; kind: 'rec' | 'ok' | 'off' | 'wait' } {
  if (!c.enabled) return { text: t('camera.disabled'), kind: 'off' }
  if (!c.status) return { text: t('camera.connecting'), kind: 'wait' }
  if (!c.status.online) return { text: t('camera.offline'), kind: 'off' }
  if (c.status.recording) return { text: t('camera.recording'), kind: 'rec' }
  return { text: t('camera.online'), kind: 'ok' }
}

// 子码流不转换音频，单画面用流畅画质时 AAC 音频的摄像头没有声音（docs/05 §1.1）
const subNoAudio = computed(
  () => stream.value === 'sub' && current.value?.streamInfo.main?.audio?.codec === 'AAC',
)

async function screenshot(p: Player | null | undefined) {
  if (await p?.screenshot()) message.success(t('player.screenshotSaved'))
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
</script>

<template>
  <PageHeader :title="t('nav.live')" />
  <div class="ee-body">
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
          <div class="help">{{ isAdmin ? t('live.emptyHelp') : t('live.emptyMember') }}</div>
          <RouterLink v-if="isAdmin" :to="{ name: 'cameras', query: { add: '1' } }">
            <NButton type="primary" class="add-first">{{ t('live.addCamera') }}</NButton>
          </RouterLink>
        </template>
      </NEmpty>
    </section>
    <div v-else class="live">
      <aside class="side">
        <div class="side-head">
          <span class="side-title">{{ t('live.cameras') }}</span>
          <span class="count" data-test="online-count">
            {{ t('live.onlineCount', { online: cams.onlineCount, total: cams.cameras.length }) }}
          </span>
        </div>
        <NInput v-model:value="search" :placeholder="t('common.search')" clearable size="small" />
        <div class="side-list">
          <div v-for="g in groups" :key="g.id" class="group">
            <div class="group-name">{{ g.name }}</div>
            <button
              v-for="c in g.cameras"
              :key="c.id"
              type="button"
              class="cam"
              :class="{ active: c.id === selectedId, disabled: !c.enabled }"
              :data-test="`side-${c.id}`"
              @click="open(c)"
            >
              <img
                v-if="c.enabled && c.status?.online"
                class="thumb"
                :src="snapshotUrl(c.id)"
                alt=""
                loading="lazy"
              />
              <span v-else class="thumb" />
              <span class="cam-text">
                <span class="cam-name">{{ c.name }}</span>
                <span class="cam-status" :class="status(c).kind">{{ status(c).text }}</span>
              </span>
            </button>
          </div>
          <div v-if="groups.length === 0" class="no-match">{{ t('live.noMatch') }}</div>
        </div>
        <RouterLink v-if="isAdmin" :to="{ name: 'cameras', query: { add: '1' } }" class="side-add">
          <NButton block secondary>+ {{ t('live.addCamera') }}</NButton>
        </RouterLink>
      </aside>

      <section class="main">
        <!-- 单画面 -->
        <template v-if="current">
          <div class="toolbar">
            <NButton size="small" data-test="back" @click="back">← {{ t('live.back') }}</NButton>
            <span class="single-name">{{ current.name }}</span>
            <span v-if="subNoAudio" class="hint" data-test="sub-no-audio">{{ t('player.subNoAudio') }}</span>
          </div>
          <div ref="stage" class="stage single" :class="{ fs: fullscreen }">
            <CameraPlayer
              :key="current.id"
              ref="single"
              :camera="current"
              :stream="stream"
              :muted="muted"
              data-test="single"
              @dblclick="toggleFullscreen()"
            >
              <template #controls>
                <NButton size="tiny" quaternary data-test="mute" @click="muted = !muted">
                  {{ muted ? t('player.unmute') : t('player.mute') }}
                </NButton>
                <NButton size="tiny" quaternary data-test="screenshot" @click="screenshot(single)">
                  {{ t('player.screenshot') }}
                </NButton>
                <NButtonGroup v-if="hasSub(current)" size="tiny">
                  <NButton
                    :type="stream === 'main' ? 'primary' : 'default'"
                    data-test="stream-main"
                    @click="stream = 'main'"
                  >
                    {{ t('player.main') }}
                  </NButton>
                  <NButton
                    :type="stream === 'sub' ? 'primary' : 'default'"
                    data-test="stream-sub"
                    @click="stream = 'sub'"
                  >
                    {{ t('player.sub') }}
                  </NButton>
                </NButtonGroup>
                <NButton size="tiny" quaternary data-test="fullscreen" @click="toggleFullscreen()">
                  {{ fullscreen ? t('live.exitFullscreen') : t('live.fullscreen') }}
                </NButton>
              </template>
            </CameraPlayer>
          </div>
        </template>

        <!-- 宫格 -->
        <template v-else>
          <div class="toolbar">
            <NButtonGroup size="small">
              <NButton
                v-for="n in LAYOUTS"
                :key="n"
                :type="layout === n ? 'primary' : 'default'"
                :title="t('live.layout', { n })"
                :data-test="`layout-${n}`"
                @click="layout = n"
              >
                <span class="layout-icon" :style="{ '--n': Math.sqrt(n) }">
                  <i v-for="i in n" :key="i" />
                </span>
              </NButton>
            </NButtonGroup>
            <div v-if="roomsInUse.length" class="rooms">
              <NTag :checked="room === 'all'" checkable data-test="room-all" @update:checked="room = 'all'">
                {{ t('live.all') }}
              </NTag>
              <NTag
                v-for="r in roomsInUse"
                :key="r.id"
                :checked="room === r.id"
                checkable
                :data-test="`room-${r.id}`"
                @update:checked="room = r.id"
              >
                {{ r.name }}
              </NTag>
            </div>
            <span class="hint grid-hint">{{ t('live.gridHint') }}</span>
            <div v-if="pages > 1" class="pager">
              <NButton size="small" :disabled="page === 0" @click="page--">‹</NButton>
              <span>{{ t('live.page', { page: page + 1, pages }) }}</span>
              <NButton size="small" :disabled="page >= pages - 1" @click="page++">›</NButton>
            </div>
            <NButton size="small" data-test="grid-fullscreen" @click="toggleFullscreen()">
              {{ fullscreen ? t('live.exitFullscreen') : t('live.fullscreen') }}
            </NButton>
          </div>
          <div
            ref="stage"
            class="stage grid"
            :class="{ fs: fullscreen }"
            :style="{ '--cols': Math.sqrt(layout) }"
          >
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
                <NButton size="tiny" quaternary class="wide-only" @click="screenshot(tiles[c.id])">
                  {{ t('player.screenshot') }}
                </NButton>
                <NButton size="tiny" quaternary :data-test="`enlarge-${c.id}`" @click="open(c)">
                  {{ t('player.enlarge') }}
                </NButton>
              </template>
            </CameraPlayer>
            <RouterLink v-if="showAddTile" :to="{ name: 'cameras', query: { add: '1' } }" class="add-tile">
              <span class="plus">+</span>
              <span>{{ t('live.addCamera') }}</span>
            </RouterLink>
          </div>
        </template>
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
.help {
  color: var(--ee-muted);
}
.add-first {
  margin-top: 16px;
}
.live {
  display: flex;
  gap: 20px;
  min-height: 100%;
}
.side {
  flex: none;
  width: 280px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-lg);
}
.side-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
}
.side-title {
  font-size: 16px;
  font-weight: 600;
}
.count {
  font-size: 13px;
  color: var(--ee-muted);
}
.side-list {
  flex: 1;
  overflow-y: auto;
}
.group-name {
  margin: 12px 4px 6px;
  font-size: 13px;
  color: var(--ee-muted);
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
.cam.disabled {
  opacity: 0.5;
  cursor: default;
}
.thumb {
  flex: none;
  width: 72px;
  height: 40px;
  border-radius: 4px;
  object-fit: cover;
  background: var(--ee-stage);
}
.cam-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.cam-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cam-status {
  font-size: 12px;
  color: var(--ee-muted);
}
.cam-status::before {
  content: '';
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 5px;
  border-radius: 50%;
  vertical-align: middle;
  background: var(--ee-st-idle);
}
.cam-status.rec::before {
  background: var(--ee-st-recording);
}
.cam-status.ok::before {
  background: var(--ee-st-online);
}
.cam-status.wait::before {
  background: var(--ee-st-waiting);
}
.no-match {
  padding: 16px 4px;
  color: var(--ee-muted);
  font-size: 13px;
}
.side-add {
  text-decoration: none;
}
.main {
  flex: 1;
  min-width: 0;
}
.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
}
.rooms {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.hint {
  font-size: 13px;
  color: var(--ee-muted);
}
.grid-hint {
  margin-left: auto;
}
.pager {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
}
.single-name {
  font-size: 16px;
  font-weight: 600;
}
.layout-icon {
  display: grid;
  grid-template-columns: repeat(var(--n), 1fr);
  gap: 1px;
  width: 14px;
  height: 14px;
}
.layout-icon i {
  background: currentcolor;
  border-radius: 1px;
}
.stage.grid {
  display: grid;
  grid-template-columns: repeat(var(--cols), minmax(0, 1fr));
  gap: 8px;
}
.stage.single {
  max-width: calc((100vh - 180px) * 16 / 9);
}
.stage.fs {
  max-width: none;
  background: var(--ee-player-canvas);
  display: flex;
  align-items: center;
}
.stage.grid.fs {
  display: grid;
  align-content: center;
}
.stage.single.fs > * {
  width: 100%;
  max-height: 100vh;
}
.add-tile {
  aspect-ratio: 16 / 9;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--ee-muted);
  text-decoration: none;
  border: 1px dashed var(--ee-line-strong);
  border-radius: 6px;
}
.add-tile:hover {
  color: var(--ee-text);
  border-color: var(--ee-primary);
}
.plus {
  font-size: 28px;
  line-height: 1;
}
/* 手机竖屏：隐藏侧边栏，宫格最多两列 */
@media (max-width: 760px) {
  .side {
    display: none;
  }
  .stage.grid {
    grid-template-columns: repeat(min(var(--cols), 2), minmax(0, 1fr));
  }
  .grid-hint {
    display: none;
  }
}
</style>
