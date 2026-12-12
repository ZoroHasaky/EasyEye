<script setup lang="ts">
import { darkTheme, NConfigProvider, NSpin, NTooltip } from 'naive-ui'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { planPlayback, type Stream } from '@/player/caps'
import { PlayerController, type FallbackReason, type Method, type PlayerState } from '@/player/controller'
import { saveScreenshot } from '@/player/screenshot'
import type { Camera } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { naiveOverrides } from '@/theme/naive'
import { snapshotUrl } from '@/utils/snapshot'

const ON_VIDEO = naiveOverrides('dark')

// 一路实时画面（docs/05 §2.3）：封装播放器状态机，只播放可见的格子，标签页在后台 30 秒后关闭连接。
const props = withDefaults(
  defineProps<{
    camera: Camera
    stream: Stream
    /** 在宫格中：始终静音，LL-HLS 受名额限制 */
    grid?: boolean
    muted?: boolean
    selected?: boolean
  }>(),
  { grid: false, muted: true, selected: false },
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

const recording = computed(() => !!props.camera.status?.recording)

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
    :class="{ selected, grid }"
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
    <div v-if="overlay" class="overlay" data-test="overlay">
      <NSpin v-if="overlay.spin" size="small" />
      <div class="o-title">{{ overlay.title }}</div>
      <div v-if="overlay.help" class="o-help">{{ overlay.help }}</div>
    </div>
    <NTooltip v-if="notice" placement="bottom">
      <template #trigger>
        <div class="notice" data-test="notice">{{ notice }}</div>
      </template>
      {{ notice }}
    </NTooltip>
    <div class="bar">
      <span class="label">
        <span v-if="recording && state === 'playing'" class="rec" :title="t('camera.recording')" />
        <span class="cam-name">{{ camera.name }}</span>
        <span v-if="state === 'playing' && method === 'hls'" class="tag">LL-HLS</span>
      </span>
      <!-- 画面上的按钮固定用深色主题的样子，不随页面的浅色 / 深色变化 -->
      <NConfigProvider :theme="darkTheme" :theme-overrides="ON_VIDEO" abstract>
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
  border-radius: 6px;
  overflow: hidden;
  border: 2px solid transparent;
  user-select: none;
}
.player.selected {
  border-color: var(--ee-primary);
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
.o-title {
  font-size: 15px;
}
.o-help {
  font-size: 13px;
  color: var(--ee-player-muted);
}
.notice {
  position: absolute;
  top: 8px;
  left: 8px;
  right: 8px;
  padding: 4px 8px;
  font-size: 12px;
  color: var(--ee-st-waiting);
  background: var(--ee-player-pill);
  border-radius: 4px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.bar {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 24px 10px 8px;
  background: linear-gradient(transparent, rgb(0 0 0 / 65%));
}
.label {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.cam-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rec {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--ee-st-recording);
}
.tag {
  flex: none;
  padding: 0 4px;
  font-size: 11px;
  color: var(--ee-player-muted);
  border: 1px solid var(--ee-player-border-subtle);
  border-radius: 3px;
}
.controls {
  flex: none;
  display: flex;
  align-items: center;
  gap: 4px;
}
.grid .cam-name {
  font-size: 13px;
}
/* 格子太窄时（手机上的宫格）只留名称和必要的按钮 */
@container (max-width: 360px) {
  .tag,
  .controls :deep(.wide-only) {
    display: none;
  }
}
</style>
