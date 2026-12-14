import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import type { UserBreakdownResponse } from '@/api/admin/dashboard'
import UserBreakdownSubTable from '../UserBreakdownSubTable.vue'
import ModelDistributionChart from '../ModelDistributionChart.vue'

const { getUserBreakdown } = vi.hoisted(() => ({ getUserBreakdown: vi.fn() }))
vi.mock('@/api/admin/dashboard', () => ({ getUserBreakdown }))

const messages: Record<string, string> = {
  'admin.dashboard.modelDistribution': 'Model Distribution',
  'admin.dashboard.modelSpendingRanking': 'Model Spending Ranking',
  'admin.dashboard.spendingRankingTitle': 'User Spending Ranking',
  'admin.dashboard.viewModelDistribution': 'Model Distribution',
  'admin.dashboard.viewSpendingRanking': 'User Spending Ranking',
  'admin.dashboard.spendingRankingUser': 'User',
  'admin.dashboard.spendingRankingRequests': 'Requests',
  'admin.dashboard.spendingRankingTokens': 'Tokens',
  'admin.dashboard.spendingRankingSpend': 'Spend',
  'admin.dashboard.spendingRankingOther': 'Others',
  'admin.dashboard.model': 'Model',
  'admin.dashboard.requests': 'Requests',
  'admin.dashboard.tokens': 'Tokens',
  'admin.dashboard.actual': 'Actual',
  'admin.dashboard.accountCost': 'Account Cost',
  'admin.dashboard.standard': 'Standard',
  'admin.dashboard.metricTokens': 'By Tokens',
  'admin.dashboard.metricActualCost': 'By Actual Cost',
  'admin.dashboard.noDataAvailable': 'No data available',
  'admin.redeem.userPrefix': 'User #{id}',
}

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => {
        const message = messages[key] ?? key
        return params
          ? message.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name]))
          : message
      },
    }),
  }
})

vi.mock('vue-chartjs', () => ({
  Doughnut: {
    props: ['data'],
    template: '<div class="chart-data">{{ JSON.stringify(data) }}</div>',
  },
}))

function deferredBreakdown() {
  let resolve!: (value: UserBreakdownResponse) => void
  const promise = new Promise<UserBreakdownResponse>(done => { resolve = done })
  return { promise, resolve }
}

function breakdown(email: string): UserBreakdownResponse {
  return {
    users: [{ user_id: 1, email, requests: 2, input_tokens: 3, output_tokens: 4,
      cache_tokens: 0, total_tokens: 7, cost: 1, actual_cost: 1, account_cost: 1 }],
    start_date: '',
    end_date: ''
  }
}

describe('ModelDistributionChart', () => {
  const modelStats = [
    {
      model: 'model-a',
      requests: 8,
      input_tokens: 100,
      output_tokens: 50,
      cache_creation_tokens: 0,
      cache_read_tokens: 0,
      total_tokens: 1000,
      cost: 1.5,
      actual_cost: 0.2,
    },
    {
      model: 'model-b',
      requests: 3,
      input_tokens: 40,
      output_tokens: 20,
      cache_creation_tokens: 0,
      cache_read_tokens: 0,
      total_tokens: 500,
      cost: 0.5,
      actual_cost: 1.4,
    },
  ]

  it('uses total_tokens and token ordering by default', () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    expect(chartData.labels).toEqual(['model-a', 'model-b'])
    expect(chartData.datasets[0].data).toEqual([1000, 500])

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('model-a')
    expect(rows[1].text()).toContain('model-b')

    const options = (wrapper.vm as any).$?.setupState.doughnutOptions
    const label = options.plugins.tooltip.callbacks.label({
      label: 'model-a',
      raw: 1000,
      dataset: { data: [1000, 500] },
    })
    expect(label).toBe('model-a: 1.00K (66.7%)')
  })

  it('uses actual_cost and reorders rows in actual cost mode', () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
        metric: 'actual_cost',
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    expect(chartData.labels).toEqual(['model-b', 'model-a'])
    expect(chartData.datasets[0].data).toEqual([1.4, 0.2])

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('model-b')
    expect(rows[1].text()).toContain('model-a')

    const options = (wrapper.vm as any).$?.setupState.doughnutOptions
    const label = options.plugins.tooltip.callbacks.label({
      label: 'model-b',
      raw: 1.4,
      dataset: { data: [1.4, 0.2] },
    })
    expect(label).toBe('model-b: $1.40 (87.5%)')
  })

  it('requires both flags for three views and keeps the existing metric controls otherwise', async () => {
    const wrapper = mount(ModelDistributionChart, {
      props: { modelStats, enableRankingView: true },
    })
    const buttons = () => wrapper.findAll('button').map(button => button.text())
    expect(buttons()).toEqual(['Model Distribution', 'User Spending Ranking'])
    expect(wrapper.get('tbody tr').text()).toContain('model-a')
    await wrapper.setProps({ enableRankingView: false, spendingViews: true, showMetricToggle: true })
    expect(buttons()).toEqual(['By Tokens', 'By Actual Cost'])
    expect(wrapper.get('h3').text()).toBe('Model Distribution')
    await wrapper.findAll('button')[1].trigger('click')
    expect(wrapper.emitted('update:metric')).toEqual([['actual_cost']])
    await wrapper.setProps({ metric: 'actual_cost' })
    expect(wrapper.get('tbody tr').text()).toContain('model-b')
    expect(wrapper.emitted('view-change')).toBeUndefined()
    await wrapper.setProps({ enableRankingView: true, showMetricToggle: false })
    expect(wrapper.get('h3').text()).toBe('Model Spending Ranking')
    await wrapper.findAll('button')[1].trigger('click')
    await wrapper.setProps({ spendingViews: false })
    expect(wrapper.get('h3').text()).toBe('User Spending Ranking')
    await wrapper.setProps({ enableRankingView: false })
    expect(wrapper.get('h3').text()).toBe('Model Distribution')
    expect(wrapper.emitted('view-change')).toEqual([['spending_ranking'], ['model_distribution']])
    wrapper.unmount()
  })

  it('uses the same models, chart, tooltip and expanded detail when switching spend and token order', async () => {
    getUserBreakdown.mockReset().mockResolvedValueOnce(breakdown('model-detail'))
    const wrapper = mount(ModelDistributionChart, {
      props: { modelStats, enableRankingView: true, spendingViews: true, showMetricToggle: true },
    })
    const buttons = wrapper.findAll('button')
    expect(buttons.map(button => button.text())).toEqual([
      'Model Spending Ranking', 'User Spending Ranking', 'Model Distribution',
    ])
    const [spend, , distribution] = buttons
    const chart = () => JSON.parse(wrapper.get('.chart-data').text())
    const models = () => wrapper.findAll('.distribution-results > table > tbody > tr > td[title]').map(cell => cell.attributes('title'))
    const tooltip = (wrapper.vm as any).$?.setupState.doughnutOptions.plugins.tooltip.callbacks.label
    expect(spend.attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('h3').text()).toBe('Model Spending Ranking')
    expect(models()).toEqual(['model-b', 'model-a'])
    expect(chart().labels).toEqual(models())
    expect(chart().datasets[0].data).toEqual([1.4, 0.2])
    expect(tooltip({ label: 'model-b', raw: 1.4, dataset: chart().datasets[0] })).toBe('model-b: $1.40 (87.5%)')
    expect(wrapper.findAll('thead th').map(cell => cell.text())).toEqual([
      'Model', 'Requests', 'Tokens', 'Actual', 'Account Cost', 'Standard',
    ])
    await spend.trigger('click')
    expect(wrapper.emitted('view-change')).toBeUndefined()
    expect(getUserBreakdown).not.toHaveBeenCalled()
    await wrapper.get('td[title="model-b"]').trigger('click')
    await flushPromises()
    expect(getUserBreakdown).toHaveBeenCalledWith(expect.objectContaining({ model: 'model-b' }), expect.anything())
    expect(wrapper.getComponent(UserBreakdownSubTable).text()).toContain('model-detail')

    await wrapper.setProps({ metric: 'actual_cost' })
    await distribution.trigger('click')
    expect(distribution.attributes('aria-pressed')).toBe('true')
    expect(models()).toEqual(['model-a', 'model-b'])
    expect(chart().labels).toEqual(models())
    expect(chart().datasets[0].data).toEqual([1000, 500])
    expect(tooltip({ label: 'model-a', raw: 1000, dataset: chart().datasets[0] })).toBe('model-a: 1.00K (66.7%)')
    expect(wrapper.getComponent(UserBreakdownSubTable).text()).toContain('model-detail')
    await spend.trigger('click')
    expect(models()).toEqual(['model-b', 'model-a'])
    expect(getUserBreakdown).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('update:metric')).toBeUndefined()
    expect(wrapper.emitted('view-change')).toEqual([['model_distribution'], ['model_distribution']])
    wrapper.unmount()
  })

  it('keeps the user ranking, Others and click behavior with only the two dashboard event keys', async () => {
    getUserBreakdown.mockReset()
    const item = { user_id: 1, email: '', username: 'example', actual_cost: 1, requests: 2, tokens: 3 }
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats, enableRankingView: true, spendingViews: true,
        rankingItems: [item], rankingTotalActualCost: 2,
      },
    })
    const [spend, users, distribution] = wrapper.findAll('button')
    await users.trigger('click')
    expect(users.attributes('aria-pressed')).toBe('true')
    expect(JSON.parse(wrapper.get('.chart-data').text()).labels).toEqual(['#1 example', 'Others'])
    const rows = wrapper.findAll('tbody tr')
    await rows[0].trigger('click')
    await rows[1].trigger('click')
    expect(wrapper.emitted('ranking-click')).toEqual([[item]])
    await distribution.trigger('click')
    expect(wrapper.get('tbody tr').text()).toContain('model-a')
    await users.trigger('click')
    await spend.trigger('click')
    expect(wrapper.get('tbody tr').text()).toContain('model-b')
    expect(wrapper.emitted('view-change')).toEqual([
      ['spending_ranking'], ['model_distribution'], ['spending_ranking'], ['model_distribution'],
    ])
    expect(getUserBreakdown).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('can hide account cost for user usage stats without account_cost', () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
        showAccountCost: false,
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    expect(wrapper.text()).not.toContain('Account Cost')
    expect(wrapper.findAll('thead th')).toHaveLength(5)
    expect(wrapper.findAll('tbody tr')[0].findAll('td')).toHaveLength(5)
  })

  it.each([
    ['dates', { startDate: '2026-01-02', endDate: '2026-01-03' }, { start_date: '2026-01-02', end_date: '2026-01-03' }],
    ['filters', { filters: { group_id: 2 } }, { group_id: 2 }],
    ['source settings', { source: 'upstream' }, { model_source: 'upstream' }]
  ] as const)('discards in-flight breakdowns when %s change, even after reopening the same row', async (_, props, expected) => {
    const old = deferredBreakdown()
    const latest = deferredBreakdown()
    getUserBreakdown.mockReset().mockReturnValueOnce(old.promise).mockReturnValueOnce(latest.promise)
    const wrapper = mount(ModelDistributionChart, {
      props: { modelStats, upstreamModelStats: modelStats, startDate: '2026-01-01', endDate: '2026-01-01' }
    })
    const row = () => wrapper.get('td[title="model-a"]')

    try {
      await row().trigger('click')
      expect(wrapper.getComponent(UserBreakdownSubTable).props('loading')).toBe(true)
      const oldSignal = getUserBreakdown.mock.calls[0][1] as AbortSignal
      expect(oldSignal.aborted).toBe(false)
      await wrapper.setProps(props)
      expect(oldSignal.aborted).toBe(true)
      expect(wrapper.findComponent(UserBreakdownSubTable).exists()).toBe(false)
      await row().trigger('click')
      expect(getUserBreakdown).toHaveBeenLastCalledWith(
        expect.objectContaining({ model: 'model-a', ...expected }),
        expect.objectContaining({ aborted: false })
      )

      old.resolve(breakdown('previous-range'))
      await flushPromises()
      expect(wrapper.text()).not.toContain('previous-range')
      expect(wrapper.getComponent(UserBreakdownSubTable).props('loading')).toBe(true)

      latest.resolve(breakdown('current-range'))
      await flushPromises()
      expect(wrapper.getComponent(UserBreakdownSubTable).text()).toContain('current-range')
      expect(wrapper.getComponent(UserBreakdownSubTable).props('loading')).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('invalidates breakdowns after choosing a different model or collapsing and reopening a row', async () => {
    const firstModel = deferredBreakdown()
    const closed = deferredBreakdown()
    const reopened = deferredBreakdown()
    getUserBreakdown.mockReset()
      .mockReturnValueOnce(firstModel.promise).mockReturnValueOnce(closed.promise).mockReturnValueOnce(reopened.promise)
    const wrapper = mount(ModelDistributionChart, { props: { modelStats } })
    const modelB = () => wrapper.get('td[title="model-b"]')

    try {
      await wrapper.get('td[title="model-a"]').trigger('click')
      await modelB().trigger('click')
      expect(getUserBreakdown.mock.calls[0][1].aborted).toBe(true)
      const closedSignal = getUserBreakdown.mock.calls[1][1] as AbortSignal
      expect(closedSignal.aborted).toBe(false)
      await modelB().trigger('click')
      expect(closedSignal.aborted).toBe(true)
      expect(wrapper.findComponent(UserBreakdownSubTable).exists()).toBe(false)
      await modelB().trigger('click')

      firstModel.resolve(breakdown('different-model'))
      closed.resolve(breakdown('collapsed-model'))
      await flushPromises()
      expect(wrapper.getComponent(UserBreakdownSubTable).props('items')).toEqual([])
      expect(wrapper.getComponent(UserBreakdownSubTable).props('loading')).toBe(true)

      reopened.resolve(breakdown('reopened-model'))
      await flushPromises()
      expect(wrapper.getComponent(UserBreakdownSubTable).text()).toContain('reopened-model')
    } finally {
      wrapper.unmount()
    }
  })

  it('aborts a pending breakdown when the chart unmounts', async () => {
    const pending = deferredBreakdown()
    getUserBreakdown.mockReset().mockReturnValueOnce(pending.promise)
    const wrapper = mount(ModelDistributionChart, { props: { modelStats } })

    await wrapper.get('td[title="model-a"]').trigger('click')
    const signal = getUserBreakdown.mock.calls[0][1] as AbortSignal
    expect(signal.aborted).toBe(false)
    wrapper.unmount()
    expect(signal.aborted).toBe(true)
    pending.resolve(breakdown('closed-chart'))
    await flushPromises()
  })

  it('suppresses the empty-model state after a failed load without hiding a successful ranking', async () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats: [],
        modelError: true,
        enableRankingView: true,
        rankingItems: [{ user_id: 1, email: '', username: 'example', actual_cost: 1, requests: 2, tokens: 3 }],
        rankingTotalActualCost: 1,
        rankingTotalRequests: 2,
        rankingTotalTokens: 3
      }
    })

    expect(wrapper.text()).not.toContain('No data available')
    expect(wrapper.find('.chart-data').exists()).toBe(false)
    await wrapper.findAll('button').find(button => button.text() === 'User Spending Ranking')!.trigger('click')
    expect(wrapper.get('tbody').text()).toContain('example')
    wrapper.unmount()
  })

  it('uses the dashboard user label policy and renders Others with a dedicated chart color', async () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats: [],
        enableRankingView: true,
        rankingItems: [
          { user_id: 1, email: 'alpha@example.com', username: 'alpha', actual_cost: 12, requests: 10, tokens: 1000 },
          { user_id: 2, email: 'beta@example.com', username: '   ', actual_cost: 8, requests: 6, tokens: 600 },
          { user_id: 3, email: '   ', username: '', actual_cost: 0, requests: 0, tokens: 0 },
        ],
        rankingTotalActualCost: 30,
        rankingTotalRequests: 20,
        rankingTotalTokens: 2000,
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const rankingButton = wrapper.findAll('button').find((button) => button.text() === 'User Spending Ranking')
    expect(rankingButton).toBeTruthy()
    await rankingButton!.trigger('click')

    await wrapper.setProps({ startDate: '2026-01-02', endDate: '2026-01-03' })
    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    expect(chartData.labels).toEqual([
      '#1 alpha',
      '#2 beta@example.com',
      '#3 User #3',
      'Others',
    ])
    expect(chartData.datasets[0].data).toEqual([12, 8, 0, 10])
    expect(chartData.datasets[0].backgroundColor[0]).toBe('#79b8e5')
    expect(chartData.datasets[0].backgroundColor[3]).toBe('#94a3b8')
    expect(chartData.datasets[0].backgroundColor[3]).not.toBe(chartData.datasets[0].backgroundColor[0])

    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(4)
    expect(rows[0].findAll('td[data-label]').map(cell => cell.attributes('data-label')))
      .toEqual(['Requests', 'Tokens', 'Spend'])
    await rows[0].trigger('click')
    await rows[3].trigger('click')
    expect(wrapper.emitted('ranking-click')).toEqual([[wrapper.props('rankingItems')![0]]])
    expect(rows[0].text()).toContain('alpha')
    expect(rows[0].text()).not.toContain('alpha@example.com')
    expect(rows[1].text()).toContain('beta@example.com')
    expect(rows[2].text()).toContain('User #3')
    expect(rows[3].text()).toContain('Others')
    expect(rows[3].text()).toContain('4')
    expect(rows[3].text()).toContain('400')
    expect(rows[3].text()).toContain('$10.00')
  })
})
