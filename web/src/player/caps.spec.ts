import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Camera } from '@/stores/cameras'
import { hasSub, planPlayback } from './caps'
import { screenshotName } from './screenshot'
import { sessionId } from './whep'

const video = (codec: 'H264' | 'H265') => ({
  video: { codec, width: 1920, height: 1080, fps: 15, keyframeInterval: 2, bFrames: false },
})

function cam(over: Partial<Camera> = {}): Camera {
  return {
    id: 1,
    name: '门口',
    roomId: 0,
    sort: 0,
    enabled: true,
    recordEnabled: true,
    recordAudio: true,
    retentionDays: 7,
    recordingsLimitBytes: 0,
    motionEnabled: true,
    motionSensitivity: 5,
    motionMasks: [],
    streamInfo: { main: video('H264'), sub: video('H264') },
    status: { online: true, subOnline: true, recording: true, bitrateKbps: 2000, viewers: 0 },
    ...over,
  }
}

describe('planPlayback', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('plays the requested stream', () => {
    expect(planPlayback(cam(), 'main')).toMatchObject({ stream: 'main', hlsOnly: false, unsupported: false })
    expect(planPlayback(cam(), 'sub').stream).toBe('sub')
  })

  it('uses the main stream when there is no sub stream', () => {
    const c = cam({ streamInfo: { main: video('H264') }, status: undefined })
    expect(hasSub(c)).toBe(false)
    expect(planPlayback(c, 'sub').stream).toBe('main')
    // 管理员看得到地址，按配置判断，不受子码流暂时离线影响
    const offline = { online: true, subOnline: false, recording: true, bitrateKbps: 0, viewers: 0 }
    expect(hasSub(cam({ subUrl: 'rtsp://x/sub', status: offline }))).toBe(true)
    expect(hasSub(cam({ subUrl: '' }))).toBe(false)
  })

  it('falls back to the sub stream for H.265 the browser cannot decode', () => {
    vi.stubGlobal('RTCRtpReceiver', { getCapabilities: () => ({ codecs: [{ mimeType: 'video/H264' }] }) })
    vi.stubGlobal('MediaSource', { isTypeSupported: (t: string) => t.includes('avc1') })
    const c = cam({ streamInfo: { main: video('H265'), sub: video('H264') } })
    expect(planPlayback(c, 'main')).toMatchObject({ stream: 'sub', h265Fallback: true, unsupported: false })
    const only = cam({ streamInfo: { main: video('H265') }, status: undefined })
    expect(planPlayback(only, 'main').unsupported).toBe(true)
  })

  it('uses LL-HLS for H.265 when only MSE can decode it', () => {
    vi.stubGlobal('RTCRtpReceiver', { getCapabilities: () => ({ codecs: [{ mimeType: 'video/H264' }] }) })
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true })
    const c = cam({ streamInfo: { main: video('H265'), sub: video('H264') } })
    expect(planPlayback(c, 'main')).toMatchObject({ stream: 'main', hlsOnly: true })
  })
})

describe('helpers', () => {
  it('names screenshots after the camera and local time', () => {
    expect(screenshotName('门口 / 走廊', new Date(2026, 11, 11, 8, 5, 3))).toBe(
      '门口_走廊_20261211-080503.png',
    )
  })

  it('extracts the WHEP session id', () => {
    expect(sessionId('/api/v1/media/whep/a1b2')).toBe('a1b2')
    expect(sessionId(null)).toBeUndefined()
    expect(sessionId('http://127.0.0.1:8889/cam/whep')).toBeUndefined()
  })
})
