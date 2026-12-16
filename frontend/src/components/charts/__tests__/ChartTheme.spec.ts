import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { Doughnut, Line } from 'vue-chartjs'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import { tokenParts } from '@/features/sources/console/dashboard/tokens'
import { appearance, resolvePalette } from '@/features/sources/useAppearance'
import { distributionColors } from '@/features/sources/usage/distributionColors'
import TokenUsageTrend from '../TokenUsageTrend.vue'
import ModelDistributionChart from '../ModelDistributionChart.vue'
import UserBreakdownSubTable from '../UserBreakdownSubTable.vue'

vi.mock('@/api/admin/dashboard', () => ({ getUserBreakdown: vi.fn() }))
vi.mock('vue-chartjs', () => ({
  Line: { props: ['data', 'options', 'datasetIdKey'], template: '<canvas />' },
  Doughnut: { props: ['data', 'options'], template: '<canvas />' }
}))

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  document.body.removeAttribute('style')
  appearance().reset()
  appearance().configure({})
})

const point = {
  date: '2026-05-08', requests: 1234, total_tokens: 2400, input_tokens: 1000, output_tokens: 400,
  cache_creation_tokens: 500, cache_read_tokens: 500, actual_cost: 0.0023, cost: 0.127
}
const chartPlugins = () => ({
  plugins: [createI18n({ legacy: false, locale: 'zh', messages: { en, zh } })]
})

describe('Chart theme and localization', () => {
  it('keeps dataset identities, area fills and precision when the locale changes', async () => {
    const options = chartPlugins()
    const wrapper = mount(TokenUsageTrend, { props: { trendData: [point], embedded: true }, global: options })
    const line = wrapper.getComponent(Line)
    const series = () => line.props('data').datasets
    const callbacks = () => line.props('options').plugins.tooltip.callbacks
    expect(line.props('datasetIdKey')).toBe('id')
    expect(line.props('options').locale).toBe('zh')
    expect(series().map(({ label }: { label: string }) => label)).toEqual([
      '输入', '输出', '缓存写入', '缓存读取', '缓存命中率'
    ])
    tokenParts.forEach(({ key, color }, i) => {
      expect(series()[i]).toMatchObject({
        id: key, data: [point[key]], borderColor: color, backgroundColor: `${color}20`, fill: true, tension: 0.3
      })
    })
    expect(series()[4]).toMatchObject({ data: [25], fill: false, yAxisID: 'yPercent', borderDash: [5, 5] })
    expect(callbacks().label({ dataset: series()[0], raw: 1000 })).toBe('输入: 1.00K')
    expect(callbacks().label({ dataset: series()[4], raw: 25 })).toBe('缓存命中率: 25.0%')
    expect(callbacks().footer([{ dataIndex: 0 }])).toBe('实际: $0.0023 | 标准: $0.127')
    const ids = series().map(({ id }: { id: string }) => id)
    options.plugins[0].global.locale.value = 'en'
    await nextTick()
    expect(line.props('options').locale).toBe('en')
    expect(series().map(({ id }: { id: string }) => id)).toEqual(ids)
    expect(series().map(({ label }: { label: string }) => label)).toEqual([
      'Input', 'Output', 'Cache write', 'Cache Read', 'Cache hit rate'
    ])
    expect(callbacks().footer([{ dataIndex: 0 }])).toBe('Actual: $0.0023 | Standard: $0.127')
  })

  it('tracks neutral-only changes, accent and mode in place without recoloring token categories', async () => {
    const theme = appearance()
    theme.setMode('light')
    const wrapper = mount(TokenUsageTrend, { props: { trendData: [point] }, global: chartPlugins() })
    const line = wrapper.getComponent(Line)
    const options = () => line.props('options')
    const datasets = line.props('data').datasets
    const lightPercent = options().scales.yPercent.ticks.color
    const style = document.body.style
    style.setProperty('--console-text', '#4d453c')
    style.setProperty('--console-line', '#e5dfd5')
    style.setProperty('--console-surface', '#fffefa')
    style.setProperty('--console-strong', '#28231e')
    style.setProperty('--console-radius-control', '0px')
    theme.configure({ console_theme_neutral: 'warm' })
    await nextTick()
    const { scales, plugins } = options()
    expect(scales.x.grid.color).toBe('#e5dfd5')
    expect(scales.y.grid.color).toBe(scales.x.grid.color)
    expect(scales.yPercent.grid.drawOnChartArea).toBe(false)
    expect(scales.y.ticks.color).toBe('#4d453c')
    expect(plugins.legend.labels.color).toBe(scales.y.ticks.color)
    expect(plugins.tooltip).toMatchObject({
      backgroundColor: '#fffefa', titleColor: '#28231e', bodyColor: '#4d453c', footerColor: '#28231e', cornerRadius: 0
    })
    theme.setColor('teal')
    await nextTick()
    expect(options().plugins.tooltip.borderColor).toBe(resolvePalette('teal').colors[700])
    document.body.removeAttribute('style')
    theme.setMode('dark')
    await nextTick()
    expect(options().scales.yPercent.ticks.color).not.toBe(lightPercent)
    expect(options().plugins.tooltip.borderColor).toBe(resolvePalette('teal').colors[400])
    expect(options().plugins.tooltip.backgroundColor).not.toBe('#fffefa')
    expect(line.props('data').datasets).toEqual(datasets)
    expect(wrapper.getComponent(Line).element).toBe(line.element)
  })

  it('honors reduced motion on both chart types, including the standalone trend', async () => {
    const match = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query => ({
      ...match(query), matches: query.includes('prefers-reduced-motion')
    }))
    const trend = mount(TokenUsageTrend, { props: { trendData: [point] }, global: chartPlugins() })
    const model = mount(ModelDistributionChart, { props: { modelStats: [{ ...point, model: 'a' }] }, global: chartPlugins() })
    await nextTick()
    expect(trend.getComponent(Line).props('options').animation).toBe(false)
    expect(model.getComponent(Doughnut).props('options').animation).toBe(false)
  })

  it('reserves the neutral Others swatch even when the ranking exceeds the palette', async () => {
    const rankingItems = Array.from({ length: distributionColors.length + 1 }, (_, index) => ({
      user_id: index + 1, username: '', email: '', requests: 1, tokens: 1, actual_cost: 1
    }))
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats: [], enableRankingView: true, rankingItems, rankingTotalActualCost: rankingItems.length + 1
      },
      global: chartPlugins()
    })
    await wrapper.findAll('button')[1].trigger('click')
    const chart = wrapper.getComponent(Doughnut)
    const { labels, datasets } = chart.props('data')
    expect(labels[0]).toBe('#1 用户 #1')
    expect(labels.at(-1)).toBe('其他')
    const colors = datasets[0].backgroundColor
    expect(colors).toEqual([...distributionColors, distributionColors[0], '#94a3b8'])
    expect(wrapper.findAll('.distribution-swatch')).toHaveLength(labels.length)
    expect(chart.props('options').plugins.tooltip.callbacks.label({
      dataset: datasets[0], label: labels.at(-1), raw: 1
    })).toBe(`其他: $1.00 (${(100 / labels.length).toFixed(1)}%)`)
    const previous = chart.props('options').elements.arc.borderColor
    appearance().toggleDark()
    await nextTick()
    expect(chart.props('options').elements.arc.borderColor).not.toBe(previous)
    expect(chart.props('data').datasets[0].backgroundColor).toEqual(colors)
  })

  it('labels compact breakdown fields and localizes the fallback user without exposing hidden costs', () => {
    const wrapper = mount(UserBreakdownSubTable, {
      props: {
        items: [{ ...point, user_id: 1, email: '', account_cost: 100, cache_tokens: 1000 }],
        showAccountCost: false
      },
      global: chartPlugins()
    })
    expect(wrapper.get('td').text()).toBe('用户 #1')
    const cells = wrapper.findAll('td[data-label]')
    expect(cells.map(cell => cell.attributes('data-label'))).toEqual(['请求', 'Token', '实际', '标准'])
    expect(cells.map(cell => cell.text())).toEqual(['1,234', '2.40K', '$0.0023', '$0.127'])
  })
})
