import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useSessionStore } from '@/stores/session'
import { adminUser, camera, json, mockApi, mountView, type Handler } from '@/test/utils'
import PlaybackView from './PlaybackView.vue'

beforeEach(() => {
  // 固定“今天”，日历和时间轴才稳定。只伪造 Date，定时器照常
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-10T08:00:00Z') })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

function api(extra: Record<string, Handler> = {}) {
  return mockApi({
    ...extra,
    'GET /cameras': () => json(200, [camera(1, { name: '入户门' }), camera(2, { name: '客厅' })]),
    'GET /rooms': () => json(200, []),
    'GET /cameras/1/calendar': () =>
      json(200, { month: '2026-12', timezone: 'Asia/Shanghai', days: ['2026-12-09', '2026-12-10'] }),
    'GET /cameras/2/calendar': () =>
      json(200, { month: '2026-12', timezone: 'Asia/Shanghai', days: ['2026-12-10'] }),
    'GET /cameras/1/timeline': () =>
      json(200, {
        from: '2026-12-09T16:00:00Z',
        to: '2026-12-10T16:00:00Z',
        recordings: [{ start: '2026-12-09T22:00:00Z', end: '2026-12-10T08:00:00Z' }],
        motionEvents: [],
      }),
    'GET /cameras/2/timeline': () =>
      json(200, {
        from: '2026-12-09T16:00:00Z',
        to: '2026-12-10T16:00:00Z',
        recordings: [],
        motionEvents: [],
      }),
    'GET /cameras/1/playback': () =>
      json(200, {
        windowStart: '2026-12-09T22:00:00Z',
        windowEnd: '2026-12-09T23:00:00Z',
        offset: 0,
        live: false,
        playlist: '/api/v1/media/cameras/1/vod/1-9/index.m3u8',
      }),
    'GET /cameras/2/playback': () =>
      json(200, {
        windowStart: '2026-12-10T01:00:00Z',
        windowEnd: '2026-12-10T02:00:00Z',
        offset: 0,
        live: false,
        playlist: '/api/v1/media/cameras/2/vod/5-5/index.m3u8',
      }),
  })
}

const query = (c: Request) => Object.fromEntries(new URL(c.url).searchParams)

describe('PlaybackView', () => {
  it('picks the first camera and loads the day in the home timezone', async () => {
    const calls = api()
    const { wrapper, router } = await mountView(PlaybackView, '/playback')
    await flushPromises()
    expect(router.currentRoute.value.params.cameraId).toBe('1')
    await flushPromises()
    // 今天按家庭时区（上海）是 12 月 10 日，范围是当地 0 点到次日 0 点
    // 每次请求都用家庭时区，包括第一次（设备时区可能不同，例如 CI 是 UTC）
    const tls = calls.filter((c) => c.url.includes('/cameras/1/timeline'))
    expect(tls.map(query)).toEqual([{ from: '2026-12-09T16:00:00.000Z', to: '2026-12-10T16:00:00.000Z' }])
    expect(wrapper.get('[data-test="day-title"]').text()).toBe('12月10日 周四 · 今天')
    expect(wrapper.text()).toContain('这一天共录像 10 小时 0 分')
    // 日历：有录像的日期可选
    expect(wrapper.get('[data-test="day-2026-12-09"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[data-test="day-2026-12-08"]').attributes('disabled')).toBeDefined()
    // 从这一天的开始请求回放
    const pbs = calls.filter((c) => c.url.includes('/cameras/1/playback'))
    expect(pbs.map((c) => query(c).at)).toEqual(['2026-12-09T16:00:00.000Z'])
  })

  it('opens another day from the calendar', async () => {
    const calls = api()
    const { wrapper, router } = await mountView(PlaybackView, '/playback/1')
    await flushPromises()
    await wrapper.get('[data-test="day-2026-12-09"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.date).toBe('2026-12-09')
    const tl = calls.filter((c) => c.url.includes('/timeline')).at(-1)!
    expect(query(tl).from).toBe('2026-12-08T16:00:00.000Z')
    const pb = calls.filter((c) => c.url.includes('/playback')).at(-1)!
    expect(query(pb).at).toBe('2026-12-08T16:00:00.000Z')
  })

  it('jumps between motion events, asking the server past the loaded day', async () => {
    const ev = (id: number, start: string, end: string) => ({ id, start, end, peak: 0.2, ongoing: false })
    const calls = mockApi({
      'GET /cameras': () => json(200, [camera(1, { name: '入户门' })]),
      'GET /rooms': () => json(200, []),
      'GET /cameras/1/calendar': () =>
        json(200, { month: '2026-12', timezone: 'Asia/Shanghai', days: ['2026-12-09', '2026-12-10'] }),
      'GET /cameras/1/timeline': () =>
        json(200, {
          from: '2026-12-09T16:00:00Z',
          to: '2026-12-10T16:00:00Z',
          recordings: [{ start: '2026-12-09T22:00:00Z', end: '2026-12-10T08:00:00Z' }],
          motionEvents: [ev(5, '2026-12-10T01:00:00Z', '2026-12-10T01:00:20Z')],
        }),
      'GET /cameras/1/playback': () =>
        json(200, {
          windowStart: '2026-12-09T22:00:00Z',
          windowEnd: '2026-12-09T23:00:00Z',
          offset: 0,
          live: false,
          playlist: '/api/v1/media/cameras/1/vod/1-9/index.m3u8',
        }),
      'GET /cameras/1/motion-events': (req) =>
        query(req).direction === 'backward'
          ? json(200, [ev(4, '2026-12-09T10:00:00Z', '2026-12-09T10:00:30Z')])
          : json(200, []),
    })
    const t = Date.parse('2026-12-10T00:30:00Z')
    const { wrapper, router } = await mountView(PlaybackView, `/playback/1?date=2026-12-10&t=${t}`)
    await flushPromises()
    expect(wrapper.get('[data-test="next-seg"]').text()).toContain('下一个移动')
    // 右侧列出这一天的移动片段：时刻按家庭时区，后面是时长
    const rows = wrapper.findAll('[data-test="motion-row"]')
    expect(rows.map((r) => r.text())).toEqual(['09:00 – 09:0020 秒'])
    expect(wrapper.get('[data-test="motion-list"]').text()).toContain('今天 1 段')
    // 下一个：这一天的时间轴上就有，跳到开始前 2 秒
    await wrapper.get('[data-test="next-seg"]').trigger('click')
    await flushPromises()
    const pb = calls.filter((c) => c.url.includes('/playback')).at(-1)!
    expect(query(pb).at).toBe('2026-12-10T00:59:58.000Z')
    // 上一个：这一天没有更早的，向服务端查询，跳到前一天
    await wrapper.get('[data-test="prev-seg"]').trigger('click')
    await flushPromises()
    const asked = calls.filter((c) => c.url.includes('/motion-events')).at(-1)!
    expect(query(asked).direction).toBe('backward')
    expect(router.currentRoute.value.query.date).toBe('2026-12-09')
    expect(router.currentRoute.value.query.t).toBe(String(Date.parse('2026-12-09T09:59:58Z')))
  })

  it('plays a motion event picked from the list and shows gaps between recordings', async () => {
    const ev = (id: number, start: string, end: string) => ({ id, start, end, peak: 0.2, ongoing: false })
    const calls = mockApi({
      'GET /cameras': () => json(200, [camera(1, { name: '入户门' })]),
      'GET /rooms': () => json(200, []),
      'GET /cameras/1/calendar': () =>
        json(200, { month: '2026-12', timezone: 'Asia/Shanghai', days: ['2026-12-10'] }),
      'GET /cameras/1/timeline': () =>
        json(200, {
          from: '2026-12-09T16:00:00Z',
          to: '2026-12-10T16:00:00Z',
          // 02:00～02:30（当地 10:00～10:30）之间没有录像
          recordings: [
            { start: '2026-12-09T22:00:00Z', end: '2026-12-10T02:00:00Z' },
            { start: '2026-12-10T02:30:00Z', end: '2026-12-10T08:00:00Z' },
          ],
          motionEvents: [
            ev(5, '2026-12-10T01:00:00Z', '2026-12-10T01:02:00Z'),
            ev(6, '2026-12-10T03:00:00Z', '2026-12-10T03:00:40Z'),
          ],
        }),
      'GET /cameras/1/playback': () =>
        json(200, {
          windowStart: '2026-12-09T22:00:00Z',
          windowEnd: '2026-12-09T23:00:00Z',
          offset: 0,
          live: false,
          playlist: '/api/v1/media/cameras/1/vod/1-9/index.m3u8',
        }),
    })
    const { wrapper } = await mountView(PlaybackView, '/playback/1?date=2026-12-10')
    await flushPromises()
    const list = wrapper.get('[data-test="motion-list"]')
    expect(list.findAll('[data-test="motion-row"], [data-test="motion-gap"]').map((r) => r.text())).toEqual([
      '09:00 – 09:022 分钟',
      '10:00 – 10:30 没有录像',
      '11:00 – 11:0040 秒',
    ])
    // 点一段：从开始前 2 秒播放
    await list.findAll('[data-test="motion-row"]')[1]!.trigger('click')
    await flushPromises()
    const pb = calls.filter((c) => c.url.includes('/playback')).at(-1)!
    expect(query(pb).at).toBe('2026-12-10T02:59:58.000Z')
  })

  it('keeps the time when switching cameras', async () => {
    const calls = api()
    const t = Date.parse('2026-12-10T01:30:00Z')
    const { wrapper, router } = await mountView(PlaybackView, `/playback/1?date=2026-12-10&t=${t}`)
    await flushPromises()
    expect(query(calls.find((c) => c.url.includes('/cameras/1/playback'))!).at).toBe(
      '2026-12-10T01:30:00.000Z',
    )
    await wrapper.get('[data-test="pb-cam-2"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.params.cameraId).toBe('2')
    expect(router.currentRoute.value.query.date).toBe('2026-12-10')
    await flushPromises()
    expect(calls.some((c) => c.url.includes('/cameras/2/playback'))).toBe(true)
    expect(wrapper.text()).toContain('这一天没有录像')
  })

  it('lets admins delete recording segments, then reloads the day', async () => {
    const calls = api({
      'GET /cameras/1/recordings': () =>
        json(200, [
          {
            id: 7,
            start: '2026-12-09T22:00:00Z',
            end: '2026-12-09T22:15:00Z',
            sizeBytes: 1024 ** 3,
            status: 'complete',
          },
        ]),
      'POST /cameras/1/recordings/delete': () => json(200, { files: 1, bytes: 1024 ** 3, skipped: 0 }),
    })
    const { wrapper, pinia } = await mountView(PlaybackView, '/playback/1')
    await flushPromises()
    // 成员看不到删除入口
    useSessionStore(pinia).user = { ...adminUser, role: 'member' } as never
    await flushPromises()
    expect(wrapper.find('[data-test="delete-recordings"]').exists()).toBe(false)

    useSessionStore(pinia).user = adminUser as never
    await flushPromises()
    await wrapper.get('[data-test="delete-recordings"]').trigger('click')
    await flushPromises()
    const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)!
    expect($('[data-test="rec-delete-dialog"]').textContent).toContain('入户门 · 12月10日 周四')
    // Vue 忽略时间戳不晚于处理函数挂上时刻的事件；时钟停住时，行上（捕获）之后的复选框收不到点击
    vi.setSystemTime(new Date('2026-12-10T08:00:05Z'))
    $('[data-test="rec-row-7"] .n-checkbox').click()
    await flushPromises()
    $('[data-test="rec-delete"]').click()
    await flushPromises()
    const timelines = calls.filter((c) => c.url.includes('/cameras/1/timeline')).length
    ;[...document.body.querySelectorAll<HTMLElement>('.n-dialog__action button')].at(-1)!.click()
    await flushPromises()
    expect(await calls.find((c) => c.method === 'POST')?.json()).toEqual({ ids: [7] })
    // 删除后重新加载时间轴
    expect(calls.filter((c) => c.url.includes('/cameras/1/timeline')).length).toBe(timelines + 1)
  })
})
