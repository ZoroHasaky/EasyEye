import { flushPromises, mount } from '@vue/test-utils'
import { NMessageProvider } from 'naive-ui'
import { afterEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createAppI18n } from '@/i18n'
import type { Camera } from '@/stores/cameras'
import { camera, json, mockApi } from '@/test/utils'
import MaskEditor from './MaskEditor.vue'

afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

const $ = (sel: string) => document.body.querySelector<SVGElement & HTMLElement>(sel)

it('draws a polygon on the snapshot and saves normalized coordinates', async () => {
  const calls = mockApi({
    'PUT /cameras/3/motion-masks': async (req) =>
      json(200, camera(3, { motionMasks: (await req.json()).masks })),
  })
  const cam = camera(3, { name: '门口', motionMasks: [] }) as unknown as Camera
  const Host = defineComponent(
    () => () => h(NMessageProvider, () => h(MaskEditor, { show: true, camera: cam })),
  )
  mount(Host, { attachTo: document.body, global: { plugins: [createAppI18n()] } })
  await flushPromises()

  const svg = $('[data-test="mask-canvas"]')!
  // jsdom 没有布局：把画布当作 1000×500，左上角在原点
  svg.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 500 }) as DOMRect
  const clickAt = async (x: number, y: number) => {
    svg.dispatchEvent(new MouseEvent('click', { clientX: x, clientY: y, bubbles: true }))
    await flushPromises()
  }
  await clickAt(500, 0)
  await clickAt(1000, 0)
  await clickAt(1000, 250)
  $('[data-test="mask-finish"]')!.click()
  await flushPromises()
  expect($('[data-test="mask-0"]')).not.toBeNull()
  // 再加一个预设的时间水印区域，然后删掉它
  $('[data-test="mask-timestamp"]')!.click()
  await flushPromises()
  expect($('[data-test="mask-1"]')).not.toBeNull()
  $('[data-test="mask-delete"]')!.click()
  await flushPromises()
  expect($('[data-test="mask-1"]')).toBeNull()

  $('[data-test="mask-save"]')!.click()
  await flushPromises()
  const put = calls.find((c) => c.method === 'PUT')
  expect(await put?.json()).toEqual({
    masks: [
      [
        { x: 0.5, y: 0 },
        { x: 1, y: 0 },
        { x: 1, y: 0.5 },
      ],
    ],
  })
})
