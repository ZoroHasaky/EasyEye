import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useCamerasStore } from '@/stores/cameras'
import { useSessionStore } from '@/stores/session'
import { adminUser, mountView, systemInfo } from '@/test/utils'
import AppLayout from './AppLayout.vue'

// 外壳挂载时会建立实时推送的连接，这里不需要真的连
beforeEach(() => {
  vi.stubGlobal(
    'WebSocket',
    class {
      close() {}
    },
  )
})
afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

async function mountShell(role: 'admin' | 'member', path = '/live') {
  const m = await mountView(AppLayout, path)
  const session = useSessionStore(m.pinia)
  session.info = systemInfo() as never
  session.user = { ...adminUser, role } as never
  await flushPromises()
  const labels = () => m.wrapper.findAll('.nav-item').map((a) => a.text())
  return { ...m, labels, cams: useCamerasStore(m.pinia) }
}

const warning = { level: 'warning', at: '2026-12-11T03:00:00Z', deletedBefore: '2026-12-01T00:00:00Z' }
const critical = { level: 'critical', at: '2026-12-11T03:00:00Z' }

describe('AppLayout', () => {
  it('gives members three entries and admins a fourth for management', async () => {
    const member = await mountShell('member')
    expect(member.labels()).toEqual(['实况', '回放', '我的'])
    expect(member.wrapper.get('[data-test="nav-live"]').attributes('aria-current')).toBe('page')

    // 管理下的三个页面都算在“管理”这一项里
    const admin = await mountShell('admin', '/members')
    expect(admin.labels()).toEqual(['实况', '回放', '管理', '我的'])
    expect(admin.wrapper.get('[data-test="nav-cameras"]').classes()).toContain('on')
    expect(admin.wrapper.get('[data-test="nav-live"]').classes()).not.toContain('on')
  })

  it('marks the management entry when storage is low, without a banner', async () => {
    const { wrapper, cams } = await mountShell('admin')
    expect(wrapper.find('.alert-desktop').exists()).toBe(false)

    cams.handle({ type: 'system.alert', data: warning } as never)
    await flushPromises()
    expect(wrapper.get('[data-test="nav-cameras"]').classes()).toContain('alert-desktop')
    // 手机上没有“管理”，圆点在“我的”上
    expect(wrapper.get('[data-test="nav-account"]').classes()).toContain('alert-phone')
    expect(wrapper.find('[data-test="storage-alert"]').exists()).toBe(false)

    cams.handle({ type: 'system.alert', data: { level: null } })
    await flushPromises()
    expect(wrapper.find('.alert-desktop').exists()).toBe(false)
  })

  it('tells the admin on every page when recording has stopped', async () => {
    const { wrapper, cams } = await mountShell('admin')
    cams.handle({ type: 'system.alert', data: critical } as never)
    await flushPromises()
    const banner = wrapper.get('[data-test="storage-alert"]')
    expect(banner.text()).toContain('录像盘已满，录像已暂停')
    expect(banner.find('a[href="/system"]').exists()).toBe(true)
  })

  it('does not show storage alerts to members', async () => {
    const { wrapper, cams } = await mountShell('member')
    cams.handle({ type: 'system.alert', data: critical } as never)
    await flushPromises()
    expect(wrapper.find('[data-test="storage-alert"]').exists()).toBe(false)
    expect(wrapper.find('.alert-phone').exists()).toBe(false)
  })
})
