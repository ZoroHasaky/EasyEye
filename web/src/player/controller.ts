import type Hls from 'hls.js'
import { API_BASE, toApiError, type ApiError } from '@/api/client'
import { retryDelay } from '@/utils/backoff'
import { webrtcAvailable, type Stream } from './caps'
import { acquireHls } from './slots'
import { WhepSession } from './whep'

/** 播放器状态（docs/05 §1.2）。offline 和 reconnecting 都会自动重试；snapshot 是宫格中 LL-HLS 名额用完后的截图模式。 */
export type PlayerState =
  | 'idle'
  | 'webrtc_connecting'
  | 'hls_connecting'
  | 'playing'
  | 'reconnecting'
  | 'offline'
  | 'snapshot'
  | 'error'

export type Method = 'webrtc' | 'hls'

/** 为什么改用了 LL-HLS，用于画面上的提示 */
export type FallbackReason = 'webrtc_disabled' | 'webrtc_failed'

export interface PlayerOptions {
  cameraId: number
  stream: Stream
  /** 编码只有 LL-HLS 能播 */
  hlsOnly?: boolean
  /** 在宫格中：LL-HLS 受名额限制 */
  grid?: boolean
  /** WebRTC 等待第一帧的时间：局域网 5 秒，外网 8 秒 */
  firstFrameMs: number
  onChange(s: { state: PlayerState; method?: Method; fallback?: FallbackReason; error?: ApiError }): void
}

const CONNECTION_LOST_MS = 3000

/** 自动播放被拒绝时不报错：静音的画面总是允许播放，打开声音的画面需要用户点一下。 */
function play(v: HTMLVideoElement) {
  void Promise.resolve(v.play()).catch(() => undefined)
}

/**
 * 播放一路实时画面：先用 WebRTC，失败时改用 LL-HLS；中断后自动重连。
 * 与界面无关，只操作传入的 <video>，方便单独测试。
 */
export class PlayerController {
  private state: PlayerState = 'idle'
  private method?: Method
  private fallback?: FallbackReason
  private whep?: WhepSession
  private hls?: Hls
  private releaseSlot?: () => void
  private timers = new Set<ReturnType<typeof setTimeout>>()
  private attempt = 0
  /** 每次 start / stop 加一，旧连接的回调据此忽略 */
  private gen = 0
  /** WebRTC 曾经失败过，重连时直接用 LL-HLS */
  private preferHls = false

  constructor(
    private readonly video: HTMLVideoElement,
    private readonly opts: PlayerOptions,
  ) {}

  get current(): PlayerState {
    return this.state
  }

  start() {
    this.teardown()
    const gen = ++this.gen
    if (!this.opts.hlsOnly && !this.preferHls && webrtcAvailable()) {
      void this.playWebRTC(gen)
    } else {
      if (!this.opts.hlsOnly && !this.preferHls) this.fallback = 'webrtc_disabled'
      void this.playHLS(gen)
    }
  }

  /** 停止播放并释放连接（离开页面、格子不可见、标签页在后台）。 */
  stop() {
    this.gen++
    this.teardown()
    this.attempt = 0
    this.set('idle')
  }

  /** 摄像头重新上线等情况下立即重试，不等定时器。 */
  retryNow() {
    if (this.state === 'offline' || this.state === 'reconnecting' || this.state === 'error') {
      this.attempt = 0
      this.start()
    }
  }

  private set(state: PlayerState, error?: ApiError) {
    this.state = state
    this.opts.onChange({ state, method: this.method, fallback: this.fallback, error })
  }

  private later(ms: number, fn: () => void) {
    const t = setTimeout(() => {
      this.timers.delete(t)
      fn()
    }, ms)
    this.timers.add(t)
  }

  private teardown() {
    for (const t of this.timers) clearTimeout(t)
    this.timers.clear()
    this.whep?.close()
    this.whep = undefined
    this.hls?.destroy()
    this.hls = undefined
    this.releaseSlot?.()
    this.releaseSlot = undefined
    this.video.onplaying = null
    this.video.onerror = null
    this.video.srcObject = null
    if (this.video.getAttribute('src')) {
      this.video.removeAttribute('src')
      this.video.load()
    }
  }

  /**
   * 播放中断或连接失败：按 1、2、4、8 秒重试，之后每 15 秒一次。
   * 摄像头离线也这样重试：刚添加或刚启用的摄像头几秒后才拉到流。
   */
  private failed(gen: number, e: ApiError) {
    if (gen !== this.gen) return
    this.teardown()
    if (e.code === 'camera_offline') {
      this.set('offline', e)
      this.later(retryDelay(this.attempt++) * 1000, () => gen === this.gen && this.start())
      return
    }
    if (e.code === 'unauthorized' || e.code === 'forbidden' || e.code === 'not_found') {
      this.set('error', e)
      return
    }
    this.set('reconnecting', e)
    this.later(retryDelay(this.attempt++) * 1000, () => gen === this.gen && this.start())
  }

  private playing(gen: number) {
    if (gen !== this.gen) return
    this.attempt = 0
    this.set('playing')
  }

  private async playWebRTC(gen: number) {
    this.method = 'webrtc'
    this.set('webrtc_connecting')
    let whep: WhepSession
    try {
      whep = new WhepSession()
    } catch {
      // 扩展删掉了 RTCPeerConnection，或创建时被拦截
      this.fallback = 'webrtc_disabled'
      return this.toHLS(gen)
    }
    this.whep = whep
    let started = false
    this.video.onplaying = () => {
      started = true
      this.playing(gen)
    }
    this.later(this.opts.firstFrameMs, () => {
      if (gen === this.gen && !started) {
        this.fallback = 'webrtc_failed'
        this.toHLS(gen)
      }
    })
    const pc = whep.pc
    pc.onconnectionstatechange = () => {
      if (gen !== this.gen) return
      if (pc.connectionState === 'failed' || pc.connectionState === 'closed') {
        if (started) this.failed(gen, { code: 'connection_lost', message: pc.connectionState })
      } else if (pc.connectionState === 'disconnected' && started) {
        // disconnected 可能自行恢复，等一会儿再判断
        this.later(CONNECTION_LOST_MS, () => {
          if (gen === this.gen && pc.connectionState !== 'connected') {
            this.failed(gen, { code: 'connection_lost', message: pc.connectionState })
          }
        })
      }
    }
    try {
      await whep.start(this.opts.cameraId, this.opts.stream, (s) => {
        if (gen !== this.gen) return
        if (this.video.srcObject !== s) this.video.srcObject = s
        play(this.video)
      })
    } catch (err) {
      if (gen !== this.gen) return
      const e = toApiError(err)
      // 接口返回的错误（离线等）按错误处理；SDP 协商失败等浏览器侧的问题改用 LL-HLS
      if (e.code !== 'network' || !(err instanceof Error)) return this.failed(gen, e)
      this.fallback = 'webrtc_failed'
      this.toHLS(gen)
    }
  }

  private toHLS(gen: number) {
    if (gen !== this.gen) return
    this.preferHls = true
    this.teardown()
    void this.playHLS(gen)
  }

  hlsUrl(): string {
    return `${API_BASE}/media/cameras/${this.opts.cameraId}/${this.opts.stream}/hls/index.m3u8`
  }

  private async playHLS(gen: number) {
    this.method = 'hls'
    if (this.opts.grid) {
      const release = acquireHls()
      if (!release) {
        this.set('snapshot')
        return
      }
      this.releaseSlot = release
    }
    this.set('hls_connecting')
    const video = this.video
    video.onplaying = () => this.playing(gen)
    const url = this.hlsUrl()
    const { default: HlsJs } = await import('hls.js')
    if (gen !== this.gen) return
    if (!HlsJs.isSupported()) {
      // Safari 原生 HLS
      video.onerror = () => this.failed(gen, { code: 'hls_error', message: 'native hls error' })
      video.src = url
      play(video)
      return
    }
    const hls = new HlsJs({ lowLatencyMode: true, backBufferLength: 10 })
    this.hls = hls
    hls.on(HlsJs.Events.ERROR, (_, d) => {
      if (!d.fatal) return
      const status = d.response?.code
      // 播放列表返回 404：摄像头离线或已停用
      if (status === 404 && d.type === HlsJs.ErrorTypes.NETWORK_ERROR) {
        this.failed(gen, { code: 'camera_offline', message: d.details })
      } else {
        this.failed(gen, { code: 'hls_error', message: d.details })
      }
    })
    hls.loadSource(url)
    hls.attachMedia(video)
    play(video)
  }
}
