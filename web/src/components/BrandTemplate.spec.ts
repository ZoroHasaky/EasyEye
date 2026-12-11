import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import { createAppI18n } from '@/i18n'
import { json, mockApi } from '@/test/utils'
import BrandTemplate from './BrandTemplate.vue'

afterEach(() => vi.unstubAllGlobals())

it('fills the brand template with the camera IP and shows its note', async () => {
  mockApi({
    'GET /brands': () =>
      json(200, [
        {
          id: 'ezviz',
          name: '萤石',
          main: 'rtsp://{host}:554/h264/ch1/main/av_stream',
          sub: 'rtsp://{host}:554/h264/ch1/sub/av_stream',
          username: 'admin',
          passwordHint: '密码是机身标签上的 6 位验证码',
          note: '要先打开本地服务',
        },
      ]),
  })
  const w = mount(BrandTemplate, {
    props: { host: '192.168.1.70' },
    global: { plugins: [createAppI18n()] },
  })
  await flushPromises()
  // NSelect 的下拉挂在 body 上，测试中直接调用它的 update:value
  w.findComponent({ name: 'Select' }).vm.$emit('update:value', 'ezviz')
  await flushPromises()
  const applied = w.emitted('apply')?.[0]?.[0] as { mainUrl: string; subUrl: string; username: string }
  expect(applied.mainUrl).toBe('rtsp://192.168.1.70:554/h264/ch1/main/av_stream')
  expect(applied.subUrl).toBe('rtsp://192.168.1.70:554/h264/ch1/sub/av_stream')
  expect(applied.username).toBe('admin')
  expect(w.get('[data-test="brand-note"]').text()).toContain('6 位验证码')
})
