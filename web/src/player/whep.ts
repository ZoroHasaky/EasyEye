import { api, toApiError } from '@/api/client'
import type { Stream } from './caps'

const ICE_GATHER_MS = 1000

/** 从会话地址 /api/v1/media/whep/{sid} 中取出 sid。 */
export function sessionId(location: string | null): string | undefined {
  const m = location?.match(/\/media\/whep\/([^/?#]+)$/)
  return m?.[1] ? decodeURIComponent(m[1]) : undefined
}

function gathered(pc: RTCPeerConnection): Promise<void> {
  if (pc.iceGatheringState === 'complete') return Promise.resolve()
  return new Promise((resolve) => {
    const done = () => {
      clearTimeout(timer)
      pc.removeEventListener('icegatheringstatechange', check)
      resolve()
    }
    const check = () => pc.iceGatheringState === 'complete' && done()
    const timer = setTimeout(done, ICE_GATHER_MS)
    pc.addEventListener('icegatheringstatechange', check)
  })
}

/**
 * WHEP 客户端（docs/05 §2.3）：只收不发，等待 ICE 收集完成（最多 1 秒）后提交 offer。
 * 接口出错时抛出 ApiError；RTCPeerConnection 不可用时抛出异常，由调用方改用 LL-HLS。
 */
export class WhepSession {
  readonly pc: RTCPeerConnection
  private sid?: string

  constructor() {
    this.pc = new RTCPeerConnection()
  }

  async start(id: number, stream: Stream, onStream: (s: MediaStream) => void): Promise<void> {
    const pc = this.pc
    pc.addTransceiver('video', { direction: 'recvonly' })
    pc.addTransceiver('audio', { direction: 'recvonly' })
    pc.ontrack = (ev) => {
      const s = ev.streams[0] ?? new MediaStream([ev.track])
      onStream(s)
    }
    await pc.setLocalDescription(await pc.createOffer())
    await gathered(pc)
    const sdp = pc.localDescription?.sdp ?? ''
    const { data, error, response } = await api.POST('/media/cameras/{id}/{stream}/whep', {
      params: { path: { id, stream } },
      body: sdp,
      bodySerializer: (b: string) => b,
      headers: { 'Content-Type': 'application/sdp' },
      parseAs: 'text',
    })
    if (error !== undefined || data === undefined) throw toApiError(error)
    this.sid = sessionId(response.headers.get('Location'))
    await pc.setRemoteDescription({ type: 'answer', sdp: data })
  }

  /** 关闭连接，并通知服务端结束会话（失败时服务端在 ICE 断开后自行清理）。 */
  close() {
    this.pc.ontrack = null
    this.pc.onconnectionstatechange = null
    this.pc.close()
    if (this.sid) {
      void api.DELETE('/media/whep/{sid}', { params: { path: { sid: this.sid } } }).catch(() => undefined)
      this.sid = undefined
    }
  }
}
