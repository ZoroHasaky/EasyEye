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
    await click('[data-test="method-manual"] input')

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
    await click('[data-test="method-manual"] input')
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
    await click('[data-test="method-manual"] input')
    await type('[data-test="main-url"]', 'rtsp://127.0.0.1:18554/cam_1_main')
    await click('[data-test="next"]')
    expect($('[data-test="error"]')?.textContent).toBe('不能使用易家看自己的内部端口')
  })

  it('discovers a camera, reads its streams over ONVIF and adds it', async () => {
    let cams: unknown[] = []
    const calls = mockApi({
      'GET /cameras': () => json(200, cams),
      'GET /rooms': () => json(200, []),
      'GET /system/status': () => apiError(500, 'internal'),
      'POST /onvif/discover': () =>
        json(200, [
          { host: '192.168.10.91', port: 2020, name: 'TP-IPC', model: 'MODEL', added: true },
          { host: '192.168.10.93', port: 2020, name: 'TP-IPC', model: 'MODEL', added: false },
        ]),
      'POST /onvif/probe': () =>
        json(200, {
          port: 2020,
          manufacturer: 'TP-Link',
          model: 'TL-IPC44AW',
          firmware: '1.0.3',
          brand: 'tplink',
          main: {
            url: 'rtsp://192.168.10.93:554/stream1',
            codec: 'H264',
            width: 2560,
            height: 1440,
            fps: 15,
            profile: 'p1',
          },
          sub: {
            url: 'rtsp://192.168.10.93:554/stream2',
            codec: 'H264',
            width: 704,
            height: 576,
            fps: 15,
            profile: 'p2',
          },
          streams: [
            {
              url: 'rtsp://192.168.10.93:554/stream1',
              codec: 'H264',
              width: 2560,
              height: 1440,
              fps: 15,
              profile: 'p1',
            },
            {
              url: 'rtsp://192.168.10.93:554/stream2',
              codec: 'H264',
              width: 704,
              height: 576,
              fps: 15,
              profile: 'p2',
            },
          ],
        }),
      'POST /cameras/probe': () => json(200, probeOk),
      'POST /cameras': () => {
        cams = [camera(6, { name: '客厅' })]
        return json(201, cams[0])
      },
    })
    const { router } = await mountView(CamerasView, '/cameras?add=1')
    // 默认就是局域网发现，打开时自动搜索
    // 第 1 步只有“取消”：下一步由选择摄像头或读取码流触发
    expect($('[data-test="submit"]')).toBeNull()
    expect($('[data-test="next"]')).toBeNull()
    expect($('[data-test="found"]')?.textContent).toContain('192.168.10.93')
    expect($('[data-test="found-192.168.10.91"]')?.textContent).toContain('已添加')
    await click('[data-test="found-192.168.10.93"]')
    await type('[data-test="onvif-password"]', 'secret')
    await click('[data-test="onvif-read"]')
    const read = calls.find((c) => c.url.endsWith('/onvif/probe'))
    expect(await read?.json()).toEqual({
      host: '192.168.10.93',
      port: 2020,
      username: 'admin',
      password: 'secret',
    })
    expect($('[data-test="onvif-device"]')?.textContent).toContain('TP-Link TL-IPC44AW')

    // 用 ONVIF 读到的地址测试连接，进入设置
    await click('[data-test="onvif-use"]')
    const probe = calls.find((c) => c.url.endsWith('/cameras/probe'))
    expect(await probe?.json()).toEqual({
      mainUrl: 'rtsp://192.168.10.93:554/stream1',
      subUrl: 'rtsp://192.168.10.93:554/stream2',
      username: 'admin',
      password: 'secret',
    })
    await type('[data-test="name"]', '客厅')
    await click('[data-test="submit"]')
    const create = calls.find((c) => c.method === 'POST' && c.url.endsWith('/cameras'))
    expect(await create?.json()).toMatchObject({
      name: '客厅',
      mainUrl: 'rtsp://192.168.10.93:554/stream1',
      username: 'admin',
      password: 'secret',
      onvifPort: 2020,
      brand: 'tplink',
      model: 'TL-IPC44AW',
    })
    expect(router.currentRoute.value.fullPath).toBe('/live?camera=6')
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
    await type('[data-test="recordings-limit"]', '50')
    $('[data-test="recordings-limit"] input')!.dispatchEvent(new Event('blur'))
    await flushPromises()
    await click('[data-test="submit"]')
    const patch = calls.find((c) => c.method === 'PATCH')
    const body = await patch?.json()
    expect(body).toMatchObject({
      name: '大门',
      enabled: true,
      recordEnabled: true,
      recordingsLimitBytes: 50 * 1024 ** 3,
    })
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

  it('turns motion detection off from the list', async () => {
    const calls = mockApi({
      'GET /cameras': () => json(200, [camera(1)]),
      'GET /rooms': () => json(200, []),
      'PATCH /cameras/1': () => json(200, camera(1, { motionEnabled: false })),
    })
    const { wrapper } = await mountView(CamerasView, '/cameras')
    await wrapper.get('[data-test="motion-1"]').trigger('click')
    await flushPromises()
    expect(await calls.find((c) => c.method === 'PATCH')?.json()).toEqual({ motionEnabled: false })
  })

  it('reorders cameras by dragging a row', async () => {
    const calls = mockApi({
      'GET /cameras': () => json(200, [camera(1), camera(2), camera(3)]),
      'GET /rooms': () => json(200, []),
      'PUT /cameras/order': () => new Response(null, { status: 204 }),
    })
    const { wrapper } = await mountView(CamerasView, '/cameras')
    // 第三台拖到第一台的位置
    await wrapper.get('[data-test="row-3"]').trigger('dragstart')
    await wrapper.get('[data-test="row-1"]').trigger('dragover')
    expect(wrapper.get('[data-test="row-1"]').classes()).toContain('drop-before')
    await wrapper.get('[data-test="row-1"]').trigger('drop')
    await flushPromises()
    expect(await calls.find((c) => c.method === 'PUT')?.json()).toEqual({ ids: [3, 1, 2] })
  })

  // 手动删除录像（docs/03 §6.5）：“更多”里清空录像；删除摄像头时可以同时删除录像
  describe('recordings', () => {
    function api() {
      return mockApi({
        'GET /cameras': () => json(200, [camera(1, { name: '入户门' })]),
        'GET /rooms': () => json(200, []),
        'GET /system/status': () =>
          json(200, {
            version: '1.0.0',
            uptimeSeconds: 60,
            timezone: 'Asia/Shanghai',
            mediaEngine: 'ok',
            recordingPaused: false,
            cameras: [{ id: 1, name: '入户门', enabled: true, status: {}, recordingsBytes: 2 * 1024 ** 3 }],
          }),
        'POST /recordings/clear': () => json(200, { files: 8, bytes: 2 * 1024 ** 3, skipped: 1 }),
        'DELETE /cameras/1': () => new Response(null, { status: 204 }),
      })
    }
    async function more(label: string) {
      await click('[data-test="more-1"]')
      const item = [...document.body.querySelectorAll<HTMLElement>('.n-dropdown-option-body__label')].find(
        (e) => e.textContent === label,
      )
      item!.click()
      await flushPromises()
    }
    async function confirm(label: string) {
      const btn = [...document.body.querySelectorAll<HTMLElement>('.n-dialog__action button')].find((b) =>
        b.textContent?.includes(label),
      )
      btn!.click()
      await flushPromises()
    }

    it('clears the recordings of a camera', async () => {
      const calls = api()
      await mountView(CamerasView, '/cameras')
      await flushPromises()
      await more('清空录像')
      expect($('.n-dialog')?.textContent).toContain('删除“入户门”的全部录像（2.0 GB）？')
      await confirm('清空录像')
      const req = calls.find((c) => c.url.endsWith('/recordings/clear'))
      expect(await req?.json()).toEqual({ cameraIds: [1] })
      expect(document.body.textContent).toContain('已删除 8 段录像，释放 2.0 GB')
      expect(document.body.textContent).toContain('正在录制的那一段录完后才能删除')
    })

    it('deletes a camera together with its recordings when asked', async () => {
      const calls = api()
      await mountView(CamerasView, '/cameras')
      await flushPromises()
      await more('删除')
      const dialog = () => $('.n-dialog')?.textContent ?? ''
      expect(dialog()).toContain('删除“入户门”？')
      expect(dialog()).toContain('同时删除它的录像（2.0 GB）')
      expect(dialog()).toContain('不勾选时录像保留')
      await click('.n-dialog [data-test="delete-recordings"]')
      expect(dialog()).toContain('录像会一并删除，不能恢复。')
      await confirm('删除')
      const del = calls.find((c) => c.method === 'DELETE')
      expect(new URL(del!.url).searchParams.get('deleteRecordings')).toBe('true')
    })
  })
})
