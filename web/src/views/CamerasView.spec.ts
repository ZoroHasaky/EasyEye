import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiError, camera, json, mockApi, mountView } from '@/test/utils'
import CamerasView from './CamerasView.vue'

afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

const h264 = { codec: 'H264', width: 2560, height: 1440, fps: 15, keyframeInterval: 4.2, bFrames: false }
const probeOk = {
  main: { ok: true, info: { video: h264, audio: { codec: 'G711A', sampleRate: 8000, channels: 1 } } },
  sub: { ok: true, info: { video: { ...h264, width: 640, height: 360 } } },
  hints: ['keyframe_interval_long'],
}

// 对话框挂在 body 上，不在 wrapper 内
const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)
async function type(sel: string, value: string) {
  const el = $(`${sel} input`) as HTMLInputElement
  el.value = value
  el.dispatchEvent(new Event('input'))
  await flushPromises()
}
async function click(sel: string) {
  $(sel)!.click()
  await flushPromises()
}

describe('CamerasView', () => {
  it('adds a camera after a successful probe and opens its preview', async () => {
    let cams: unknown[] = []
    const calls = mockApi({
      'GET /cameras': () => json(200, cams),
      'GET /rooms': () => json(200, [{ id: 10, name: '门口', sort: 0 }]),
      'GET /system/status': () => apiError(500, 'internal'),
      'POST /cameras/probe': () => json(200, probeOk),
      'POST /cameras': () => {
        cams = [camera(5, { name: '后门' })]
        return json(201, cams[0])
      },
    })
    const { router } = await mountView(CamerasView, '/cameras?add=1')
    expect($('[data-test="camera-dialog"]')).not.toBeNull()

    // 没填地址时不发请求
    await click('[data-test="next"]')
    expect($('[data-test="error"]')?.textContent).toContain('请填写主码流地址')

    await type('[data-test="main-url"]', 'rtsp://admin:secret@192.168.10.93/stream1')
    await type('[data-test="sub-url"]', 'rtsp://192.168.10.93/stream2')
    await click('[data-test="next"]')
    const probe = calls.find((c) => c.url.endsWith('/cameras/probe'))
    expect(await probe?.json()).toEqual({
      mainUrl: 'rtsp://admin:secret@192.168.10.93/stream1',
      subUrl: 'rtsp://192.168.10.93/stream2',
    })
    expect($('[data-test="probe-main"]')?.textContent).toContain('H.264 · 2560×1440 · 15 fps · 关键帧 4.2 秒')
    expect($('[data-test="hints"]')?.textContent).toContain('关键帧间隔超过 4 秒')

    await type('[data-test="name"]', '后门')
    await click('[data-test="submit"]')
    const create = calls.find((c) => c.method === 'POST' && c.url.endsWith('/cameras'))
    expect(await create?.json()).toMatchObject({
      name: '后门',
      roomId: 0,
      mainUrl: 'rtsp://admin:secret@192.168.10.93/stream1',
      subUrl: 'rtsp://192.168.10.93/stream2',
      recordEnabled: true,
      retentionDays: 7,
    })
    expect(router.currentRoute.value.fullPath).toBe('/live?camera=5')
  })

  it('stays on the first step and explains a failed probe', async () => {
    mockApi({
      'GET /cameras': () => json(200, []),
      'GET /rooms': () => json(200, []),
      'POST /cameras/probe': () =>
        json(200, { main: { ok: false, error: { code: 'camera_unauthorized', message: '' } }, hints: [] }),
    })
    await mountView(CamerasView, '/cameras?add=1')
    await type('[data-test="main-url"]', 'rtsp://192.168.10.93/stream1')
    await click('[data-test="next"]')
    expect($('[data-test="probe-main"]')?.textContent).toContain('用户名或密码错误')
    expect($('[data-test="name"]')).toBeNull()
  })

  it('shows URL validation errors in Chinese', async () => {
    mockApi({
      'GET /cameras': () => json(200, []),
      'GET /rooms': () => json(200, []),
      'POST /cameras/probe': () =>
        apiError(400, 'invalid_stream_url', { field: 'mainUrl', reason: 'internal_port' }),
    })
    await mountView(CamerasView, '/cameras?add=1')
    await type('[data-test="main-url"]', 'rtsp://127.0.0.1:18554/cam_1_main')
    await click('[data-test="next"]')
    expect($('[data-test="error"]')?.textContent).toBe('不能使用易家看自己的内部端口')
  })

  it('edits settings without resending the address or password', async () => {
    const calls = mockApi({
      'GET /cameras': () => json(200, [camera(1, { name: '门口' })]),
      'GET /rooms': () => json(200, []),
      'GET /system/status': () => json(200, { cameras: [] }),
      'PATCH /cameras/1': () => json(200, camera(1)),
    })
    const { wrapper } = await mountView(CamerasView, '/cameras')
    expect(wrapper.get('[data-test="row-1"]').text()).toContain('H.264 · 2560×1440')
    await wrapper.get('[data-test="edit-1"]').trigger('click')
    await flushPromises()
    expect(($('[data-test="password"] input') as HTMLInputElement).placeholder).toContain('已保存')
    await type('[data-test="name"]', '大门')
    await click('[data-test="submit"]')
    const patch = calls.find((c) => c.method === 'PATCH')
    const body = await patch?.json()
    expect(body).toMatchObject({ name: '大门', enabled: true, recordEnabled: true })
    expect(body).not.toHaveProperty('mainUrl')
    expect(body).not.toHaveProperty('password')
  })

  it('toggles recording from the list', async () => {
    const calls = mockApi({
      'GET /cameras': () => json(200, [camera(1)]),
      'GET /rooms': () => json(200, []),
      'PATCH /cameras/1': () => json(200, camera(1, { recordEnabled: false })),
    })
    const { wrapper } = await mountView(CamerasView, '/cameras')
    await wrapper.get('[data-test="record-1"]').trigger('click')
    await flushPromises()
    expect(await calls.find((c) => c.method === 'PATCH')?.json()).toEqual({ recordEnabled: false })
  })
})
