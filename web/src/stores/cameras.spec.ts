import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setUnauthorizedHandler } from '@/api/client'
import { camera, json, mockApi } from '@/test/utils'
import { useCamerasStore } from './cameras'

describe('cameras store', () => {
  beforeEach(() => setActivePinia(createPinia()))
  afterEach(() => {
    vi.unstubAllGlobals()
    setUnauthorizedHandler(undefined)
  })

  it('applies pushed status and alerts', async () => {
    mockApi({
      'GET /cameras': () => json(200, [camera(1), camera(2)]),
      'GET /rooms': () => json(200, []),
    })
    const s = useCamerasStore()
    await s.load()
    expect(s.onlineCount).toBe(2)
    s.handle({
      type: 'camera.status',
      data: {
        id: 2,
        status: { online: false, subOnline: false, recording: false, bitrateKbps: 0, viewers: 0 },
      },
    })
    expect(s.onlineCount).toBe(1)
    s.handle({ type: 'system.alert', data: { level: 'critical', at: '2026-12-11T03:00:00Z' } })
    expect(s.alert?.level).toBe('critical')
    s.handle({ type: 'system.alert', data: { level: null } })
    expect(s.alert).toBeUndefined()
  })

  it('expires the session when it is revoked elsewhere', () => {
    const expired = vi.fn()
    setUnauthorizedHandler(expired)
    useCamerasStore().handle({ type: 'session.revoked', data: {} })
    expect(expired).toHaveBeenCalled()
  })
})
