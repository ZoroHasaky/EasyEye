import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import LiveView from './LiveView.vue'

function mockFetch(status: number, body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(
      async () =>
        new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }),
    ),
  )
}

describe('LiveView', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows server info from /system/info', async () => {
    mockFetch(200, { name: '我的家', version: '1.0.0', apiVersion: 1, setupRequired: true })
    const w = mount(LiveView)
    await flushPromises()
    expect(w.get('[data-test="name"]').text()).toBe('我的家')
    expect(w.text()).toContain('尚未初始化')
  })

  it('shows an error when the server is unreachable', async () => {
    mockFetch(500, { error: { code: 'internal', message: 'boom' } })
    const w = mount(LiveView)
    await flushPromises()
    expect(w.text()).toContain('无法连接服务器')
  })
})
