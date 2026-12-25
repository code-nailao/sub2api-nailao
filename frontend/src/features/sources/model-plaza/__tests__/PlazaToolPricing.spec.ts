import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick } from 'vue'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import en from '@/i18n/locales/en/dashboard'
import zh from '@/i18n/locales/zh/dashboard'
import PlazaToolPricing from '../../../../../../extensions/sources-ui/model-plaza/PlazaToolPricing.vue'
import SourcesModelPlazaContent from '../SourcesModelPlazaContent.vue'
import { buildPlazaToolRows } from '../../../../../../extensions/sources-ui/model-plaza/plazaTools'
import PlazaResults from '../../../../../../extensions/sources-ui/model-plaza/PlazaResults.vue'

vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: null }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))

const auth = vi.hoisted(() => ({ isAuthenticated: false }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))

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
  it('displays the server price without multiplying it again', () => {
    const rows = buildPlazaToolRows([{ ...toolGroup, tool_pricing: [
      { tool: 'search', price: 3, base_price: 6, rate_multiplier: 0.5, unit: 'per_1k_requests', currency: 'CNY' }
    ] }])
    for (const locale of ['zh', 'en']) {
      const wrapper = mount(PlazaToolPricing, { props: { rows, translate: i18n(locale).global.t } })
      expect(wrapper.text()).toContain('¥3.00')
      expect(wrapper.text()).toContain('¥6.00 × 0.5')
      expect(wrapper.text()).not.toContain('modelPlaza.tools.')
      wrapper.unmount()
    }
  })

  it('renders final currency, unit, free prices and quantity rules in both languages', () => {
    for (const locale of ['zh', 'en']) {
      const { t } = i18n(locale).global
      const wrapper = mount(PlazaToolPricing, { props: { rows: buildPlazaToolRows([toolGroup]), translate: t } })
      expect(wrapper.text()).toContain('¥0.987')
      expect(wrapper.text()).toContain('¥0.00')
      expect(wrapper.text()).toContain(locale === 'zh' ? '/ 小时' : '/ hour')
      expect(wrapper.text()).not.toMatch(/旧固定|旧版|历史|1:1|legacy|without any multipliers/i)
      expect(wrapper.text()).toContain(locale === 'zh' ? '汉字计 2' : 'Han character as two')
      expect(wrapper.findAll('header dt').map(item => item.text())).toEqual(
        locale === 'zh' ? ['调用方式', '计费说明'] : ['How to call a tool', 'Billing']
      )
      expect(wrapper.findAll('header dd')).toHaveLength(2)
      expect(wrapper.get('header').text()).not.toMatch(/工具 ID|Tool ID/i)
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
    expect(wrapper.get('thead th').text()).toContain('工具 ID')
    expect(wrapper.get('thead summary').attributes('aria-label')).toBe('工具 ID 说明')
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

  it('keeps one accessible ID hint in the table header and changes language while open', async () => {
    const messages = i18n()
    const wrapper = mount(PlazaToolPricing, {
      attachTo: document.body, props: { rows: buildPlazaToolRows([toolGroup]), translate: messages.global.t }
    })
    try {
      const details = wrapper.get('thead details')
      const trigger = details.get('summary')
      const hint = details.get('p')
      expect(trigger.attributes('aria-describedby')).toBe(hint.attributes('id'))
      expect(trigger.attributes('title')).toBeUndefined()
      expect(trigger.text()).toBe('?')
      expect(hint.text()).toBe('工具 ID 用于标识工具，请勿把它填入模型名字段。')
      expect(wrapper.findAll('thead summary')).toHaveLength(1)
      expect(details.attributes('open')).toBeUndefined()
      const pointer = (kind: string, pointerType: string) =>
        details.element.dispatchEvent(Object.assign(new Event(kind), { pointerType }))
      pointer('pointerenter', 'touch')
      expect(details.attributes('open')).toBeUndefined()
      await trigger.trigger('click')
      expect(details.attributes('open')).toBeDefined()
      await details.trigger('toggle')
      messages.global.locale.value = 'en'
      await nextTick()
      expect(trigger.attributes('aria-label')).toBe('About tool IDs')
      expect(hint.text()).toContain('Do not enter it in the model name field.')
      expect(wrapper.get('header').text()).toContain('Direct calls incur only tool charges.')
      expect(wrapper.get('header').text()).toContain('model charges also apply.')
      await trigger.trigger('keydown', { key: 'Escape' })
      expect(details.attributes('open')).toBeUndefined()
      expect(document.activeElement).toBe(trigger.element)
      pointer('pointerenter', 'mouse')
      expect(details.attributes('open')).toBeDefined()
      await trigger.trigger('click')
      expect(details.attributes('open')).toBeDefined()
      await details.trigger('toggle')
      document.body.click()
      expect(details.attributes('open')).toBeUndefined()
    } finally {
      wrapper.unmount()
    }
  })

  it('keeps the hint within a narrow viewport and restores focus on keyboard dismissal', async () => {
    const wrapper = mount(PlazaToolPricing, {
      attachTo: document.body, props: { rows: buildPlazaToolRows([toolGroup]) }
    })
    const trigger = wrapper.get('thead summary')
    const panel = wrapper.get<HTMLElement>('thead .menu-panel').element
    const menu = wrapper.get('thead details')
    vi.stubGlobal('innerWidth', 320)
    vi.stubGlobal('innerHeight', 480)
    try {
      panel.style.position = 'fixed'
      Object.defineProperty(panel, 'offsetWidth', { value: 288 })
      Object.defineProperty(panel, 'scrollHeight', { value: 80 })
      vi.spyOn(trigger.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(264, 428, 44, 44))
      const summary = trigger.element as HTMLElement
      summary.focus()
      // A native summary maps keyboard activation to a click with detail 0.
      summary.click()
      await menu.trigger('toggle')
      expect(panel.style.left).toBe('20px')
      expect(panel.style.bottom).toBe('58px')
      expect(panel.style.position).toBe('fixed')
      expect(panel.style.visibility).toBe('visible')
      await trigger.trigger('keydown', { key: 'Escape' })
      expect(menu.attributes('open')).toBeUndefined()
      expect(document.activeElement).toBe(trigger.element)
    } finally {
      vi.unstubAllGlobals()
      vi.restoreAllMocks()
      wrapper.unmount()
    }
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
  it.each([false, true])('shows one customer guide with and without personal pricing (signed in: %s)', signedIn => {
    auth.isAuthenticated = signedIn
    const group: ModelPlazaGroup = { ...toolGroup, id: 20, tool_pricing: [
      { tool: 'search', price: signedIn ? 3 : 12, base_price: 6, rate_multiplier: signedIn ? 0.5 : 2, unit: 'per_1k_requests', currency: 'CNY' }
    ] }
    const wrapper = mountContent([toolGroup, group])
    try {
      const table = wrapper.getComponent(PlazaToolPricing)
      expect(table.findAll('header dt').map(item => item.text())).toEqual(['调用方式', '计费说明'])
      expect(table.findAll('header dd').map(item => item.text())).toEqual([
        '使用对应分组的 API Key 请求下方接口。',
        '表中价格已包含适用倍率，按实际用量计费。直接调用仅收取工具费用，在模型对话中使用时另计模型费用。'
      ])
      expect(table.text()).toContain(signedIn ? '¥3.00' : '¥12.00')
      expect(table.text()).not.toMatch(/旧固定|历史|旧版|兼容/)
      expect(table.findAll('summary')).toHaveLength(1)
    } finally {
      auth.isAuthenticated = false
      wrapper.unmount()
    }
  })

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
