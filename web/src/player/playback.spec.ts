import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiError, json, mockApi } from '@/test/utils'
import { PlaybackController, type PlaybackState } from './playback'

// jsdom 没有 MediaSource，hls.js 不可用，走原生 HLS 的分支：设置 video.src，loadedmetadata 后跳到偏移位置
function video(): HTMLVideoElement {
  const v = document.createElement('video')
  v.play = vi.fn(async () => undefined)
  v.pause = vi.fn()
  v.load = vi.fn()
  return v
}

const win = (start: string, end: string, first = 1, last = 1, offset = 0) => ({
  windowStart: start,
  windowEnd: end,
  offset,
  live: false,
  playlist: `/api/v1/media/cameras/1/vod/${first}-${last}/index.m3u8`,
})

describe('PlaybackController', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('opens the window containing the time and seeks to the offset', async () => {
    const calls = mockApi({
      'GET /cameras/1/playback': () =>
        json(200, win('2026-12-10T06:00:00Z', '2026-12-10T07:00:00Z', 1, 9, 120)),
    })
    const states: PlaybackState[] = []
    const v = video()
    const p = new PlaybackController(v, { cameraId: 1, onChange: (s) => states.push(s.state) })
    await p.seek(Date.parse('2026-12-10T06:02:00Z'))
    await vi.waitFor(() => expect(v.getAttribute('src')).toBe('/api/v1/media/cameras/1/vod/1-9/index.m3u8'))
    expect(new URL(calls[0]!.url).searchParams.get('at')).toBe('2026-12-10T06:02:00.000Z')
    v.dispatchEvent(new Event('loadedmetadata'))
    expect(v.currentTime).toBe(120)
    v.dispatchEvent(new Event('playing'))
    expect(p.current).toBe('playing')
    expect(p.position()).toBe(Date.parse('2026-12-10T06:02:00Z'))
    expect(states).toEqual(['loading', 'playing'])
    p.destroy()
  })

  it('seeks inside the current window without a new request', async () => {
    const calls = mockApi({
      'GET /cameras/1/playback': () => json(200, win('2026-12-10T06:00:00Z', '2026-12-10T07:00:00Z')),
    })
    const v = video()
    const p = new PlaybackController(v, { cameraId: 1, onChange: () => {} })
    await p.seek(Date.parse('2026-12-10T06:00:00Z'))
    await vi.waitFor(() => expect(v.getAttribute('src')).toBeTruthy())
    await p.seek(Date.parse('2026-12-10T06:30:00Z'))
    expect(calls).toHaveLength(1)
    expect(v.currentTime).toBe(1800)
    // 窗口之外：请求新窗口
    await p.seek(Date.parse('2026-12-10T08:00:00Z'))
    expect(calls).toHaveLength(2)
    // 删除录像后重新请求，即使时刻还在当前窗口内
    await p.reload(Date.parse('2026-12-10T06:30:00Z'))
    expect(calls).toHaveLength(3)
    p.destroy()
  })

  it('continues with the next window at the end and stops when there is none', async () => {
    let n = 0
    const calls = mockApi({
      'GET /cameras/1/playback': () =>
        ++n === 1
          ? json(200, win('2026-12-10T06:00:00Z', '2026-12-10T07:00:00Z'))
          : apiError(404, 'no_recording'),
    })
    const v = video()
    const p = new PlaybackController(v, { cameraId: 1, onChange: () => {} })
    await p.seek(Date.parse('2026-12-10T06:00:00Z'))
    await vi.waitFor(() => expect(v.getAttribute('src')).toBeTruthy())
    v.dispatchEvent(new Event('ended'))
    await vi.waitFor(() => expect(p.current).toBe('ended'))
    expect(new URL(calls[1]!.url).searchParams.get('at')).toBe('2026-12-10T07:00:00.000Z')
    p.destroy()
  })

  it('reports no recording when nothing is at or after the time', async () => {
    mockApi({ 'GET /cameras/1/playback': () => apiError(404, 'no_recording') })
    const p = new PlaybackController(video(), { cameraId: 1, onChange: () => {} })
    await p.seek(Date.now())
    expect(p.current).toBe('no_recording')
    expect(p.window).toBeUndefined()
  })

  it('keeps the playback rate across windows', async () => {
    mockApi({
      'GET /cameras/1/playback': () => json(200, win('2026-12-10T06:00:00Z', '2026-12-10T07:00:00Z')),
    })
    const v = video()
    const p = new PlaybackController(v, { cameraId: 1, onChange: () => {} })
    p.setRate(4)
    await p.seek(Date.parse('2026-12-10T06:00:00Z'))
    await vi.waitFor(() => expect(v.getAttribute('src')).toBeTruthy())
    v.dispatchEvent(new Event('loadedmetadata'))
    expect(v.playbackRate).toBe(4)
    p.destroy()
  })
})
