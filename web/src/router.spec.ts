import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { adminUser, apiError, json, mockApi, systemInfo } from '@/test/utils'
import { createAppRouter, guard, safeRedirect } from './router'

const to = (name: string, opts: { query?: Record<string, unknown>; public?: boolean } = {}) => ({
  name,
  fullPath: `/${name}`,
  meta: {
    public: opts.public ?? (name === 'login' || name === 'setup'),
    admin: name === 'cameras' || name === 'members' || name === 'system',
  },
  query: opts.query ?? {},
})

describe('route guard', () => {
  beforeEach(() => setActivePinia(createPinia()))
  afterEach(() => vi.unstubAllGlobals())

  it('sends everything to the setup wizard before setup', async () => {
    mockApi({ 'GET /system/info': () => json(200, systemInfo({ setupRequired: true })) })
    expect(await guard(to('live'))).toEqual({ name: 'setup' })
    expect(await guard(to('login'))).toEqual({ name: 'setup' })
    expect(await guard(to('setup'))).toBe(true)
  })

  it('requires login and remembers where to go back', async () => {
    mockApi({
      'GET /system/info': () => json(200, systemInfo()),
      'GET /me': () => apiError(401, 'unauthorized'),
    })
    expect(await guard(to('live'))).toEqual({ name: 'login', query: { redirect: '/live' } })
    expect(await guard(to('login'))).toBe(true)
    expect(await guard(to('setup'))).toEqual({ name: 'login' })
  })

  it('skips the login page when already logged in', async () => {
    mockApi({
      'GET /system/info': () => json(200, systemInfo()),
      'GET /me': () => json(200, adminUser),
    })
    expect(await guard(to('live'))).toBe(true)
    expect(await guard(to('login', { query: { redirect: '/live?grid=4' } }))).toBe('/live?grid=4')
    expect(await guard(to('setup'))).toEqual({ name: 'live' })
  })

  it('keeps members out of admin pages', async () => {
    mockApi({
      'GET /system/info': () => json(200, systemInfo()),
      'GET /me': () => json(200, { ...adminUser, role: 'member' }),
    })
    expect(await guard(to('cameras'))).toEqual({ name: 'live' })
    expect(await guard(to('live'))).toBe(true)
    expect(await guard(to('members'))).toEqual({ name: 'live' })
    expect(await guard(to('system'))).toEqual({ name: 'live' })
  })

  it('marks the pages under “管理” as admin-only', () => {
    const routes = createAppRouter().getRoutes()
    const admin = (name: string) => routes.find((r) => r.name === name)?.meta.admin
    expect(['cameras', 'members', 'system'].map(admin)).toEqual([true, true, true])
    expect(['live', 'playback', 'account'].map(admin)).toEqual([undefined, undefined, undefined])
  })

  it('lets the page show the error when the server is unreachable', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    expect(await guard(to('live'))).toBe(true)
  })

  it('only redirects inside the site', () => {
    for (const bad of ['https://evil.example', '//evil.example', '/\\evil.example', 'live', undefined, 3]) {
      expect(safeRedirect(bad)).toEqual({ name: 'live' })
    }
    expect(safeRedirect('/live')).toBe('/live')
  })
})
