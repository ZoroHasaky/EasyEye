import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useSessionStore } from '@/stores/session'
import { adminUser, camera, json, mockApi, mountView } from '@/test/utils'
import LiveView from './LiveView.vue'

// 播放器的连接逻辑在 player/controller.spec.ts 中测试，这里不创建 WebRTC 连接
beforeEach(() => {
  vi.stubGlobal('RTCPeerConnection', undefined)
  localStorage.clear()
})
afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

const rooms = [
  { id: 10, name: '门口', sort: 0 },
  { id: 11, name: '客厅', sort: 1 },
]

function api(cams: unknown[]) {
  return mockApi({
    'GET /cameras': () => json(200, cams),
    'GET /rooms': () => json(200, rooms),
  })
}

async function mountLive(path = '/live', role = 'admin') {
  const m = await mountView(LiveView, path)
  useSessionStore(m.pinia).user = { ...adminUser, role } as never
  await flushPromises()
  return m
}

describe('LiveView', () => {
  it('invites the admin to add a camera when there are none', async () => {
    api([])
    const { wrapper } = await mountLive()
    expect(wrapper.get('[data-test="empty"]').text()).toContain('还没有添加摄像头')
    expect(wrapper.find('a[href="/cameras?add=1"]').exists()).toBe(true)
  })

  it('shows enabled cameras in the grid and keeps the layout', async () => {
    api([
      camera(1, { roomId: 10 }),
      camera(2, {
        roomId: 11,
        status: { online: false, subOnline: false, recording: false, bitrateKbps: 0, viewers: 0 },
      }),
      camera(3, { enabled: false, status: undefined }),
    ])
    const { wrapper } = await mountLive()
    expect(wrapper.get('[data-test="online-count"]').text()).toBe('1 / 3 在线')
    expect(wrapper.find('[data-test="tile-1"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="tile-2"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="tile-3"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="side-3"]').text()).toContain('已停用')

    await wrapper.get('[data-test="layout-1"]').trigger('click')
    expect(localStorage.getItem('easyeye.live.layout')).toBe('1')
    expect(wrapper.findAll('[data-test^="tile-"]')).toHaveLength(1)

    // 按房间筛选
    await wrapper.get('[data-test="layout-4"]').trigger('click')
    await wrapper.get('[data-test="room-11"]').trigger('click')
    expect(wrapper.findAll('[data-test^="tile-"]').map((w) => w.attributes('data-test'))).toEqual(['tile-2'])
  })

  it('opens a single view with the main stream and goes back', async () => {
    api([camera(1), camera(2)])
    const { wrapper, router } = await mountLive()
    await wrapper.get('[data-test="tile-2"]').trigger('dblclick')
    await flushPromises()
    expect(router.currentRoute.value.query.camera).toBe('2')
    expect(wrapper.find('[data-test="single"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="stream-main"]').classes()).toContain('n-button--primary-type')

    await wrapper.get('[data-test="stream-sub"]').trigger('click')
    expect(wrapper.get('[data-test="stream-sub"]').classes()).toContain('n-button--primary-type')

    await wrapper.get('[data-test="back"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.camera).toBeUndefined()
    expect(wrapper.find('[data-test="tile-1"]').exists()).toBe(true)
  })

  it('opens the single view from the address', async () => {
    const noSub = {
      subUrl: '',
      streamInfo: { main: camera(2).streamInfo.main },
      status: { online: true, subOnline: false, recording: true, bitrateKbps: 2000, viewers: 0 },
    }
    api([camera(1), camera(2, noSub)])
    const { wrapper } = await mountLive('/live?camera=2')
    expect(wrapper.find('[data-test="single"]').exists()).toBe(true)
    // 没有子码流时不显示码流切换
    expect(wrapper.find('[data-test="stream-sub"]').exists()).toBe(false)
  })

  it('tells members without cameras to ask the admin', async () => {
    api([])
    const { wrapper } = await mountLive('/live', 'member')
    expect(wrapper.text()).toContain('管理员还没有给你分配摄像头')
    expect(wrapper.find('a[href="/cameras?add=1"]').exists()).toBe(false)
  })
})
