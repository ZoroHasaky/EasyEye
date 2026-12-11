import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { createAppI18n } from '@/i18n'
import { useSessionStore } from '@/stores/session'
import { systemInfo } from '@/test/utils'
import InsecureBanner from './InsecureBanner.vue'

describe('InsecureBanner', () => {
  it('warns only for external plain HTTP', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const session = useSessionStore()
    const w = mount(InsecureBanner, { global: { plugins: [pinia, createAppI18n()] } })
    const shown = () => w.find('[data-test="insecure-banner"]').exists()

    expect(shown()).toBe(false)
    for (const [external, secure, want] of [
      [false, false, false],
      [true, true, false],
      [true, false, true],
    ] as const) {
      session.info = systemInfo({ connection: { external, secure } }) as typeof session.info
      await nextTick()
      expect(shown()).toBe(want)
    }
  })
})
