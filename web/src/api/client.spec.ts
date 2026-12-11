import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiError, json, mockApi } from '@/test/utils'
import { api, setUnauthorizedHandler, toApiError } from './client'

describe('api client', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    setUnauthorizedHandler(undefined)
    document.cookie = 'easyeye_csrf=; max-age=0'
  })

  it('sends the CSRF cookie value on unsafe methods only', async () => {
    document.cookie = 'easyeye_csrf=token%2B1'
    const calls = mockApi({
      'POST /auth/logout': () => new Response(null, { status: 204 }),
      'GET /me': () => json(200, {}),
    })
    await api.POST('/auth/logout')
    await api.GET('/me')
    expect(calls[0]?.headers.get('X-CSRF-Token')).toBe('token+1')
    expect(calls[1]?.headers.get('X-CSRF-Token')).toBeNull()
  })

  it('reports an expired session, but not a wrong password', async () => {
    const onUnauthorized = vi.fn()
    setUnauthorizedHandler(onUnauthorized)
    mockApi({
      'GET /me': () => apiError(401, 'unauthorized'),
      'POST /auth/login': () => apiError(401, 'invalid_credentials'),
    })
    await api.POST('/auth/login', { body: { username: 'a', password: 'b', client: 'web' } })
    expect(onUnauthorized).not.toHaveBeenCalled()
    await api.GET('/me')
    expect(onUnauthorized).toHaveBeenCalledOnce()
  })

  it('normalizes errors', () => {
    expect(toApiError({ error: { code: 'x', message: 'm' } }).code).toBe('x')
    expect(toApiError(new TypeError('Failed to fetch')).code).toBe('network')
    expect(toApiError({ error: undefined }).code).toBe('network')
  })
})
