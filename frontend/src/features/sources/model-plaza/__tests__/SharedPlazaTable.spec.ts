import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import PlazaModelTable from '../../../../../../extensions/sources-ui/model-plaza/PlazaModelTable.vue'
import ModelPlaza from '../../../../../../extensions/sources-ui/model-plaza/ModelPlaza.vue'
import PlazaResults from '../../../../../../extensions/sources-ui/model-plaza/PlazaResults.vue'
import PricingPlaza from '../../../../../../extensions/sources-portal/webapp/src/PricingPlaza.vue'
import { buildPlazaRows } from '../../../../../../extensions/sources-ui/model-plaza/plazaDisplay'
import type {
  ModelPlazaGroup,
  PlazaModel,
  UserPricingInterval,
  UserSupportedModelPricing,
} from '../../../../../../extensions/sources-ui/model-plaza/types'

enableAutoUnmount(afterEach)

function pricing(overrides: Partial<UserSupportedModelPricing> = {}): UserSupportedModelPricing {
  return {
    billing_mode: 'token',
    input_price: 2e-6,
    output_price: 4e-6,
    cache_write_price: 1e-6,
    cache_read_price: 5e-7,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    ...overrides,
  }
}

function model(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'sample-model',
    platform: 'openai',
    pricing: pricing(),
    official_pricing: {
      input_price: 10e-6,
      output_price: 20e-6,
      cache_write_price: 5e-6,
      cache_read_price: 1e-6,
    },
    ...overrides,
  }
}

function group(overrides: Partial<ModelPlazaGroup> = {}): ModelPlazaGroup {
  return {
    id: 1,
    name: 'Primary',
    description: '',
    platform: 'openai',
    subscription_type: 'standard',
    rate_multiplier: 0.5,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    long_context_pricing_enabled: true,
    models: [model()],
    ...overrides,
  }
}

function interval(overrides: Partial<UserPricingInterval> = {}): UserPricingInterval {
  return {
    min_tokens: 0,
    max_tokens: null,
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    per_request_price: null,
    ...overrides,
  }
}

function groupedRows() {
  return buildPlazaRows([
    group(),
    group({ id: 2, name: 'Secondary', rate_multiplier: 0.25 }),
  ], 'all')
}

describe('shared PlazaModelTable', () => {
  it('waits for composition to finish, then clears only search and restores focus from the empty state', async () => {
    const wrapper = mount(ModelPlaza, {
      attachTo: document.body,
      props: { initialScope: 'all', response: { description: '', groups: [group()] } }
    })
    await wrapper.get('[data-group-choice]').trigger('click')
    await wrapper.get('[role="switch"]').setValue(false)
    const input = wrapper.get<HTMLInputElement>('input[type="text"]')
    input.element.focus()
    await input.trigger('compositionstart')
    // setValue also dispatches change, which commits composition in Vue.
    input.element.value = '待选'
    await input.trigger('input')
    await input.trigger('keydown', { key: 'Escape', isComposing: true })
    expect(input.element.value).toBe('待选')
    expect(wrapper.find('tbody').exists()).toBe(true)
    await input.trigger('compositionend')
    expect(wrapper.text()).toContain('没有匹配的模型或工具')
    await wrapper.get('p[role="status"] + button').trigger('click')
    expect(input.element.value).toBe('')
    expect(document.activeElement).toBe(input.element)
    expect(wrapper.get('[data-plaza-group-summary]').text()).toContain('Primary')
    expect(wrapper.get('tbody').text()).not.toContain('官方')
    await input.setValue('sample')
    await input.trigger('keydown', { key: 'Escape' })
    expect(input.element.value).toBe('')
    await input.setValue('sample')
    const clear = wrapper.get<HTMLButtonElement>('button[aria-label="清空搜索"]')
    clear.element.focus()
    await clear.trigger('click')
    expect(document.activeElement).toBe(input.element)
  })

  it('navigates platform and scope choices without activating them or moving focus out of the set', async () => {
    const wrapper = mount(ModelPlaza, {
      attachTo: document.body,
      props: {
        initialScope: 'all', publicSettings: { key_recommended_group_ids: [1] },
        response: { description: '', groups: [group(), group({
          id: 2, platform: 'gemini', models: [model({ platform: 'gemini' })]
        })] }
      }
    })
    const buttons = wrapper.get('fieldset[aria-label="平台"]').findAll('button')
    await buttons[0].trigger('keydown', { key: 'End' })
    expect(document.activeElement).toBe(buttons[2].element)
    expect(buttons[0].attributes('aria-pressed')).toBe('true')
    await buttons[2].trigger('keydown', { key: 'ArrowRight' })
    expect(document.activeElement).toBe(buttons[0].element)
    const [recommended, all] = wrapper.get('[role="group"][aria-label="分组范围"]').findAll('button')
    await all.trigger('keydown', { key: 'Home' })
    expect(document.activeElement).toBe(recommended.element)
    expect(all.attributes('aria-pressed')).toBe('true')
    await recommended.trigger('click')
    expect(wrapper.find('[data-group-choice="2"]').exists()).toBe(false)
  })

  it('supports keyboard group selection and leaves focus on the surviving model row', async () => {
    const wrapper = mount(ModelPlaza, {
      attachTo: document.body,
      props: { initialScope: 'all', response: { description: '', groups: [
        group(), group({ id: 2, name: 'Secondary', rate_multiplier: 0.25 })
      ] } }
    })
    const trigger = wrapper.get('summary')
    await trigger.trigger('keydown', { key: 'ArrowDown' })
    const choices = wrapper.findAll('details button')
    expect(document.activeElement).toBe(choices[0].element)
    await choices[0].trigger('keydown', { key: 'End' })
    expect(document.activeElement).toBe(choices[1].element)
    await choices[1].trigger('keydown', { key: 'Escape' })
    expect(document.activeElement).toBe(trigger.element)
    expect(wrapper.get<HTMLDetailsElement>('details').element.open).toBe(false)
    await trigger.trigger('keydown', { key: 'ArrowUp' })
    expect(document.activeElement).toBe(choices[1].element)
    choices[1].element.dispatchEvent(new MouseEvent('click', { detail: 0, bubbles: true }))
    await flushPromises()
    expect(wrapper.find('summary').exists()).toBe(false)
    expect(wrapper.get('[data-plaza-group-summary]').text()).toContain('Primary')
    expect(document.activeElement).toBe(wrapper.get('tbody button[aria-label]').element)
    expect(wrapper.emitted('copy-model')).toBeUndefined()
  })

  it('keeps copy, price units and the active offering together when searching and changing groups', async () => {
    const name = `catalog/${'long-model-id-'.repeat(6)}preview`
    const models = [model({ name, pricing_currency: 'CREDIT' }), model({ name: 'unrelated' })]
    const wrapper = mount(ModelPlaza, {
      props: {
        initialScope: 'all',
        response: { description: '', groups: [
          group({ models }), group({ id: 2, name: 'Secondary', rate_multiplier: 0.25, models }),
        ] },
      },
    })
    const search = wrapper.get('input[type="text"]')
    await search.setValue('preview')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    const row = () => wrapper.get('tbody tr')
    const copy = () => row().get(`button[aria-label="复制模型 ID ${name}"]`)
    expect(copy().classes()).toEqual(expect.arrayContaining(['h-11', 'w-11']))
    expect(row().text()).toContain('余额 / 1M token')
    expect(row().get('summary').text()).toContain('Secondary')
    expect(row().findAll('td')[1].text()).toContain('$0.5')
    await row().get('button[title="切到「Primary」的实付价"]').trigger('click')
    expect(row().find('details').exists()).toBe(false)
    expect(row().text()).toContain('Primary')
    expect(row().findAll('td')[1].text()).toContain('$1')
    await copy().trigger('click')
    expect(wrapper.emitted('copy-model')).toEqual([[name]])
    await wrapper.get('button[aria-label="清空搜索"]').trigger('click')
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
  })

  it('aligns matching official tiers and keeps long-duration cache prices on their matching tier', () => {
    const tiered = model({
      pricing: pricing({ intervals: [
        interval({ min_tokens: 200_000, input_price: 6e-6, cache_write_price: 3e-6, cache_write_1h_price: 4e-6, cache_write_12h_price: 5e-6 }),
        interval({ max_tokens: 100_000, input_price: 2e-6, cache_write_price: 1e-6, cache_write_1h_price: 2e-6, cache_write_12h_price: 3e-6 }),
        interval({ min_tokens: 100_000, max_tokens: 200_000, input_price: 4e-6, cache_write_price: 2e-6, cache_write_1h_price: 3e-6, cache_write_12h_price: 4e-6 }),
      ] }),
      official_pricing: {
        input_price: 10e-6,
        output_price: 20e-6,
        cache_write_price: 5e-6,
        cache_read_price: 1e-6,
        intervals: [
          interval({ min_tokens: 200_000, input_price: 30e-6 }),
          interval({ max_tokens: 100_000, input_price: 10e-6 }),
          interval({ min_tokens: 100_000, max_tokens: 200_000, input_price: 20e-6 }),
        ],
      },
    })
    const wrapper = mount(PlazaModelTable, {
      props: { rows: buildPlazaRows([group({ models: [tiered] })], 'all') },
    })
    const cells = wrapper.get('tbody tr').findAll('td')
    // Cards wrap the four columns into two rows, so each cell needs its own label and tier bounds.
    expect(cells.slice(1, 5).map(cell => cell.get('span').text().replace(/\s/g, '')))
      .toEqual(['输入', '输出', '缓存写入', '缓存读取'])
    for (const cell of cells.slice(2, 5)) {
      expect(cell.findAll('span.mr-1').map(label => label.text())).toEqual(['≤100K', '≤200K', '>200K'])
    }
    const inputLines = cells[1].findAll(':scope > div')
    expect(inputLines.map((line) => line.get('span.mr-1').text())).toEqual(['≤100K', '≤200K', '>200K'])
    expect(inputLines.map((line) => line.get('span.font-semibold').text())).toEqual(['$1', '$2', '$3'])
    expect(inputLines[0].text()).toContain('官方 $10')
    expect(inputLines[1].text()).toContain('官方 $20')
    expect(inputLines[2].text()).toContain('官方 $30')

    const cacheLines = cells[3].findAll(':scope > div')
    expect(cacheLines.map((line) => line.get('span.font-semibold').text())).toEqual(['$0.5', '$1', '$1.5'])
    expect(cacheLines[0].text()).toContain('1h $1 · 12h $1.5')
    expect(cacheLines[1].text()).toContain('1h $1.5 · 12h $2')
    expect(cacheLines[2].text()).toContain('1h $2 · 12h $2.5')
  })

  it('shows a flat official reference for every paid context tier', () => {
    const target = model({ pricing_currency: 'CREDIT', pricing: pricing({ intervals: [
      interval({ max_tokens: 100_000, input_price: 2e-6 }),
      interval({ min_tokens: 100_000, input_price: 4e-6 }),
    ] }), official_pricing: { currency: 'CNY', input_price: 10e-6, output_price: 20e-6,
      cache_write_price: 0, cache_read_price: null, intervals: [] } })
    const wrapper = mount(PlazaModelTable, { props: { rows: buildPlazaRows([group({ models: [target] })], 'all') } })
    expect(wrapper.get('thead').text()).toContain('余额 / 1M token')
    const input = wrapper.get('tbody tr').findAll('td')[1]
    expect(input.findAll(':scope > div').map(line => line.text())).toEqual([
      expect.stringContaining('官方 ¥10'), expect.stringContaining('官方 ¥10'),
    ])
  })

  it('shows all official context tiers beneath a flat paid price', async () => {
    const target = model({ pricing_currency: 'CREDIT', official_pricing: { currency: 'CNY',
      input_price: 10e-6, output_price: 20e-6, cache_write_price: 4e-6, cache_write_1h_price: 8e-6,
      cache_read_price: null, intervals: [
        interval({ max_tokens: 100_000, cache_write_price: 5e-6 }),
        interval({ min_tokens: 100_000, input_price: 30e-6, cache_write_price: 6e-6 }),
      ] } })
    const wrapper = mount(PlazaModelTable, { props: { rows: buildPlazaRows([group({ models: [target] })], 'all') } })
    const cells = wrapper.get('tbody tr').findAll('td')
    expect(cells[1].text()).toContain('官方 ≤100K ¥10')
    expect(cells[1].text()).toContain('官方 >100K ¥30')
    expect(cells[3].text()).toContain('1h ¥8')
    expect(cells[3].text()).not.toContain('1h ¥5')
    const paid = cells[1].get('.font-semibold').text()
    await wrapper.setProps({ showOfficial: false })
    expect(cells[1].text()).not.toContain('官方')
    expect(cells[1].get('.font-semibold').text()).toBe(paid)
  })

  it('shows differing official boundaries independently instead of dropping unmatched tiers', () => {
    const target = model({ pricing: pricing({ intervals: [
      interval({ max_tokens: 80_000, input_price: 2e-6 }),
      interval({ min_tokens: 80_000, input_price: 4e-6 }),
    ] }), official_pricing: { currency: 'CNY', input_price: 10e-6, output_price: 20e-6,
      cache_write_price: null, cache_read_price: null, intervals: [
        interval({ max_tokens: 100_000 }), interval({ min_tokens: 100_000, input_price: 30e-6 }),
      ] } })
    const wrapper = mount(PlazaModelTable, { props: { rows: buildPlazaRows([group({ models: [target] })], 'all') } })
    const input = wrapper.get('tbody tr').findAll('td')[1]
    expect(input.text()).toContain('≤80K$1')
    expect(input.text()).toContain('>80K$2')
    expect(input.text()).toContain('官方 ≤100K ¥10')
    expect(input.text()).toContain('官方 >100K ¥30')
  })

  it.each(['token', 'image'] as const)('toggles official references without changing %s paid prices', async (mode) => {
    const target = model({ pricing: pricing({ billing_mode: mode, per_request_price: 0.04 }) })
    const wrapper = mount(PlazaModelTable, {
      props: { rows: buildPlazaRows([group({ models: [target] })], 'all') },
    })
    const paidValues = () => wrapper.findAll('tbody span.font-semibold').map((node) => node.text())
    const before = paidValues()
    expect(wrapper.get('tbody').text()).toContain('官方')

    await wrapper.setProps({ showOfficial: false })
    expect(wrapper.get('tbody').text()).not.toContain('官方')
    expect(paidValues()).toEqual(before)

    await wrapper.setProps({ showOfficial: true })
    expect(wrapper.get('tbody').text()).toContain('官方')
    expect(paidValues()).toEqual(before)
  })

  it('shows configured CNY official prices even when the channel base price is higher', () => {
    const target = model({
      pricing_currency: 'CNY',
      pricing: pricing({ input_price: 20e-6, cache_write_price: 0 }),
      official_pricing: { currency: 'CNY', input_price: 10e-6, output_price: 20e-6, cache_write_price: 0,
        cache_write_1h_price: 8e-6, cache_write_12h_price: 12e-6, cache_read_price: null, basis: 'Reference basis' },
    })
    const wrapper = mount(PlazaModelTable, { props: { rows: buildPlazaRows([group({ models: [target] })], 'all') } })
    expect(wrapper.get('thead').text()).toContain('¥ / 1M token')
    const cells = wrapper.get('tbody tr').findAll('td')
    expect(cells[1].text()).toContain('¥10')
    expect(cells[1].text()).toContain('官方 ¥10')
    expect(cells[3].text()).toContain('官方 ¥0')
    expect(cells[3].text()).toContain('1h ¥8 · 12h ¥12')
    expect(cells[4].text()).not.toContain('官方')
    expect(cells[1].find('[title="Reference basis"]').exists()).toBe(true)
  })

  it('keeps USD references explicitly USD next to CNY paid prices', () => {
    const target = model({ pricing_currency: 'CNY' })
    const wrapper = mount(PlazaModelTable, { props: { rows: buildPlazaRows([group({ models: [target] })], 'all') } })
    const cells = wrapper.get('tbody tr').findAll('td')
    expect(cells[1].get('span.font-semibold').text()).toBe('¥1')
    expect(cells[1].text()).toContain('官方 $10')
  })

  it('does not show the lowest badge for offerings with different currencies', () => {
    const rows = buildPlazaRows([
      group({ id: 1, models: [model({ pricing_currency: 'CNY' })] }),
      group({ id: 2, models: [model({ pricing_currency: 'USD' })] }),
    ], 'all')
    const wrapper = mount(PlazaModelTable, { props: { rows, showGroups: true } })
    expect(wrapper.get('tbody').text()).not.toContain('最低')
  })

  it('uses the independent image rate and per-image units instead of the personal token rate', () => {
    const image = model({
      pricing: pricing({ billing_mode: 'image', per_request_price: 0.04 }),
      official_pricing: null,
    })
    const wrapper = mount(PlazaModelTable, {
      props: {
        rows: buildPlazaRows([group({
          models: [image],
          user_rate_multiplier: 0.1,
          image_rate_independent: true,
          image_rate_multiplier: 2,
        })], 'all'),
      },
    })
    const price = wrapper.get('tbody td[colspan="4"]')
    expect(price.get('span.font-semibold').text()).toBe('$0.08')
    expect(price.text()).toContain('/ 张')
    expect(wrapper.get('tbody .font-bold').text()).toBe('2x')
    expect(wrapper.get('tbody').text()).toContain('按图片计费')
  })

  it('shows effective image prices in priority order, combines equal quality prices and preserves the base', async () => {
    const target = model({
      pricing: pricing({
        billing_mode: 'image', per_request_price: 1,
        intervals: ['quality=max', 'quality=high', 'quality=xhigh', 'size>2560', '4K', 'quality=other'].map(
          (tier_label, index) => interval({ tier_label, per_request_price: [3, 2, 2, 4, 5, 6][index] }),
        ),
      }),
      official_pricing: null,
    })
    const wrapper = mount(PlazaModelTable, {
      props: {
        rows: buildPlazaRows([group({
          models: [target], image_rate_independent: true, image_rate_multiplier: 2,
        })], 'all'),
      },
    })
    const lines = () => wrapper.get('tbody td[colspan="4"]').findAll('div').map(div => div.text())
    expect(lines()).toEqual([
      '$2/ 张', '指定 4K 或长边超过 2560 像素（优先）$8 / 张', 'quality=high / xhigh$4 / 张', 'quality=max$6 / 张',
    ])
    await wrapper.setProps({ rows: buildPlazaRows([group({
      user_rate_multiplier: 0.25, models: [target],
    })], 'all') })
    expect(lines()[2]).toContain('$0.5 / 张')
    await wrapper.setProps({ rows: buildPlazaRows([group({
      platform: 'gemini', models: [{ ...target, platform: 'gemini' }],
    })], 'all') })
    expect(lines()).toHaveLength(1)
  })

  it('emits the selected group and closes the dropdown, then hides group controls in single-group mode', async () => {
    const wrapper = mount(PlazaModelTable, { props: { rows: groupedRows(), showGroups: true } })
    const details = wrapper.get<HTMLDetailsElement>('details')
    details.element.open = true
    expect(details.element.open).toBe(true)
    expect(wrapper.get('tbody').text()).toContain('最低')

    await details.get('button[title="切到「Secondary」的实付价"]').trigger('click')
    expect(wrapper.emitted('select-group')).toEqual([[2]])
    expect(details.element.open).toBe(false)

    await wrapper.setProps({ showGroups: false, isGroupMode: true })
    expect(wrapper.find('details').exists()).toBe(false)
    expect(wrapper.get('thead').text()).not.toContain('可用分组')
    expect(wrapper.get('tbody').text()).not.toContain('最低')
  })

  it('emits the complete model ID for copying without choosing a group', async () => {
    const name = 'sample/vendor:model-v2-preview-2026'
    const wrapper = mount(PlazaModelTable, {
      props: { rows: buildPlazaRows([group({ models: [model({ name })] })], 'all') },
    })
    const copy = wrapper.get('tbody button[aria-label]')
    expect(copy.attributes('aria-label')).toBe(`复制模型 ID ${name}`)
    await copy.trigger('click')
    expect(wrapper.emitted('copy-model')).toEqual([[name]])
    expect(wrapper.emitted('select-group')).toBeUndefined()
  })
})

describe('shared PlazaResults', () => {
  it('keeps an optional footer within its matching section and skips empty model tables', () => {
    const wrapper = mount(PlazaResults, {
      props: {
        sections: [
          { platform: 'deepseek', label: 'DeepSeek', rows: [] },
          { platform: 'openai', label: 'OpenAI', rows: groupedRows() },
        ],
      },
      slots: {
        'section-footer': ({ section }: { section: { platform: string } }) => section.platform === 'deepseek'
          ? h('p', { class: 'tool-footer' }, 'Tool details')
          : null,
      },
    })
    const sections = wrapper.findAll(':scope > section')
    expect(sections[0].get('.tool-footer').text()).toBe('Tool details')
    expect(sections[0].find('table').exists()).toBe(false)
    expect(sections[0].text()).not.toContain('0 个模型')
    expect(sections[1].find('.tool-footer').exists()).toBe(false)
    expect(sections[1].find('table').exists()).toBe(true)
  })

  it('renders section headings and notes, forwards display options, and relays actual table events', async () => {
    const wrapper = mount(PlazaResults, {
      props: {
        sections: [{ platform: 'openai', label: 'OpenAI', note: '示例价格说明', rows: groupedRows() }],
        showGroups: true,
        showOfficial: false,
      },
    })
    expect(wrapper.get('h2').text()).toBe('OpenAI')
    expect(wrapper.get('header').text()).toContain('1 个模型')
    expect(wrapper.get('header').text()).toContain('示例价格说明')
    expect(wrapper.get('section').classes()).toContain('border-green-500/35')
    expect(wrapper.get('tbody').text()).not.toContain('官方')

    await wrapper.get('tbody button[aria-label]').trigger('click')
    expect(wrapper.emitted('copy-model')).toEqual([['sample-model']])
    await wrapper.get('details button[title="切到「Secondary」的实付价"]').trigger('click')
    expect(wrapper.emitted('select-group')).toEqual([[2]])

    await wrapper.setProps({ showOfficial: true, showGroups: false, isGroupMode: true })
    expect(wrapper.get('tbody').text()).toContain('官方')
    expect(wrapper.find('details').exists()).toBe(false)
    expect(wrapper.get('tbody').text()).not.toContain('最低')
  })

  it('uses the supplied translator in both section headers and table controls', async () => {
    const translate = (key: string, values?: Record<string, string | number>) => {
      if (key === 'modelPlaza.section.models') return `${values?.count} models`
      if (key === 'modelPlaza.table.copyModelId') return `Copy ${values?.model}`
      return `translated:${key}`
    }
    const wrapper = mount(PlazaResults, {
      props: {
        sections: [{ platform: 'cn', label: 'Domestic', rows: groupedRows() }],
        translate,
      },
    })
    expect(wrapper.get('header').text()).toContain('1 models')
    expect(wrapper.get('thead').text()).toContain('translated:modelPlaza.table.model')
    expect(wrapper.get('tbody button[aria-label]').attributes('aria-label')).toBe('Copy sample-model')
    await wrapper.get('tbody button[aria-label]').trigger('click')
    expect(wrapper.emitted('copy-model')).toEqual([['sample-model']])
  })
})

describe('Portal model plaza integration', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('hides the recommendation switch and shows the full catalog when the public IDs are empty', async () => {
    const groups = [group(), group({ id: 2, name: 'Secondary', models: [model({ name: 'another-model' })] })]
    vi.stubGlobal('fetch', vi.fn(async (path: string) => ({
      ok: true,
      json: async () => ({ data: path === '/api/v1/model-plaza'
        ? { groups }
        : { key_recommended_group_ids: [], key_recommended_label: 'Starter picks' } }),
    })))

    const wrapper = mount(PricingPlaza)
    await flushPromises()
    expect(wrapper.find('[data-recommendation-controls] [role="group"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-group-choice]').map(button => button.attributes('data-group-choice'))).toEqual(['1', '2'])
    expect(wrapper.text()).toContain('sample-model')
    expect(wrapper.text()).toContain('another-model')
  })

  it('shows selected group details independently of search results and hides them when selection is cleared', async () => {
    const selected = group({
      name: 'Full group name shown without truncation',
      description: 'Selected group description',
      image_rate_independent: true,
      image_rate_multiplier: 0.25,
      peak_rate_enabled: true,
      peak_start: '14:00',
      peak_end: '18:00',
      peak_rate_multiplier: 2,
    })
    vi.stubGlobal('fetch', vi.fn(async (path: string) => ({
      ok: true,
      json: async () => ({ data: path === '/api/v1/model-plaza'
        ? { groups: [selected] }
        : { server_utc_offset: '+08:00' } }),
    })))

    const wrapper = mount(PricingPlaza)
    await flushPromises()
    expect(wrapper.text()).not.toContain(selected.description)

    await wrapper.get('button[data-group-choice]').trigger('click')
    const summary = wrapper.get('[data-plaza-group-summary]')
    expect(summary.text()).toContain(selected.name)
    expect(summary.text()).toContain('×0.5')
    expect(summary.text()).toContain(selected.description)
    expect(summary.text()).toContain('生图独立倍率 0.25x')
    expect(summary.text()).toContain('高峰时段 14:00-18:00')
    expect(summary.text()).toContain('UTC+08:00')

    await wrapper.get('input[type="text"]').setValue('missing-model')
    expect(wrapper.text()).toContain('没有匹配的模型')
    expect(wrapper.get('[data-plaza-group-summary]').text()).toContain(selected.description)

    await wrapper.get('button[data-group-all]').trigger('click')
    expect(wrapper.text()).not.toContain(selected.description)
  })

  it('drops group details when a platform or recommendation change excludes the selection', async () => {
    const recommended = group({ id: 1 })
    const other = group({ id: 2, platform: 'anthropic', description: 'Other group details' })
    vi.stubGlobal('fetch', vi.fn(async (path: string) => ({
      ok: true,
      json: async () => ({ data: path === '/api/v1/model-plaza'
        ? { groups: [recommended, other] }
        : { key_recommended_group_ids: [recommended.id] } }),
    })))

    const wrapper = mount(PricingPlaza)
    await flushPromises()
    const [recommendedScope, allScope] = wrapper.get('[role="group"]').findAll('button')
    const allPlatforms = wrapper.get('button.segment:first-child')
    expect(recommendedScope.attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('button[data-group-choice="2"]').exists()).toBe(false)
    await wrapper.get('button[data-group-choice="1"]').trigger('click')
    expect(wrapper.get('[data-plaza-group-summary]').text()).toContain(recommended.name)
    await allScope.trigger('click')
    expect(wrapper.get('[data-plaza-group-summary]').text()).toContain(recommended.name)
    await allPlatforms.trigger('click')
    const selectOtherGroup = () => wrapper.get('button[data-group-choice="2"]').trigger('click')
    await selectOtherGroup()
    expect(wrapper.get('[data-plaza-group-summary]').text()).toContain(other.description)

    const openaiTab = wrapper.findAll('button').find((button) => button.text().startsWith('OpenAI'))
    await openaiTab?.trigger('click')
    expect(wrapper.find('[data-plaza-group-summary]').exists()).toBe(false)

    await allPlatforms.trigger('click')
    await selectOtherGroup()
    expect(wrapper.get('[data-plaza-group-summary]').text()).toContain(other.description)

    await recommendedScope.trigger('click')
    expect(wrapper.find('[data-plaza-group-summary]').exists()).toBe(false)
    expect(wrapper.find('button[data-group-choice="2"]').exists()).toBe(false)
  })

  it('uses shared model and tool filters, and toggles only the official price references', async () => {
    const catalog = [group({
      platform: 'deepseek',
      models: [model({ platform: 'deepseek' })],
      tool_pricing: [{ tool: 'asr', price: 0.75, unit: 'per_hour', currency: 'CNY' }],
    })]
    const fetch = vi.fn(async (path: string, _options: RequestInit) => ({
      ok: true,
      json: async () => ({ data: path === '/api/v1/model-plaza' ? { groups: catalog } : {} }),
    }))
    vi.stubGlobal('fetch', fetch)

    const wrapper = mount(PricingPlaza)
    await flushPromises()
    expect(wrapper.findComponent(ModelPlaza).exists()).toBe(true)
    expect(fetch.mock.calls).toEqual([
      ['/api/v1/settings/public', expect.objectContaining({ credentials: 'omit' })],
      ['/api/v1/model-plaza', expect.objectContaining({ credentials: 'omit' })],
    ])
    expect(wrapper.findAll('summary[aria-label]').map(node => node.attributes('aria-label')))
      .toEqual(['工具 ID 说明'])
    expect(wrapper.text()).toContain('官方 $10')
    expect(wrapper.text()).toContain('¥0.75')
    await wrapper.get<HTMLInputElement>('[role="switch"]').setValue(false)
    expect(wrapper.text()).not.toContain('官方 $10')
    expect(wrapper.text()).toContain('$1')
    expect(wrapper.text()).toContain('¥0.75')

    await wrapper.get('input[type="text"]').setValue('deepseek-tools-asr')
    expect(wrapper.text()).not.toContain('sample-model')
    expect(wrapper.text()).toContain('¥0.75')
    expect(wrapper.findAll('table')).toHaveLength(1)
    const example = wrapper.get('button[aria-expanded]')
    await example.trigger('click')
    expect(example.attributes('aria-expanded')).toBe('true')
    await example.trigger('keydown', { key: 'Escape' })
    expect(example.attributes('aria-expanded')).toBe('false')
    await wrapper.get('button[aria-label="清空搜索"]').trigger('click')
    expect(wrapper.text()).toContain('sample-model')
    expect(fetch).toHaveBeenCalledTimes(2)
  })
})

describe('published actual-cost models', () => {
  const video = {
    id: 'same', name: 'Motion', capability: 'video', enabled: true, available: true, verified: true,
    max_cost: '2', estimated_max_credit: 1, units: ['video_second', 'video_token']
  }
  const entries = [
    video,
    { ...video, name: 'Rank', capability: 'rerank', units: ['search_unit'] },
    { ...video, id: 'withdrawn', available: false },
    { ...video, id: 'not-confirmed', verified: false },
    { ...video, id: 'paused', enabled: false },
    { ...video, id: 'bad', capability: 'VIDEO' }
  ]

  it('scopes models by group, capability and exact ID, ignoring channel prices and defaults', async () => {
    const groups = [
      group({ models: [model({ name: 'same' })] }),
      group({ id: 2, name: 'Visual', models: [model({ name: 'legacy' })],
        model_hub: { icon: '/ops-assets/sample.svg', models: entries } }),
      group({ id: 3, name: 'Other', model_hub: { models: [{ ...video, name: 'Slow', units: [] }] } }),
      group({ id: 4, name: 'Empty', model_hub: { models: [] } })
    ]
    const rows = buildPlazaRows(groups, 'all')
    expect(rows.map(row => row.name)).toEqual(['same', 'same', 'same', 'same'])
    expect(new Set(rows.map(row => row.key)).size).toBe(4)
    expect(buildPlazaRows(groups, 4)).toEqual([])
    const wrapper = mount(ModelPlaza, { props: {
      initialScope: 'all', response: { description: '', cn_prefixes: ['same'], groups }
    } })
    const other = wrapper.findAll('fieldset[aria-label="平台"] button').find(b => b.text().includes('其他'))
    await other!.trigger('click')
    expect(wrapper.find('[data-group-choice="1"]').exists()).toBe(false)
    expect(wrapper.get('[data-group-choice="2"] img').attributes('src')).toBe('/ops-assets/sample.svg')
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
    expect(wrapper.text()).toContain('按实际用量')
    await wrapper.get('[data-group-choice="2"]').trigger('click')
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(wrapper.text()).toContain('POST /v1/videos')
    expect(wrapper.text()).toContain('POST /v1/rerank')
    expect(wrapper.text()).toContain('视频秒数 · 视频 Token')
    expect(wrapper.text()).toContain('搜索单元')
    expect(wrapper.text()).toContain('按实际费用 × 生效倍率')
    expect(wrapper.text()).toContain('暂无参考单价')
    expect(wrapper.text()).toContain('单次最高预留')
    expect(wrapper.text()).toContain('1 额度')
    expect(wrapper.text()).not.toContain('$1')
    expect(wrapper.text()).not.toMatch(/最低价|按次计费|官方价格|按人民币|legacy|Slow|withdrawn|paused/)
    await wrapper.get('[data-capability="rerank"]').trigger('click')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.text()).toContain('POST /v1/rerank')
    expect(wrapper.text()).not.toContain('POST /v1/videos')
    await wrapper.get('[data-group-choice="3"]').trigger('click')
    expect(wrapper.find('[data-capability]').exists()).toBe(false)
    expect(wrapper.text()).toContain('Slow')
    await wrapper.get('[data-group-choice="2"]').trigger('click')
    await wrapper.get('input[type="text"]').setValue('motion')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    await wrapper.get('[data-copy-model]').trigger('click')
    expect(wrapper.emitted('copy-model')).toEqual([['same']])
  })

  it('shows per-option credits separately from USD and holds, and keeps like-for-like tiers together', async () => {
    const rate = { unit: 'second', variant: 'video_with_audio', resolution: '480p',
      usd: '0.123456', credit: '0.246912', estimated: true }
    const item = { ...video, reference_prices: [
      rate, { ...rate, variant: 'video_without_audio' }, { ...rate, variant: 'video_input' },
      { ...rate, resolution: '720p' }, { ...rate, resolution: '1080p' },
      { ...rate, unit: 'million_tokens', estimated: false, usd: '12', credit: '24' }
    ] }
    const hub = group({ user_rate_multiplier: 2, models: [], model_hub: { models: [item] } })
    const wrapper = mount(ModelPlaza, { props: {
      initialScope: 'all', response: { description: '', groups: [hub] }
    } })
    const prices = wrapper.get('[data-hub-prices]')
    expect(prices.findAll('[role=rowheader]').map(cell => cell.text())).toEqual(
      ['480p', '720p', '1080p'].map(r => expect.stringContaining('视频（含音频） · ' + r)))
    expect(prices.text()).toContain('每秒')
    expect(prices.text()).toContain('0.2469 额度')
    expect(prices.text()).toContain('US$0.1235')
    expect(prices.text()).toContain('24 帧/秒')
    expect(prices.text()).toContain('输入和输出时长都可能计费')
    expect(prices.text()).not.toContain('单次最高预留')
    const more = prices.get('button')
    await more.trigger('click')
    expect(more.attributes('aria-expanded')).toBe('true')
    expect(prices.text()).toContain('视频（无音频）')
    expect(prices.text()).toContain('含参考视频')
    expect(prices.text()).toContain('每百万 Token')
    expect(prices.text()).toContain('24 额度')
    await wrapper.get('[role=switch]').setValue(false)
    expect(prices.text()).not.toContain('US$')
    expect(prices.text()).toContain('0.2469 额度')
    expect(more.attributes('aria-expanded')).toBe('true')
    await more.trigger('click')
    expect(prices.findAll('[role=rowheader]')).toHaveLength(3)
  })

  it('keeps tiny decimals and zero credits distinct from missing or invalid quotes', () => {
    const sample = { unit: 'second', variant: 'video_input', usd: '0.000000012345', credit: '0' }
    const item = { ...video, reference_prices: [
      sample, { ...sample, variant: 'unknown' }, { ...sample, unit: 'invalid' },
      { ...sample, usd: '-1' }, { ...sample, usd: 'NaN' }, { ...sample, credit: '' },
      { ...sample, quality: '=X' }, { ...sample, resolution: 'private' },
    ] }
    const hub = group({ user_rate_multiplier: 0, models: [], model_hub: { models: [item] } })
    const wrapper = mount(ModelPlaza, { props: {
      initialScope: 'all', response: { description: '', groups: [hub] }
    } })
    const prices = wrapper.get('[data-hub-prices]')
    expect(prices.findAll('[role=rowheader]')).toHaveLength(1)
    expect(prices.text()).toContain('输入视频')
    expect(prices.text()).toContain('US$0.00000001235')
    expect(prices.text()).toContain('0 额度')
    expect(prices.text()).not.toContain('估算')
  })

  it('shares recommendation filtering with the anonymous portal and removes withdrawn listings', async () => {
    const hub = group({ id: 2, name: 'Featured', models: [], model_hub: { models: [video] } })
    const wrapper = mount(ModelPlaza, { props: {
      initialScope: 'recommended', publicSettings: { key_recommended_group_ids: [2] },
      response: { description: '', groups: [group(), hub] }
    } })
    expect(wrapper.text()).toContain('Motion')
    expect(wrapper.text()).not.toContain('sample-model')
    await wrapper.setProps({ response: { description: '', groups: [
      group(), { ...hub, model_hub: { models: [] } }
    ] } })
    expect(wrapper.find('[data-group-choice="2"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Motion')
    expect(wrapper.text()).toContain('sample-model')
  })
})
