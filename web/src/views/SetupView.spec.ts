import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { adminUser, apiError, json, mockApi, mountView, systemInfo, type Handler } from '@/test/utils'
import SetupView from './SetupView.vue'

const status = (over: Record<string, unknown> = {}) =>
  json(200, {
    setupRequired: true,
    codeLocked: false,
    recordingsDir: '/recordings',
    defaultTimezone: 'Asia/Shanghai',
    storage: { totalBytes: 4 * 1024 ** 4, freeBytes: 3.5 * 1024 ** 4 },
    ...over,
  })

function routes(over: Record<string, Handler> = {}): Record<string, Handler> {
  return {
    'GET /setup/status': () => status(),
    'POST /setup': () => new Response(null, { status: 204 }),
    'GET /system/info': () => json(200, systemInfo()),
    'POST /auth/login': () => json(200, { user: adminUser }),
    ...over,
  }
}

async function click(w: VueWrapper, selector: string) {
  // 三个步骤的表单都在页面上（v-show），只点当前可见的那个
  const el = w
    .findAll(selector)
    .find((b) => (b.element as HTMLElement).closest('form')?.style.display !== 'none')
  if (!el) throw new Error(`no visible ${selector}`)
  await el.trigger('click')
  await flushPromises()
}

async function fillAll(w: VueWrapper, code = 'abcd-2345') {
  await w.get('[data-test="code"] input').setValue(code)
  await click(w, '[data-test="next"]')
  await w.get('[data-test="username"] input').setValue(' Admin ')
  await w.get('[data-test="display-name"] input').setValue('爸爸')
  await w.get('[data-test="password"] input').setValue('kitchen-window-42')
  await w.get('[data-test="confirm"] input').setValue('kitchen-window-42')
  await click(w, '[data-test="next"]')
  await w.get('[data-test="server-name"] input').setValue('我的家')
}

const errorText = (w: VueWrapper) => w.find('[data-test="error"]').text()

describe('SetupView', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('creates the admin, logs in and opens the live view', async () => {
    const calls = mockApi(routes())
    const { wrapper, router } = await mountView(SetupView, '/setup')
    await fillAll(wrapper)
    expect(wrapper.get('[data-test="recordings-dir"]').text()).toBe('/recordings')
    expect(wrapper.get('[data-test="capacity"]').text()).toBe('总容量 4.0 TB，可用 3.5 TB')
    expect(wrapper.find('[data-test="low-space"]').exists()).toBe(false)
    await click(wrapper, '[data-test="submit"]')

    const setup = calls.find((r) => r.url.endsWith('/setup') && r.method === 'POST')
    expect(await setup?.json()).toEqual({
      setupCode: 'ABCD2345',
      username: 'admin',
      displayName: '爸爸',
      password: 'kitchen-window-42',
      serverName: '我的家',
      timezone: 'Asia/Shanghai',
    })
    expect(calls.some((r) => r.url.endsWith('/auth/login'))).toBe(true)
    expect(router.currentRoute.value.name).toBe('live')
  })

  it('validates each step before moving on', async () => {
    mockApi(routes())
    const { wrapper } = await mountView(SetupView, '/setup')
    await wrapper.get('[data-test="code"] input').setValue('abc')
    await click(wrapper, '[data-test="next"]')
    expect(errorText(wrapper)).toBe('请输入 8 位初始化码')

    await wrapper.get('[data-test="code"] input').setValue('ABCD2345')
    await click(wrapper, '[data-test="next"]')
    await wrapper.get('[data-test="username"] input').setValue('admin')
    await wrapper.get('[data-test="password"] input').setValue('kitchen-window-42')
    await wrapper.get('[data-test="confirm"] input').setValue('kitchen-window-43')
    await click(wrapper, '[data-test="next"]')
    expect(errorText(wrapper)).toBe('两次输入的密码不一致')

    await wrapper.get('[data-test="password"] input').setValue('Admin')
    await click(wrapper, '[data-test="next"]')
    expect(errorText(wrapper)).toBe('密码至少 8 位')
  })

  it('goes back to the code step when the server rejects the code', async () => {
    mockApi(routes({ 'POST /setup': () => apiError(400, 'setup_code_invalid', { remainingAttempts: 7 }) }))
    const { wrapper, router } = await mountView(SetupView, '/setup')
    await fillAll(wrapper, 'ZZZZ-ZZZZ')
    await click(wrapper, '[data-test="submit"]')
    expect(errorText(wrapper)).toBe('初始化码不正确，还可以再试 7 次')
    expect(wrapper.get('[data-test="code"] input').isVisible()).toBe(true)
    expect(router.currentRoute.value.name).toBe('setup')
  })

  it('shows the weak password reason on the admin step', async () => {
    mockApi(routes({ 'POST /setup': () => apiError(400, 'weak_password', { reason: 'common' }) }))
    const { wrapper } = await mountView(SetupView, '/setup')
    await fillAll(wrapper)
    await click(wrapper, '[data-test="submit"]')
    expect(errorText(wrapper)).toBe('这个密码太常见，容易被猜中，请换一个')
    expect(wrapper.get('[data-test="password"] input').isVisible()).toBe(true)
  })

  it('warns about low space and a locked code', async () => {
    mockApi(
      routes({
        'GET /setup/status': () =>
          status({ codeLocked: true, storage: { totalBytes: 100 * 1024 ** 3, freeBytes: 20 * 1024 ** 3 } }),
      }),
    )
    const { wrapper } = await mountView(SetupView, '/setup')
    expect(errorText(wrapper)).toContain('已经作废')
    expect(wrapper.get('[data-test="code"] input').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-test="low-space"]').exists()).toBe(true)
  })

  it('goes to the login page when already set up', async () => {
    mockApi(routes({ 'GET /setup/status': () => json(200, { setupRequired: false }) }))
    const { router } = await mountView(SetupView, '/setup')
    expect(router.currentRoute.value.name).toBe('login')
  })
})
