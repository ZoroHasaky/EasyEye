import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { json, mockApi, mountView } from '@/test/utils'
import RecordingDeleteDialog from './RecordingDeleteDialog.vue'

afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

const MB = 1024 ** 2
const file = (id: number, start: string, end: string, status = 'complete') => ({
  id,
  start,
  end,
  sizeBytes: 300 * MB,
  status,
})
// 12 月 10 日（上海）：前一天 23:50 开始、跨过零点的一段；06:00、06:15 两段（后一段损坏）；15:55 起正在录
const files = [
  file(11, '2026-12-09T15:50:00Z', '2026-12-09T16:05:00Z'),
  file(12, '2026-12-09T22:00:00Z', '2026-12-09T22:15:00Z'),
  file(13, '2026-12-09T22:15:00Z', '2026-12-09T22:30:00Z', 'damaged'),
  file(14, '2026-12-10T07:55:00Z', '2026-12-10T08:00:00Z', 'recording'),
]
const from = Date.parse('2026-12-09T16:00:00Z')

// 对话框挂在 body 上
const $ = (sel: string) => document.body.querySelector<HTMLElement>(sel)
const text = (sel: string) => $(sel)?.textContent ?? ''
async function check(sel: string, shiftKey = false) {
  const el = $(`[data-test="${sel}"]`)!
  const box = el.matches('.n-checkbox') ? el : el.querySelector('.n-checkbox')!
  box.dispatchEvent(new MouseEvent('click', { bubbles: true, shiftKey }))
  await flushPromises()
}
async function confirmDialog(label: string) {
  const btn = [...document.body.querySelectorAll<HTMLElement>('.n-dialog__action button')].find((b) =>
    b.textContent?.includes(label),
  )
  btn!.click()
  await flushPromises()
}

async function mountDialog(onDeleted = vi.fn()) {
  const calls = mockApi({
    'GET /cameras/1/recordings': () => json(200, files),
    'POST /cameras/1/recordings/delete': () => json(200, { files: 3, bytes: 900 * MB, skipped: 0 }),
  })
  const Host = defineComponent({
    render: () =>
      h(RecordingDeleteDialog, {
        show: true,
        cameraId: 1,
        cameraName: '入户门',
        from,
        to: from + 86_400_000,
        timeZone: 'Asia/Shanghai',
        position: Date.parse('2026-12-09T22:05:00Z'),
        motion: [{ start: Date.parse('2026-12-09T22:20:00Z'), end: Date.parse('2026-12-09T22:20:30Z') }],
        onDeleted,
      }),
  })
  await mountView(Host)
  await flushPromises()
  return calls
}

describe('RecordingDeleteDialog', () => {
  it('lists the day’s recording files and selects the one playing', async () => {
    const calls = await mountDialog()
    const q = Object.fromEntries(new URL(calls[0]!.url).searchParams)
    expect(q).toEqual({ from: '2026-12-09T16:00:00.000Z', to: '2026-12-10T16:00:00.000Z' })
    expect(text('[data-test="rec-row-11"]')).toContain('12月9日 23:50 – 00:05')
    expect(text('[data-test="rec-row-12"]')).toContain('06:00 – 06:15')
    expect(text('[data-test="rec-row-12"]')).toContain('正在播放')
    expect(text('[data-test="rec-row-13"]')).toContain('已损坏')
    expect(text('[data-test="rec-row-13"]')).toContain('有移动')
    expect(text('[data-test="rec-row-14"]')).toContain('15:55 – 现在')
    expect(text('[data-test="rec-row-14"]')).toContain('正在录制，录完后才能删除')
    expect($('[data-test="rec-row-14"] .n-checkbox--disabled')).not.toBeNull()
    expect(text('[data-test="rec-summary"]')).toBe('已选 1 段 · 300 MB · 06:00 – 06:15')
  })

  it('selects all or a range with Shift, and deletes after confirming', async () => {
    const onDeleted = vi.fn()
    const calls = await mountDialog(onDeleted)
    // 全选不包括正在录的那一段
    await check('rec-all')
    expect(text('[data-test="rec-summary"]')).toBe('已选 3 段 · 900 MB · 12月9日 23:50 – 06:30')
    await check('rec-all')
    expect(text('[data-test="rec-summary"]')).toBe('勾选要删除的录像段')
    // 点第一段，按住 Shift 点第三段：中间的一起选上
    await check('rec-row-11')
    await check('rec-row-13', true)
    expect(text('[data-test="rec-summary"]')).toContain('已选 3 段')

    $('[data-test="rec-delete"]')!.click()
    await flushPromises()
    expect(text('.n-dialog')).toContain('删除“入户门”12月9日 23:50 – 06:30 之间的 3 段录像（共 900 MB）？')
    await confirmDialog('删除')
    const del = calls.find((c) => c.method === 'POST')
    expect(await del?.json()).toEqual({ ids: [11, 12, 13] })
    expect(document.body.textContent).toContain('已删除 3 段录像，释放 900 MB')
    expect(onDeleted).toHaveBeenCalled()
  })
})
