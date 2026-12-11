import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { adminUser, apiError, camera, json, mockApi, mountView, systemInfo } from '@/test/utils'
import { useSessionStore } from '@/stores/session'
import InviteView from './InviteView.vue'
import MembersView from './MembersView.vue'

afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)
async function click(sel: string) {
  $(sel)!.click()
  await flushPromises()
}
async function type(sel: string, value: string) {
  const el = $(`${sel} input`) as HTMLInputElement
  el.value = value
  el.dispatchEvent(new Event('input'))
  await flushPromises()
}

const kid = {
  id: 2,
  username: 'kid',
  displayName: '孩子',
  role: 'member',
  disabled: false,
  createdAt: '2026-12-11T00:00:00Z',
  permissions: [{ cameraId: 1, live: true, playback: false }],
}

describe('MembersView', () => {
  it('lists members with their permissions and edits them', async () => {
    let members = [{ ...adminUser, disabled: false, createdAt: '2026-12-10T00:00:00Z', permissions: [] }, kid]
    const calls = mockApi({
      'GET /users': () => json(200, members),
      'GET /invites': () => json(200, []),
      'GET /cameras': () => json(200, [camera(1, { name: '门口' }), camera(2, { name: '客厅' })]),
      'GET /rooms': () => json(200, []),
      'PUT /users/2/permissions': async (req) => {
        const body = await req.json()
        members = [members[0]!, { ...kid, permissions: body.permissions }]
        return json(200, members[1])
      },
      'PATCH /users/2': () => json(200, { ...kid, disabled: true }),
    })
    const { pinia } = await mountView(MembersView, '/members')
    useSessionStore(pinia).user = adminUser as never
    await flushPromises()
    expect($('[data-test="perms-kid"]')?.textContent).toBe('门口（实时预览）')
    expect($('[data-test="perms-admin"]')?.textContent).toBe('全部摄像头')

    // 给客厅加上预览和回放
    await click('[data-test="edit-perms-kid"]')
    await click('[data-test="perm-live-2"]')
    await click('[data-test="perm-playback-2"]')
    await click('[data-test="save-perms"]')
    const put = calls.find((c) => c.method === 'PUT')
    expect(await put?.json()).toEqual({
      permissions: [
        { cameraId: 1, live: true, playback: false },
        { cameraId: 2, live: true, playback: true },
      ],
    })
    expect($('[data-test="perms-kid"]')?.textContent).toContain('客厅（实时预览、录像回放）')

    // 停用：发请求后重新加载列表
    const before = calls.filter((c) => c.url.endsWith('/users')).length
    await click('[data-test="toggle-kid"]')
    const patch = calls.find((c) => c.method === 'PATCH')
    expect(await patch?.json()).toEqual({ disabled: true })
    expect(calls.filter((c) => c.url.endsWith('/users')).length).toBe(before + 1)
  })

  it('creates an invite and shows its QR code and link', async () => {
    mockApi({
      'GET /users': () => json(200, []),
      'GET /invites': () => json(200, []),
      'GET /cameras': () => json(200, [camera(1, { name: '门口' })]),
      'GET /rooms': () => json(200, []),
      'POST /invites': () =>
        json(201, {
          id: 9,
          code: 'abc_DEF-123',
          createdAt: '2026-12-11T10:00:00Z',
          expiresAt: '2026-12-12T10:00:00Z',
          status: 'pending',
          permissions: [{ cameraId: 1, live: true, playback: true }],
        }),
    })
    const { pinia } = await mountView(MembersView, '/members')
    useSessionStore(pinia).info = systemInfo({ fingerprint: 'ab'.repeat(32) }) as never
    await click('[data-test="new-invite"]')
    await click('[data-test="create-invite"]')
    expect($('[data-test="invite-created"] [data-test="qr"]')).not.toBeNull()
    const link = ($('[data-test="invite-link"] input') as HTMLInputElement).value
    expect(link).toBe(`${location.origin}/invite/abc_DEF-123?fp=${'ab'.repeat(32)}`)
  })
})

describe('InviteView', () => {
  it('checks the invite without using it, then registers in the browser', async () => {
    const calls = mockApi({
      'POST /invites/check': () => json(200, { serverName: '我的家', expiresAt: '2026-12-12T10:00:00Z' }),
      'POST /invites/accept': () =>
        json(200, { user: { id: 3, username: 'grandma', displayName: '奶奶', role: 'member' } }),
    })
    const { router } = await mountView(InviteView, '/invite/abc')
    // mountView 的路由没有 :code 参数，直接看页面加载时发出的请求
    expect($('[data-test="invite-page"]')?.textContent).toContain('加入“我的家”')
    expect(calls.filter((c) => c.url.endsWith('/invites/accept'))).toHaveLength(0)
    await click('[data-test="invite-browser"]')
    await type('[data-test="invite-username"]', 'grandma')
    await type('[data-test="invite-password"]', 'sunny-garden-42')
    await click('[data-test="invite-submit"]')
    const accept = calls.find((c) => c.url.endsWith('/invites/accept'))
    expect(await accept?.json()).toMatchObject({
      username: 'grandma',
      password: 'sunny-garden-42',
      client: 'web',
    })
    expect(router.currentRoute.value.name).toBe('live')
  })

  it('explains an invalid invite', async () => {
    mockApi({ 'POST /invites/check': () => apiError(404, 'invite_invalid') })
    await mountView(InviteView, '/invite/nope')
    expect($('[data-test="invite-invalid"]')?.textContent).toContain('邀请无效')
  })
})
