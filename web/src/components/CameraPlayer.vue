<script setup lang="ts">
import { darkTheme, NConfigProvider, NSpin, NTooltip } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppIcon from '@/components/ui/AppIcon.vue'
import { planPlayback, type Stream } from '@/player/caps'
import { PlayerController, type FallbackReason, type Method, type PlayerState } from '@/player/controller'
import { saveScreenshot } from '@/player/screenshot'
import type { Camera } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { naiveOverrides } from '@/theme/naive'
import { cameraState } from '@/utils/camera'
import { snapshotUrl } from '@/utils/snapshot'

const ON_VIDEO = naiveOverrides('dark')

// 一路实时画面（docs/05 §2.3）：封装播放器状态机，只播放可见的格子，标签页在后台 30 秒后关闭连接。
// 画面上只有左下角的名称和状态点；controls 插槽的按钮在右下角，宫格里鼠标停在格子上才出现。
// 正在连接时先垫上最近的截图，不是一片黑。
const props = withDefaults(
  defineProps<{
    camera: Camera
    stream: Stream
    /** 在宫格中：始终静音，LL-HLS 受名额限制 */
    grid?: boolean
    muted?: boolean
    selected?: boolean
    /** 不显示左下角的名称（单画面的名称写在画面下面） */
    bare?: boolean
  }>(),
  { grid: false, muted: true, selected: false, bare: false },
)
defineEmits<{ dblclick: [] }>()

const { t } = useI18n()
const session = useSessionStore()

const BACKGROUND_STOP_MS = 30_000
const SNAPSHOT_REFRESH_MS = 10_000

const root = ref<HTMLElement>()
const video = ref<HTMLVideoElement>()
const state = ref<PlayerState>('idle')
const method = ref<Method>()
const fallback = ref<FallbackReason>()
const player = shallowRef<PlayerController>()
const visible = ref(false)
const foreground = ref(!document.hidden)
const snapshotN = ref(0)

const plan = computed(() => planPlayback(props.camera, props.stream))
const playingStream = computed(() => plan.value.stream)
const enabled = computed(() => props.camera.enabled)
const shouldPlay = computed(
  () => enabled.value && !plan.value.unsupported && visible.value && foreground.value,
)

function create() {
  player.value?.stop()
  if (!video.value) return
  const external = !!session.info?.connection.external
  player.value = new PlayerController(video.value, {
    cameraId: props.camera.id,
    stream: plan.value.stream,
    hlsOnly: plan.value.hlsOnly,
    grid: props.grid,
    firstFrameMs: external ? 8000 : 5000,
    onChange: (s) => {
      state.value = s.state
      method.value = s.method
      fallback.value = s.fallback
    },
  })
}

function sync() {
  if (shouldPlay.value) {
    if (!player.value) create()
    if (player.value?.current === 'idle') player.value.start()
  } else if (player.value && player.value.current !== 'idle') {
    player.value.stop()
  }
}

// 换了码流（或者编码检查的结果变了）时重新连接
watch(
  () => [props.camera.id, plan.value.stream, plan.value.hlsOnly, props.grid] as const,
  () => {
    player.value?.stop()
    player.value = undefined
    sync()
  },
)
watch(shouldPlay, sync)

// 摄像头重新上线时立即重试，不等 15 秒
watch(
  () => props.camera.status?.online,
  (online, was) => {
    if (online && !was) player.value?.retryNow()
  },
)

let observer: IntersectionObserver | undefined
let bgTimer: ReturnType<typeof setTimeout> | undefined
function onVisibility() {
  clearTimeout(bgTimer)
  if (document.hidden) {
    bgTimer = setTimeout(() => (foreground.value = false), BACKGROUND_STOP_MS)
  } else {
    foreground.value = true
  }
}

let snapTimer: ReturnType<typeof setInterval> | undefined
watch(state, (s) => {
  clearInterval(snapTimer)
  if (s === 'snapshot') snapTimer = setInterval(() => snapshotN.value++, SNAPSHOT_REFRESH_MS)
})

onMounted(() => {
  if (typeof IntersectionObserver === 'function' && root.value) {
    observer = new IntersectionObserver((entries) => {
      visible.value = entries.some((e) => e.isIntersecting)
    })
    observer.observe(root.value)
  } else {
    visible.value = true
  }
  document.addEventListener('visibilitychange', onVisibility)
  sync()
})

onBeforeUnmount(() => {
  observer?.disconnect()
  document.removeEventListener('visibilitychange', onVisibility)
  clearTimeout(bgTimer)
  clearInterval(snapTimer)
  player.value?.stop()
})

const status = computed(() => cameraState(props.camera))

// spin：正在连接，画面上垫着截图、压一层半透明；没有 spin 的是离线、出错这类，整块深色底加图标
const overlay = computed<{ title: string; help?: string; spin?: boolean } | undefined>(() => {
  if (!enabled.value) return { title: t('player.disabled') }
  if (plan.value.unsupported) return { title: t('player.unsupported') }
  switch (state.value) {
    case 'idle':
    case 'webrtc_connecting':
    case 'hls_connecting':
      return {
        title: t('player.connecting'),
        help: fallback.value === 'webrtc_failed' ? t('player.webrtcFailed') : undefined,
        spin: true,
      }
    case 'reconnecting':
      return { title: t('player.reconnecting'), spin: true }
    case 'offline':
      return { title: t('player.offline'), help: t('player.offlineHelp') }
    case 'error':
      return { title: t('player.error') }
  }
  return undefined
})

// 连接中垫的截图：摄像头在线才有（离线时服务端拿不到截图）；加载失败就不显示
const underlayFailed = ref(false)
watch(
  () => props.camera.id,
  () => (underlayFailed.value = false),
)
const showUnderlay = computed(
  () => !!overlay.value?.spin && !underlayFailed.value && !!props.camera.status?.online,
)

// 画面上方的一行提示：为什么改用了 LL-HLS 或子码流
const notice = computed(() => {
  if (!enabled.value || state.value === 'offline') return ''
  if (state.value === 'snapshot') return t('player.snapshotMode')
  if (plan.value.h265Fallback) return t('player.h265Sub')
  if (method.value === 'hls' && fallback.value === 'webrtc_disabled' && !props.grid)
    return t('player.webrtcDisabled')
  return ''
})

async function screenshot(): Promise<boolean> {
  return video.value ? saveScreenshot(video.value, props.camera.name) : false
}

defineExpose({ screenshot, state, method, playingStream })
</script>

<template>
  <div
    ref="root"
    class="player"
    :class="{ selected, grid, off: overlay && !overlay.spin }"
    :data-state="state"
    data-test="player"
    @dblclick="$emit('dblclick')"
  >
    <video
      ref="video"
      class="video"
      :class="{ hidden: state !== 'playing' }"
      :muted="grid || muted"
      autoplay
      playsinline
      disablepictureinpicture
    />
    <img
      v-if="state === 'snapshot'"
      class="video"
      :src="snapshotUrl(camera.id, snapshotN)"
      alt=""
      data-test="snapshot"
    />
    <img
      v-if="showUnderlay"
      class="video"
      :src="snapshotUrl(camera.id)"
      alt=""
      data-test="underlay"
      @error="underlayFailed = true"
    />
    <div v-if="overlay" class="overlay" :class="{ dim: overlay.spin }" data-test="overlay">
      <NConfigProvider v-if="overlay.spin" :theme="darkTheme" :theme-overrides="ON_VIDEO" abstract>
        <NSpin size="small" />
      </NConfigProvider>
      <span v-else class="o-badge"><AppIcon name="videocam_off" :size="24" /></span>
      <div class="o-title">{{ overlay.title }}</div>
      <div v-if="overlay.help" class="o-help">{{ overlay.help }}</div>
    </div>
    <NTooltip v-if="notice" placement="bottom">
      <template #trigger>
        <div class="notice" data-test="notice">{{ notice }}</div>
      </template>
      {{ notice }}
    </NTooltip>
    <div v-if="!bare || $slots.controls || (state === 'playing' && method === 'hls')" class="foot">
      <span v-if="!bare" class="label" :title="t(status.key)">
        <span class="ee-dot" :class="status.kind" />
        <span class="cam-name">{{ camera.name }}</span>
      </span>
      <span v-if="state === 'playing' && method === 'hls'" class="tag">LL-HLS</span>
      <span class="ee-grow" />
      <!-- 画面上的按钮固定用深色主题的样子，不随页面的浅色 / 深色变化 -->
      <NConfigProvider v-if="$slots.controls" :theme="darkTheme" :theme-overrides="ON_VIDEO" abstract>
        <span class="controls" @dblclick.stop>
          <slot name="controls" />
        </span>
      </NConfigProvider>
    </div>
  </div>
</template>

<style scoped>
.player {
  position: relative;
  container-type: inline-size;
  aspect-ratio: 16 / 9;
  color: var(--ee-player-text);
  background: var(--ee-stage);
  border-radius: var(--ee-r-lg);
  overflow: hidden;
  user-select: none;
}
.player.grid {
  border-radius: 14px;
}
/* 选中、鼠标悬停时的描边画在最上层，不占位置 */
.player::after {
  content: '';
  position: absolute;
  inset: 0;
  border-radius: inherit;
  border: 1px solid rgb(255 255 255 / 6%);
  pointer-events: none;
  transition: border-color 0.15s ease;
}
.player.off::after {
  border-color: var(--ee-line);
}
.player.selected::after,
.player.grid:hover::after {
  border: 2px solid var(--ee-primary);
}
.video {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: contain;
  background: var(--ee-stage);
}
.video.hidden {
  visibility: hidden;
}
.overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 16px;
  text-align: center;
  background: var(--ee-stage);
}
.overlay.dim {
  background: rgb(0 0 0 / 54%);
}
.o-badge {
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  color: var(--ee-player-muted);
  background: var(--ee-player-surface);
  border-radius: 50%;
}
.o-title {
  font-size: 14px;
  font-weight: 500;
}
.o-help {
  max-width: 240px;
  font-size: 12px;
  color: var(--ee-player-muted);
}
.notice {
  position: absolute;
  top: 10px;
  left: 10px;
  right: 10px;
  padding: 5px 11px;
  font-size: 12px;
  color: var(--ee-st-waiting);
  background: var(--ee-player-pill);
  border: 1px solid var(--ee-player-border-subtle);
  border-radius: var(--ee-r-pill);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.foot {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  display: flex;
  align-items: flex-end;
  gap: 6px;
  padding: 22px 10px 10px;
  background: linear-gradient(to top, rgb(0 0 0 / 48%), transparent);
  pointer-events: none;
}
.label,
.controls,
.tag {
  pointer-events: auto;
}
.label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 4px 10px;
  font-size: var(--ee-fs-caption);
  line-height: var(--ee-lh-caption);
  font-weight: 500;
  color: #fff;
  background: var(--ee-player-pill);
  border: 1px solid var(--ee-player-border-subtle);
  border-radius: var(--ee-r-pill);
}
.cam-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tag {
  flex: none;
  padding: 4px 8px;
  font-size: 11px;
  line-height: 14px;
  font-family: var(--ee-mono);
  color: var(--ee-player-text);
  background: var(--ee-player-pill);
  border: 1px solid var(--ee-player-border-subtle);
  border-radius: var(--ee-r-pill);
}
.controls {
  flex: none;
  display: flex;
  align-items: center;
  gap: 6px;
}
/* 宫格里的按钮鼠标停在格子上才出现；触屏没有悬停，一直显示 */
@media (hover: hover) {
  .grid .controls {
    opacity: 0;
    transition: opacity 0.15s ease;
  }
  .grid:hover .controls,
  .grid:focus-within .controls {
    opacity: 1;
  }
}
/* 格子太窄时只留名称和放大按钮 */
@container (max-width: 360px) {
  .tag,
  .controls :deep(.wide-only) {
    display: none;
  }
}
</style>
