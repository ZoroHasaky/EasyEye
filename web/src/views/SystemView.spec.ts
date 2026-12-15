import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useSessionStore } from '@/stores/session'
import { adminUser, camera, json, mockApi, mountView, type Handler } from '@/test/utils'
import SystemView from './SystemView.vue'

afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

const GB = 1024 ** 3
const status = (over: Record<string, unknown> = {}) => ({
  version: '1.0.0',
  uptimeSeconds: 18 * 86400 + 6 * 3600,
  timezone: 'Asia/Shanghai',
  cpuPercent: 14.2,
  memory: { totalBytes: 16 * GB, availableBytes: 12 * GB },
  mediaEngine: 'ok',
  recordingPaused: false,
  storage: {
    dir: '/recordings',
    totalBytes: 1000 * GB,
    freeBytes: 400 * GB,
    recordingsBytes: 500 * GB,
    thresholdBytes: 100 * GB,
  },
  cameras: [
    {
      id: 1,
      name: '入户门',
      enabled: true,
      status: { online: true, subOnline: true, recording: true, bitrateKbps: 2048, viewers: 1 },
      recordingsBytes: 300 * GB,
      oldestRecording: '2026-11-10T16:00:00Z',
      averageBitrateKbps: 2000,
      estimatedDays: 12.6,
    },
    {
      id: 2,
      name: '阳台',
      enabled: true,
      status: { online: false, subOnline: false, recording: false, bitrateKbps: 0, viewers: 0 },
    },
  ],
  ...over,
})

async function mountSystem(role = 'admin', body = status(), extra: Record<string, Handler> = {}) {
  const calls = mockApi({
    ...extra,
    'GET /system/status': () => json(200, body),
    'GET /cameras': () => json(200, [camera(1, { retentionDays: 30 }), camera(2)]),
    'GET /rooms': () => json(200, []),
  })
  const m = await mountView(SystemView, '/system')
  useSessionStore(m.pinia).user = { ...adminUser, role } as never
  await flushPromises()
  return { ...m, calls }
}

describe('SystemView', () => {
  it('shows storage, load and camera status to the admin', async () => {
    const { wrapper } = await mountSystem()
    expect(wrapper.get('[data-test="storage-card"]').text()).toContain('500 GB')
    // 估算天数比摄像头 1 的保留天数（30 天）短：提示
    expect(wrapper.get('[data-test="estimate"]').text()).toContain('只够保留约 12 天')
    expect(wrapper.get('[data-test="cpu-card"]').text()).toContain('14')
    expect(wrapper.get('[data-test="memory-card"]').text()).toContain('25')
    expect(wrapper.get('[data-test="uptime-card"]').text()).toContain('18 天 6 小时')
    const row = wrapper.get('[data-test="sys-row-1"]').text()
    expect(row).toContain('录像中')
    expect(row).toContain('2.0 Mbps')
    expect(row).toContain('1 人')
    expect(row).toContain('300 GB')
    // 最早录像按家庭时区显示
    expect(row).toContain('2026-11-11 00:00')
    expect(wrapper.get('[data-test="sys-row-2"]').text()).toContain('离线')
  })

  it('hides storage details from members', async () => {
    const body = status({ storage: undefined })
    const { wrapper } = await mountSystem('member', body)
    expect(wrapper.find('[data-test="storage-card"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('录像占用')
  })

  it('warns when recording is paused', async () => {
    const { wrapper } = await mountSystem(
      'admin',
      status({ recordingPaused: true, mediaEngine: 'unavailable' }),
    )
    expect(wrapper.get('[data-test="paused"]').text()).toContain('已暂停录像')
    expect(wrapper.get('[data-test="engine"]').text()).toBe('不可用')
  })
})

describe('storage settings', () => {
  const settings = {
    autoThresholdBytes: 100 * GB,
    effectiveThresholdBytes: 100 * GB,
    minThresholdBytes: GB,
    maxThresholdBytes: 500 * GB,
    minLimitBytes: GB,
    maxLimitBytes: 1000 * GB,
  }
  const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)!
  async function type(sel: string, value: string) {
    const input = $(sel) as HTMLInputElement
    input.value = value
    input.dispatchEvent(new Event('input'))
    input.dispatchEvent(new Event('blur'))
    await flushPromises()
  }

  it('lets the admin set a custom threshold', async () => {
    const { wrapper, calls } = await mountSystem('admin', status(), {
      'GET /system/storage': () => json(200, settings),
      'PUT /system/storage': () =>
        json(200, { ...settings, thresholdBytes: 5 * GB, effectiveThresholdBytes: 5 * GB }),
    })
    await wrapper.get('[data-test="change-storage"]').trigger('click')
    await flushPromises()
    expect($('[data-test="storage-dialog"]').textContent).toContain('自动（当前为 100 GB')
    $('[data-test="threshold-custom"] input').click()
    await flushPromises()
    await type('[data-test="threshold-gb"] input', '5')
    $('[data-test="storage-save"]').click()
    await flushPromises()
    const put = calls.find((c) => c.method === 'PUT')!
    expect(await put.json()).toEqual({ thresholdBytes: 5 * GB, limitBytes: null })
  })

  it('lets the admin limit the space recordings use', async () => {
    const { wrapper, calls } = await mountSystem('admin', status(), {
      'GET /system/storage': () => json(200, settings),
      'PUT /system/storage': () => json(200, { ...settings, limitBytes: 200 * GB }),
    })
    await wrapper.get('[data-test="change-storage"]').trigger('click')
    await flushPromises()
    $('[data-test="limit-custom"] input').click()
    await flushPromises()
    // 没有设置过时建议卷容量的 90%
    expect(($('[data-test="limit-gb"] input') as HTMLInputElement).value).toBe('900')
    await type('[data-test="limit-gb"] input', '200')
    $('[data-test="storage-save"]').click()
    await flushPromises()
    const put = calls.find((c) => c.method === 'PUT')!
    expect(await put.json()).toEqual({ thresholdBytes: null, limitBytes: 200 * GB })
  })

  it('shows the configured limit on the storage card', async () => {
    const body = status()
    const { wrapper } = await mountSystem(
      'admin',
      status({ storage: { ...body.storage, limitBytes: 200 * GB } }),
    )
    expect(wrapper.get('[data-test="storage-limit"]').text()).toContain('上限 200 GB')
  })

  // 删除录像（docs/03 §6.5）：按摄像头勾选，包括已删除的摄像头留下的；全选即删除所有录像
  it('deletes recordings by camera, including those of deleted cameras', async () => {
    const body = status()
    const { wrapper, calls } = await mountSystem(
      'admin',
      status({ storage: { ...body.storage, deletedCamerasBytes: 50 * GB } }),
      { 'POST /recordings/clear': () => json(200, { files: 30, bytes: 350 * GB, skipped: 1 }) },
    )
    expect(wrapper.get('[data-test="sys-row-deleted"]').text()).toContain('已删除的摄像头')
    expect(wrapper.get('[data-test="sys-row-deleted"]').text()).toContain('50.0 GB')

    await wrapper.get('[data-test="clear-recordings"]').trigger('click')
    await flushPromises()
    const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)
    expect($('[data-test="clear-row-1"]')?.textContent).toContain('300 GB')
    expect($('[data-test="clear-row-1"]')?.textContent).toContain('最早 2026-11-11 00:00')
    // 没有录像的摄像头不能选
    expect($('[data-test="clear-row-2"] .n-checkbox--disabled')).not.toBeNull()
    expect($('[data-test="clear-row-0"]')?.textContent).toContain('已删除的摄像头')

    $('[data-test="clear-all"]')!.click()
    await flushPromises()
    expect($('[data-test="clear-summary"]')?.textContent).toBe('已选 2 项 · 350 GB')
    $('[data-test="clear-delete"]')!.click()
    await flushPromises()
    expect($('.n-dialog')?.textContent).toContain('删除全部录像（350 GB）？删除后不能恢复。')
    ;[...document.body.querySelectorAll<HTMLElement>('.n-dialog__action button')].at(-1)!.click()
    await flushPromises()
    const req = calls.find((c) => c.url.endsWith('/recordings/clear'))
    expect(await req?.json()).toEqual({ cameraIds: [1], deletedCameras: true })
    expect(document.body.textContent).toContain('已删除 30 段录像，释放 350 GB')
  })
})
