import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import dashboard from '@/i18n/locales/zh/dashboard'
import PlazaFilterBar from '../PlazaFilterBar.vue'

describe('original plaza filters', () => {
  it('skips unavailable options and clears only the model query', async () => {
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: dashboard } })
    const wrapper = mount(PlazaFilterBar, {
      attachTo: document.body,
      props: {
        platforms: ['openai', 'gemini'], platform: 'gemini', groupId: 'all',
        groups: [
          { id: 1, platform: 'openai', name: 'First', rate: 1 },
          { id: 2, platform: 'gemini', name: 'Second', rate: 2 }
        ],
        rates: [1, 2], rate: 'all', search: 'model'
      },
      global: { plugins: [i18n], stubs: { PlatformIcon: true } }
    })
    const [all, disabled, available] = wrapper.get('fieldset[aria-label="分组"]').findAll('button')
    expect(disabled.attributes('disabled')).toBeDefined()
    await all.trigger('keydown', { key: 'ArrowRight' })
    expect(document.activeElement).toBe(available.element)
    expect(all.attributes('aria-pressed')).toBe('true')
    await available.trigger('click')
    expect(wrapper.emitted('update:groupId')).toEqual([[2]])
    await wrapper.get('button[aria-label="清空搜索"]').trigger('click')
    expect(wrapper.emitted('update:search')).toEqual([['']])
    expect(document.activeElement).toBe(wrapper.get('input').element)
    expect(wrapper.emitted('update:platform')).toBeUndefined()
    expect(wrapper.emitted('update:rate')).toBeUndefined()
    wrapper.unmount()
  })
})
