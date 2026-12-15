import type Hls from 'hls.js'
import { api, toApiError, type ApiError } from '@/api/client'

/** 回放状态（docs/05 §2.4）。ended：播到最后，之后没有录像；no_recording：选的时刻及之后都没有录像。 */
export type PlaybackState =
  'idle' | 'loading' | 'playing' | 'paused' | 'waiting' | 'ended' | 'no_recording' | 'error'

export interface PlaybackWindow {
  start: number
  end: number
  playlist: string
  live: boolean
}

export interface PlaybackOptions {
  cameraId: number
  onChange(s: { state: PlaybackState; error?: ApiError }): void
}

export const SPEEDS = [0.5, 1, 2, 4] as const

/**
 * 回放一个摄像头的录像：按时刻请求回放窗口，用 hls.js（Safari 用原生 HLS）播放点播列表，
 * 播到窗口末尾时自动请求下一个窗口。与界面无关，只操作传入的 <video>。
 */
export class PlaybackController {
  private hls?: Hls
  private win?: PlaybackWindow
  private state: PlaybackState = 'idle'
  private gen = 0
  private rate = 1

  constructor(
    private readonly video: HTMLVideoElement,
    private readonly opts: PlaybackOptions,
  ) {
    video.addEventListener('playing', this.onPlaying)
    video.addEventListener('pause', this.onPause)
    video.addEventListener('waiting', this.onWaiting)
    video.addEventListener('ended', this.onEnded)
  }

  get current(): PlaybackState {
    return this.state
  }

  get window(): PlaybackWindow | undefined {
    return this.win
  }

  /** 当前播放到的实际时刻（毫秒）。没有在播放时返回 undefined。 */
  position(): number | undefined {
    const w = this.win
    if (!w) return undefined
    // hls.js 按列表中的 EXT-X-PROGRAM-DATE-TIME 换算，能跨过窗口内文件之间的小空隙
    const d = this.hls?.playingDate?.getTime()
    if (d && Number.isFinite(d)) return d
    return w.start + this.video.currentTime * 1000
  }

  /** 跳到某一时刻：在当前窗口内直接设置 currentTime，不在就请求新窗口。 */
  async seek(at: number): Promise<void> {
    const w = this.win
    if (w && this.state !== 'error' && at >= w.start && (at < w.end || (w.live && at <= Date.now()))) {
      this.video.currentTime = this.toPosition(at)
      if (this.video.paused) this.play()
      return
    }
    await this.open(at, false)
  }

  /** 从某一时刻重新请求窗口。删除录像后用：当前窗口里的文件可能已经不在了，不能在窗口内跳转（docs/05 §2.4）。 */
  async reload(at: number): Promise<void> {
    await this.open(at, false)
  }

  setRate(r: number) {
    this.rate = r
    this.video.defaultPlaybackRate = r
    this.video.playbackRate = r
  }

  toggle() {
    if (!this.win) return
    if (this.video.paused) this.play()
    else this.video.pause()
  }

  destroy() {
    this.gen++
    this.detach()
    this.win = undefined
    this.video.removeEventListener('playing', this.onPlaying)
    this.video.removeEventListener('pause', this.onPause)
    this.video.removeEventListener('waiting', this.onWaiting)
    this.video.removeEventListener('ended', this.onEnded)
  }

  private set(state: PlaybackState, error?: ApiError) {
    this.state = state
    this.opts.onChange({ state, error })
  }

  private play() {
    void Promise.resolve(this.video.play()).catch(() => undefined)
  }

  private onPlaying = () => this.set('playing')
  private onPause = () => {
    if (this.state === 'playing' || this.state === 'waiting') this.set('paused')
  }
  private onWaiting = () => {
    if (this.state === 'playing') this.set('waiting')
  }
  // 播到窗口末尾：以 windowEnd 请求下一个窗口（docs/03 §5.1）
  private onEnded = () => {
    const w = this.win
    if (w && !w.live) void this.open(w.end, true)
  }

  /** 把实际时刻换算成窗口内的播放位置。用 hls.js 解析出的每个分片的 PROGRAM-DATE-TIME，没有时按窗口开始换算。 */
  private toPosition(at: number): number {
    const w = this.win!
    const level = this.hls?.levels[Math.max(0, this.hls.currentLevel)]
    const frags = level?.details?.fragments ?? []
    let pos = (at - w.start) / 1000
    for (const f of frags) {
      if (f.programDateTime === null || f.programDateTime > at) break
      pos = f.start + Math.min(f.duration, (at - f.programDateTime) / 1000)
    }
    return Math.max(0, pos)
  }

  private detach() {
    this.hls?.destroy()
    this.hls = undefined
    this.video.onloadedmetadata = null
    if (this.video.getAttribute('src')) {
      this.video.removeAttribute('src')
      this.video.load()
    }
  }

  private async open(at: number, chained: boolean) {
    const gen = ++this.gen
    this.set('loading')
    const { data, error } = await api.GET('/cameras/{id}/playback', {
      params: { path: { id: this.opts.cameraId }, query: { at: new Date(at).toISOString() } },
    })
    if (gen !== this.gen) return
    if (error || !data) {
      const e = toApiError(error)
      if (e.code === 'no_recording') {
        // 接着播下一段时没有了，就停在末尾
        if (chained) this.set('ended')
        else {
          this.detach()
          this.win = undefined
          this.set('no_recording', e)
        }
        return
      }
      this.set('error', e)
      return
    }
    this.detach()
    const w: PlaybackWindow = {
      start: Date.parse(data.windowStart),
      end: Date.parse(data.windowEnd),
      playlist: data.playlist,
      live: data.live,
    }
    this.win = w
    await this.attach(gen, data.offset)
  }

  private async attach(gen: number, offset: number) {
    const video = this.video
    const url = this.win!.playlist
    const { default: HlsJs } = await import('hls.js')
    if (gen !== this.gen) return
    if (!HlsJs.isSupported()) {
      // Safari 原生 HLS
      video.onloadedmetadata = () => {
        video.onloadedmetadata = null
        video.currentTime = offset
        this.setRate(this.rate)
        this.play()
      }
      video.src = url
      return
    }
    const hls = new HlsJs({ startPosition: offset, maxBufferLength: 30 })
    this.hls = hls
    hls.on(HlsJs.Events.MANIFEST_PARSED, () => {
      if (gen !== this.gen) return
      this.setRate(this.rate)
      this.play()
    })
    hls.on(HlsJs.Events.ERROR, (_, d) => {
      if (!d.fatal || gen !== this.gen) return
      // 录像在播放期间被清理（404）等
      this.set('error', {
        code: d.response?.code === 404 ? 'not_found' : 'playback_error',
        message: d.details,
      })
    })
    hls.loadSource(url)
    hls.attachMedia(video)
  }
}
