import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import en from '@/i18n/locales/en/dashboard'
import zh from '@/i18n/locales/zh/dashboard'
import PlazaToolPricing from '../../../../../../extensions/sources-ui/model-plaza/PlazaToolPricing.vue'
import SourcesModelPlazaContent from '../SourcesModelPlazaContent.vue'
import { buildPlazaToolRows } from '../../../../../../extensions/sources-ui/model-plaza/plazaTools'
import PlazaResults from '../../../../../../extensions/sources-ui/model-plaza/PlazaResults.vue'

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
      const { t } = i18n(locale).global
      const wrapper = mount(PlazaToolPricing, { props: { rows: buildPlazaToolRows([toolGroup]), translate: t } })
      expect(wrapper.text()).toContain('¥0.987')
      expect(wrapper.text()).toContain('¥0.00')
      expect(wrapper.text()).toContain(locale === 'zh' ? '/ 小时' : '/ hour')
      expect(wrapper.text()).toContain(locale === 'zh' ? '不再乘分组' : 'multipliers do not apply')
      expect(wrapper.text()).toContain(locale === 'zh' ? '汉字计 2' : 'Han character as two')
      expect(wrapper.text()).toContain(locale === 'zh' ? '不能填入 model' : 'cannot be used as model values')
      expect(wrapper.text()).toContain(locale === 'zh' ? '声明搜索（web_search）或抓取（web_fetch）' : 'declare search (web_search) or fetch (web_fetch)')
      expect(wrapper.text()).not.toContain('modelPlaza.tools.')
      wrapper.unmount()
    }
  })

  it('shows each tool ID and endpoint with a folded standalone request in the shared default locale', async () => {
    const group: ModelPlazaGroup = {
      ...toolGroup,
      tool_pricing: [
        ...toolGroup.tool_pricing!,
        { tool: 'fetch', price: 0, unit: 'per_1k_requests', currency: 'CNY' },
        { tool: 'ocr', price: 0, unit: 'per_1k_pages', currency: 'CNY' },
        { tool: 'tts', price: 0, unit: 'per_10k_chars', currency: 'CNY' }
      ]
    }
    const wrapper = mount(PlazaToolPricing, { attachTo: document.body, props: { rows: buildPlazaToolRows([group]) } })
    expect(wrapper.text()).toContain('不能填入 model')
    expect(wrapper.findAll('button[aria-expanded=false]')).toHaveLength(5)
    expect(wrapper.findAll('pre').some(example => example.isVisible())).toBe(false)

    const requestFields = {
      search: ['application/json', `'{"query":"Vue documentation","count":3}'`],
      fetch: ['application/json', `'{"url":"https://YOUR_PUBLIC_PAGE"}'`],
      ocr: ["-F 'file=@document.pdf'", "-F 'purpose=text_recognition'"],
      asr: ["-F 'file=@audio.wav'"],
      tts: ['application/json', `'{"text":"Hello","format":"wav"}'`, '--output speech.wav']
    }
    for (const [tool, fields] of Object.entries(requestFields)) {
      const row = wrapper.findAll('tbody tr').find(row => row.find('th > code').exists() && row.get('th > code').text() === `deepseek-tools-${tool}`)!
      const toggle = row.get('button[aria-expanded]')
      expect(toggle.get('code').text()).toBe(`POST /v1/tools/${tool}`)
      await toggle.trigger('click')
      expect(toggle.attributes('aria-expanded')).toBe('true')
      const examples = wrapper.findAll('pre').filter(example => example.isVisible())
      expect(examples).toHaveLength(1)
      const curl = examples[0].text()
      expect(curl).toContain(`curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/${tool}"`)
      expect(curl).toContain('Authorization: Bearer $YOUR_API_KEY')
      expect(curl).not.toContain('"model"')
      for (const field of fields) expect(curl).toContain(field)
    }
    wrapper.unmount()
  })

  it('selects an offering group without making a request or changing its price', async () => {
    const wrapper = mount(PlazaToolPricing, { props: { rows: buildPlazaToolRows([toolGroup]) } })
    await wrapper.get('button[aria-label]').trigger('click')
    expect(wrapper.emitted('select-group')).toEqual([[10]])
    expect(wrapper.text()).toContain('¥0.987')
  })

  it('does not render an empty tool section', () => {
    const wrapper = mount(PlazaToolPricing, { props: { rows: [] } })
    expect(wrapper.find('section').exists()).toBe(false)
  })
})

const ToolbarStub = defineComponent({
  props: ['platforms', 'groups', 'platform', 'groupId', 'modelCount', 'totalModels'],
  emits: ['update:platform', 'update:groupId', 'update:search'],
  template: '<div class="toolbar-stub" />'
})

function model(name: string, platform: string): PlazaModel {
  return { name, platform, pricing: null, official_pricing: null }
}

function mountContent(groups: ModelPlazaGroup[]) {
  return mount(SourcesModelPlazaContent, {
    props: { response: { description: '', groups }, loading: false },
    global: { plugins: [i18n()], stubs: { PlazaToolbar: ToolbarStub, Icon: true } }
  })
}

describe('tool-only model plaza', () => {
  it('keeps the tools-only platform selectable and follows all filters', async () => {
    const wrapper = mountContent([toolGroup])
    const toolbar = wrapper.findComponent(ToolbarStub)
    expect(toolbar.props('platforms')).toEqual([{ platform: 'deepseek', count: 0 }])
    expect(toolbar.props('modelCount')).toBe(0)
    expect(toolbar.props('totalModels')).toBe(0)
    expect(wrapper.text()).toContain('deepseek-tools-asr')
    expect(wrapper.text()).not.toContain('暂无可展示')
    expect(wrapper.findAll('table')).toHaveLength(1)
    expect(wrapper.get('h2').text()).toBe('DeepSeek')
    expect(wrapper.get('h3').text()).toBe('工具价格')
    expect(wrapper.text()).not.toContain('0 个模型')

    toolbar.vm.$emit('update:search', 'deepseek-tools-asr')
    await wrapper.vm.$nextTick()
    expect(wrapper.findComponent(PlazaToolPricing).props('rows')).toHaveLength(1)

    toolbar.vm.$emit('update:platform', 'openai')
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).not.toContain('deepseek-tools-asr')

    toolbar.vm.$emit('update:groupId', 10)
    await wrapper.vm.$nextTick()
    expect(toolbar.props('platform')).toBe('deepseek')
    expect(wrapper.text()).toContain('¥0.987')

    await wrapper.setProps({ response: { description: '', groups: [{ ...toolGroup, tool_pricing: undefined }] } })
    expect(wrapper.text()).not.toContain('¥0.987')
    expect(toolbar.props('platform')).toBe('all')
  })

  it('places tools inside DeepSeek, after its models and before GLM and Kimi', () => {
    const wrapper = mountContent([
      { ...toolGroup, models: [model('deepseek-example', 'deepseek')] },
      { ...toolGroup, id: 20, name: 'GLM group', platform: 'zhipu', models: [model('glm-example', 'zhipu')], tool_pricing: undefined },
      { ...toolGroup, id: 30, name: 'Kimi group', platform: 'kimi', models: [model('kimi-example', 'kimi')], tool_pricing: undefined }
    ])
    const results = wrapper.getComponent(PlazaResults)
    const sections = results.findAll(':scope > section')
    expect(sections.map(section => section.get('h2').text())).toEqual(['DeepSeek', 'Zhipu GLM', 'Kimi'])
    const deepseek = sections[0]
    const toolSection = deepseek.get('section')
    expect(toolSection.get('h3').text()).toBe('工具价格')
    expect(toolSection.classes()).not.toContain('rounded-2xl')
    expect(deepseek.findAll('table')).toHaveLength(2)
    expect(deepseek.text().indexOf('deepseek-example')).toBeLessThan(deepseek.text().indexOf('工具价格'))
    expect(sections[1].find('h3').exists()).toBe(false)
    expect(sections[2].find('h3').exists()).toBe(false)
    expect(results.findAllComponents(PlazaToolPricing).filter(component => component.find('section').exists())).toHaveLength(1)
  })
})
