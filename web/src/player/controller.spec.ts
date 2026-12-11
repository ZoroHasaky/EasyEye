import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiError, mockApi } from '@/test/utils'
import { PlayerController, type PlayerState } from './controller'
import { hlsInUse } from './slots'

// 只模拟 WHEP 需要的部分：创建 offer、ICE 收集立即完成
class FakePC extends EventTarget {
  static created = 0
  iceGatheringState = 'complete'
  connectionState = 'new'
  localDescription?: { sdp: string }
  ontrack: ((ev: { streams: unknown[]; track: unknown }) => void) | null = null
  onconnectionstatechange: (() => void) | null = null
  closed = false
  constructor() {
    super()
    FakePC.created++
  }
  addTransceiver() {}
  async createOffer() {
    return { type: 'offer', sdp: 'v=0 offer' }
  }
  async setLocalDescription(d: { sdp: string }) {
    this.localDescription = d
  }
  async setRemoteDescription() {}
  close() {
    this.closed = true
  }
}

function video(): HTMLVideoElement {
  const v = document.createElement('video')
  v.play = vi.fn(async () => undefined)
  v.load = vi.fn()
  return v
}

function track(states: PlayerState[]) {
  return (s: { state: PlayerState }) => states.push(s.state)
}

describe('PlayerController', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    FakePC.created = 0
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('plays over WebRTC and ends the WHEP session on stop', async () => {
    vi.stubGlobal('RTCPeerConnection', FakePC)
    const calls = mockApi({
      'POST /media/cameras/1/main/whep': () =>
        new Response('v=0 answer', {
          status: 201,
          headers: { 'Content-Type': 'application/sdp', Location: '/api/v1/media/whep/abc' },
        }),
      'DELETE /media/whep/abc': () => new Response(null, { status: 200 }),
    })
    const states: PlayerState[] = []
    const v = video()
    const p = new PlayerController(v, {
      cameraId: 1,
      stream: 'main',
      firstFrameMs: 5000,
      onChange: track(states),
    })
    p.start()
    await vi.advanceTimersByTimeAsync(10)
    expect(calls[0]?.headers.get('Content-Type')).toBe('application/sdp')
    expect(await calls[0]?.text()).toBe('v=0 offer')
    v.dispatchEvent(new Event('playing'))
    expect(p.current).toBe('playing')
    // 第一帧已经出来，超时不再改用 LL-HLS
    await vi.advanceTimersByTimeAsync(6000)
    expect(p.current).toBe('playing')
    p.stop()
    await vi.advanceTimersByTimeAsync(10)
    expect(calls.map((c) => c.method)).toEqual(['POST', 'DELETE'])
    expect(states).toEqual(['webrtc_connecting', 'playing', 'idle'])
  })

  it('falls back to LL-HLS when WebRTC is unavailable', async () => {
    vi.stubGlobal('RTCPeerConnection', undefined)
    const changes: { state: PlayerState; fallback?: string }[] = []
    const v = video()
    const p = new PlayerController(v, {
      cameraId: 2,
      stream: 'sub',
      firstFrameMs: 5000,
      onChange: (s) => changes.push(s),
    })
    p.start()
    await vi.advanceTimersByTimeAsync(10)
    expect(changes.at(-1)).toMatchObject({ state: 'hls_connecting', fallback: 'webrtc_disabled' })
    // jsdom 没有 MediaSource，走原生 HLS（hls.js 是动态导入的）
    await vi.waitFor(() => expect(v.getAttribute('src')).toBe('/api/v1/media/cameras/2/sub/hls/index.m3u8'))
    p.stop()
  })

  it('switches to LL-HLS when no frame arrives in time', async () => {
    vi.stubGlobal('RTCPeerConnection', FakePC)
    mockApi({
      'POST /media/cameras/1/main/whep': () =>
        new Response('v=0 answer', { status: 201, headers: { Location: '/api/v1/media/whep/x' } }),
      'DELETE /media/whep/x': () => new Response(null, { status: 200 }),
    })
    const changes: { state: PlayerState; fallback?: string }[] = []
    const p = new PlayerController(video(), {
      cameraId: 1,
      stream: 'main',
      firstFrameMs: 5000,
      onChange: (s) => changes.push(s),
    })
    p.start()
    await vi.advanceTimersByTimeAsync(5010)
    expect(changes.at(-1)).toMatchObject({ state: 'hls_connecting', fallback: 'webrtc_failed' })
    // 之后的重连直接用 LL-HLS
    p.stop()
    p.start()
    await vi.advanceTimersByTimeAsync(10)
    expect(FakePC.created).toBe(1)
    p.stop()
  })

  it('retries an offline camera with backoff', async () => {
    vi.stubGlobal('RTCPeerConnection', FakePC)
    const calls = mockApi({ 'POST /media/cameras/3/main/whep': () => apiError(404, 'camera_offline') })
    const p = new PlayerController(video(), {
      cameraId: 3,
      stream: 'main',
      firstFrameMs: 5000,
      onChange: () => {},
    })
    p.start()
    await vi.advanceTimersByTimeAsync(10)
    expect(p.current).toBe('offline')
    // 1、2、4、8 秒后各重试一次，之后每 15 秒
    await vi.advanceTimersByTimeAsync(1_050)
    expect(calls).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(2_050 + 4_050 + 8_050)
    expect(calls).toHaveLength(5)
    await vi.advanceTimersByTimeAsync(14_000)
    expect(calls).toHaveLength(5)
    await vi.advanceTimersByTimeAsync(1_100)
    expect(calls).toHaveLength(6)
    p.stop()
  })

  it('limits LL-HLS tiles in the grid and shows snapshots for the rest', async () => {
    vi.stubGlobal('RTCPeerConnection', undefined)
    const players = [1, 2, 3].map(
      (id) =>
        new PlayerController(video(), {
          cameraId: id,
          stream: 'sub',
          grid: true,
          firstFrameMs: 5000,
          onChange: () => {},
        }),
    )
    players.forEach((p) => p.start())
    await vi.advanceTimersByTimeAsync(10)
    expect(players.map((p) => p.current)).toEqual(['hls_connecting', 'hls_connecting', 'snapshot'])
    expect(hlsInUse()).toBe(2)
    players.forEach((p) => p.stop())
    expect(hlsInUse()).toBe(0)
  })
})
