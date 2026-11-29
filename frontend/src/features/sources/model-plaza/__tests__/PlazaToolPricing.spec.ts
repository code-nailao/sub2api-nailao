import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import type { ModelPlazaGroup } from '@/api/modelPlaza'
import en from '@/i18n/locales/en/dashboard'
import zh from '@/i18n/locales/zh/dashboard'
import PlazaToolPricing from '../PlazaToolPricing.vue'
import SourcesModelPlazaContent from '../SourcesModelPlazaContent.vue'
import { buildPlazaToolRows } from '../plazaTools'

vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: null }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))

vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAuthenticated: false }) }))

const toolGroup: ModelPlazaGroup = {
  id: 10, name: 'Tool-only group', description: '', platform: 'deepseek', subscription_type: 'standard',
  rate_multiplier: 0.5, user_rate_multiplier: 0.2,
  peak_rate_enabled: true, peak_start: '08:00', peak_end: '20:00', peak_rate_multiplier: 4,
  is_exclusive: false, image_rate_independent: false, image_rate_multiplier: 1,
  video_rate_independent: false, video_rate_multiplier: 1, long_context_pricing_enabled: true,
  models: [], tool_pricing: [
    { tool: 'asr', price: 0.987, unit: 'per_hour', currency: 'CNY' },
    { tool: 'search', price: 0, unit: 'per_1k_requests', currency: 'CNY' }
  ]
}

function i18n(locale = 'zh') {
  return createI18n({ legacy: false, locale, messages: { en, zh } })
}

describe('PlazaToolPricing', () => {
  it('renders final currency, unit, free prices and quantity rules in both languages', () => {
    for (const locale of ['zh', 'en']) {
      const wrapper = mount(PlazaToolPricing, { props: { rows: buildPlazaToolRows([toolGroup]) }, global: { plugins: [i18n(locale)] } })
      expect(wrapper.text()).toContain('¥0.987')
      expect(wrapper.text()).toContain('¥0.00')
      expect(wrapper.text()).toContain(locale === 'zh' ? '/ 小时' : '/ hour')
      expect(wrapper.text()).toContain(locale === 'zh' ? '不再乘分组' : 'multipliers do not apply')
      expect(wrapper.text()).toContain(locale === 'zh' ? '汉字计 2' : 'Han character as two')
      expect(wrapper.text()).not.toContain('modelPlaza.tools.')
      wrapper.unmount()
    }
  })

  it('selects an offering group without making a request or changing its price', async () => {
    const wrapper = mount(PlazaToolPricing, { props: { rows: buildPlazaToolRows([toolGroup]) }, global: { plugins: [i18n()] } })
    await wrapper.find('button').trigger('click')
    expect(wrapper.emitted('select-group')).toEqual([[10]])
    expect(wrapper.text()).toContain('¥0.987')
  })

  it('does not render an empty tool section', () => {
    const wrapper = mount(PlazaToolPricing, { props: { rows: [] }, global: { plugins: [i18n()] } })
    expect(wrapper.find('section').exists()).toBe(false)
  })
})

const ToolbarStub = defineComponent({
  props: ['platforms', 'groups', 'platform', 'groupId', 'modelCount', 'totalModels'],
  emits: ['update:platform', 'update:groupId', 'update:search'],
  template: '<div class="toolbar-stub" />'
})

describe('tool-only model plaza', () => {
  it('keeps the tools-only platform selectable and follows all filters', async () => {
    const wrapper = mount(SourcesModelPlazaContent, {
      props: { response: { description: '', groups: [toolGroup] }, loading: false },
      global: { plugins: [i18n()], stubs: { PlazaToolbar: ToolbarStub, Icon: true, PlazaResults: true } }
    })
    const toolbar = wrapper.findComponent(ToolbarStub)
    expect(toolbar.props('platforms')).toEqual([{ platform: 'deepseek', count: 0 }])
    expect(toolbar.props('modelCount')).toBe(0)
    expect(toolbar.props('totalModels')).toBe(0)
    expect(wrapper.text()).toContain('语音识别 ASR')
    expect(wrapper.text()).not.toContain('暂无可展示')

    toolbar.vm.$emit('update:search', 'ASR')
    await wrapper.vm.$nextTick()
    expect(wrapper.findComponent(PlazaToolPricing).props('rows')).toHaveLength(1)

    toolbar.vm.$emit('update:platform', 'openai')
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).not.toContain('语音识别 ASR')

    toolbar.vm.$emit('update:groupId', 10)
    await wrapper.vm.$nextTick()
    expect(toolbar.props('platform')).toBe('deepseek')
    expect(wrapper.text()).toContain('¥0.987')

    await wrapper.setProps({ response: { description: '', groups: [{ ...toolGroup, tool_pricing: undefined }] } })
    expect(wrapper.text()).not.toContain('¥0.987')
    expect(toolbar.props('platform')).toBe('all')
  })
})
