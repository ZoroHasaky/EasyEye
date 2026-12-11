import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { createAppI18n } from '@/i18n'
import PlaybackTimeline from './PlaybackTimeline.vue'

const DAY = Date.parse('2026-12-10T16:00:00Z') // 上海 12 月 11 日 0 点
const H = 3600_000
const WIDTH = 960

beforeEach(() => {
  // jsdom 没有布局：时间轴宽 960 像素，左边在 0
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(WIDTH)
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({
    left: 0,
    top: 0,
    width: WIDTH,
    height: 90,
  } as DOMRect)
  HTMLCanvasElement.prototype.getContext = (() => null) as never
})
afterEach(() => vi.restoreAllMocks())

function mountTimeline(position?: number) {
  return mount(PlaybackTimeline, {
    props: { from: DAY, to: DAY + 24 * H, recordings: [], motion: [], position, timeZone: 'Asia/Shanghai' },
    global: { plugins: [createAppI18n()] },
  })
}
const pointer = (type: string, x: number) =>
  new PointerEvent(type, { clientX: x, pointerId: 1, pointerType: 'mouse', bubbles: true })
const viewStart = (w: ReturnType<typeof mountTimeline>) =>
  Number(w.get('[data-test="timeline"]').attributes('data-view-start'))

describe('PlaybackTimeline', () => {
  it('seeks to the clicked time on the 24-hour view', async () => {
    const w = mountTimeline()
    const c = w.get('canvas').element
    c.dispatchEvent(pointer('pointerdown', 480))
    c.dispatchEvent(pointer('pointerup', 480))
    expect(w.emitted('seek')?.[0]).toEqual([DAY + 12 * H])
  })

  it('zooms around the playhead, pans by dragging and still seeks on click', async () => {
    const w = mountTimeline(DAY + 15 * H)
    await w.get('[data-test="zoom-1h"]').trigger('click')
    expect(w.get('[data-test="timeline"]').attributes('data-zoom')).toBe('1h')
    // 播放时刻在 24 小时档的 15/24 处，放大后仍在同一位置：可见范围从 15:00 - 0.625 小时开始
    expect(viewStart(w)).toBe(DAY + 15 * H - 0.625 * H)

    // 向左拖动 240 像素（1/4 屏）：向后平移 15 分钟，不跳转
    const c = w.get('canvas').element
    c.dispatchEvent(pointer('pointerdown', 600))
    c.dispatchEvent(pointer('pointermove', 480))
    c.dispatchEvent(pointer('pointermove', 360))
    c.dispatchEvent(pointer('pointerup', 360))
    await nextTick()
    expect(viewStart(w)).toBe(DAY + 15 * H - 0.625 * H + 0.25 * H)
    expect(w.emitted('seek')).toBeUndefined()

    // 点击：跳到点击的时刻
    c.dispatchEvent(pointer('pointerdown', 0))
    c.dispatchEvent(pointer('pointerup', 0))
    expect(w.emitted('seek')?.[0]).toEqual([viewStart(w)])
  })

  it('scrolls to keep the playhead in view while zoomed', async () => {
    const w = mountTimeline(DAY + 2 * H)
    await w.get('[data-test="zoom-10m"]').trigger('click')
    const start = viewStart(w)
    // 播放到可见范围之外：可见范围移到以播放时刻为中心
    await w.setProps({ position: start + 20 * 60_000 })
    expect(viewStart(w)).toBe(start + 20 * 60_000 - 5 * 60_000)
    // 不能滚出这一天
    await w.setProps({ position: DAY + 24 * H - 1000 })
    expect(viewStart(w)).toBe(DAY + 24 * H - 10 * 60_000)
  })

  it('zooms with the wheel around the mouse position', async () => {
    const w = mountTimeline()
    w.get('canvas').element.dispatchEvent(
      new WheelEvent('wheel', { deltaY: -120, clientX: 240, bubbles: true, cancelable: true }),
    )
    await nextTick()
    expect(w.get('[data-test="timeline"]').attributes('data-zoom')).toBe('1h')
    // 鼠标在 6:00（1/4 处），放大后仍在 1/4 处
    expect(viewStart(w)).toBe(DAY + 6 * H - 0.25 * H)
  })
})
