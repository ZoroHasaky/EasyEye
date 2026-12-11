import type { components } from '@/api/schema'

type Camera = components['schemas']['Camera']
export type Stream = 'main' | 'sub'
type Codec = components['schemas']['VideoInfo']['codec']

// 浏览器能力检测（docs/05 §2.3）。每次调用时重新检测：防 WebRTC 泄漏的扩展会在页面加载后才删除 RTCPeerConnection。

export function webrtcAvailable(): boolean {
  return typeof globalThis.RTCPeerConnection === 'function'
}

const MSE_TYPES: Record<Codec, string> = {
  H264: 'video/mp4; codecs="avc1.640028"',
  H265: 'video/mp4; codecs="hvc1.1.6.L120.90"',
}

export function webrtcCanDecode(codec: Codec): boolean {
  if (codec === 'H264') return true
  const caps = globalThis.RTCRtpReceiver?.getCapabilities?.('video')
  return !!caps?.codecs.some((c) => /^video\/(H265|HEVC)$/i.test(c.mimeType))
}

export function hlsCanDecode(codec: Codec): boolean {
  const type = MSE_TYPES[codec]
  // iPhone 上只有 ManagedMediaSource
  const g = globalThis as { MediaSource?: typeof MediaSource; ManagedMediaSource?: typeof MediaSource }
  for (const ms of [g.MediaSource, g.ManagedMediaSource]) {
    if (ms?.isTypeSupported?.(type)) return true
  }
  if (typeof document === 'undefined') return false
  // 不支持 MSE 的 Safari 用原生 HLS 播放
  const v = document.createElement('video')
  return !!v.canPlayType('application/vnd.apple.mpegurl') && !!v.canPlayType(type)
}

export interface Plan {
  stream: Stream
  /** 编码只有 LL-HLS 能播（例如 H.265 而 WebRTC 不支持） */
  hlsOnly: boolean
  /** 主码流是 H.265 且不支持，已改用子码流 */
  h265Fallback: boolean
  /** 两路码流都无法解码 */
  unsupported: boolean
}

function codecOf(c: Camera, s: Stream): Codec | undefined {
  return c.streamInfo[s]?.video?.codec
}

/**
 * 摄像头是否配置了子码流。按配置判断，不看实时状态：刚添加时子码流要几秒才在线，按状态判断会先播主码流再切换。
 * 成员看不到地址，按连接测试的结果判断；都没有时按有处理，请求失败后自动重试。
 */
export function hasSub(c: Camera): boolean {
  if (c.subUrl !== undefined) return c.subUrl !== ''
  if (c.streamInfo.main) return !!c.streamInfo.sub
  return true
}

/** 根据摄像头的编码信息决定播放哪一路码流、用什么方式（docs/05 §1.2 编码检查）。 */
export function planPlayback(c: Camera, wanted: Stream): Plan {
  let stream: Stream = wanted === 'sub' && !hasSub(c) ? 'main' : wanted
  const check = (s: Stream) => {
    const codec = codecOf(c, s)
    if (!codec) return { ok: true, hlsOnly: false } // 没有测试结果时直接尝试
    const rtc = webrtcCanDecode(codec)
    return { ok: rtc || hlsCanDecode(codec), hlsOnly: !rtc }
  }
  let r = check(stream)
  let h265Fallback = false
  if (!r.ok && stream === 'main' && codecOf(c, 'main') === 'H265' && hasSub(c)) {
    const sub = check('sub')
    if (sub.ok) {
      stream = 'sub'
      r = sub
      h265Fallback = true
    }
  }
  return { stream, hlsOnly: r.hlsOnly, h265Fallback, unsupported: !r.ok }
}

/** 页面是否通过 HTTP/2 或 HTTP/3 加载。是的话 LL-HLS 不受浏览器每个主机 6 个连接的限制。 */
export function multiplexed(): boolean {
  const nav = globalThis.performance?.getEntriesByType?.('navigation')[0] as
    PerformanceNavigationTiming | undefined
  return !!nav && /^(h2|h3)/.test(nav.nextHopProtocol)
}
