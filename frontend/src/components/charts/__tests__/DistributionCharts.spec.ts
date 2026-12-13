import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { Doughnut } from 'vue-chartjs'
import EndpointDistributionChart from '../EndpointDistributionChart.vue'
import GroupDistributionChart from '../GroupDistributionChart.vue'
import ModelDistributionChart from '../ModelDistributionChart.vue'

const { getUserBreakdown } = vi.hoisted(() => ({ getUserBreakdown: vi.fn() }))
vi.mock('@/api/admin/dashboard', () => ({ getUserBreakdown }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key.split('.').pop() })
}))
vi.mock('vue-chartjs', () => ({
  Doughnut: { props: ['data', 'options'], template: '<canvas />' }
}))

const longName = 'example-with-a-very-long-identifier-that-must-not-displace-the-numbers'
const stats = {
  requests: 12345678, total_tokens: 4567890,
  actual_cost: 0.0023, account_cost: 0.127, cost: 1234
}
const charts = [
  {
    name: 'model',
    component: ModelDistributionChart,
    props: { modelStats: [{ ...stats, model: longName, input_tokens: 0, output_tokens: 0, cache_creation_tokens: 0, cache_read_tokens: 0 }] }
  },
  {
    name: 'group',
    component: GroupDistributionChart,
    props: { groupStats: [{ ...stats, group_id: 1, group_name: longName }] }
  },
  {
    name: 'endpoint',
    component: EndpointDistributionChart,
    props: { endpointStats: [{ ...stats, endpoint: longName }] }
  }
]

describe.each(charts)('$name distribution', ({ component, props }) => {
  it('pairs every compact value with its header, without exposing cost or drill-down to users', async () => {
    getUserBreakdown.mockClear()
    const wrapper = mount(component, {
      props: { ...props, enableBreakdown: false, showAccountCost: false, showMetricToggle: true }
    })
    const row = wrapper.get('tbody tr')
    const cells = row.findAll('td[data-label]')
    const labels = cells.map(cell => cell.attributes('data-label'))
    expect(labels).toEqual(['requests', 'tokens', 'actual', 'standard'])
    expect(labels).toEqual(wrapper.findAll('thead th').slice(1).map(th => th.text()))
    expect(cells.map(cell => cell.text())).toEqual([
      stats.requests.toLocaleString(), '4.57M', '$0.0023', '$1.23K'
    ])
    expect(row.get('td:first-child').attributes('title')).toBe(longName)
    expect(row.findAll('td')).toHaveLength(5)
    await row.trigger('click')
    expect(getUserBreakdown).not.toHaveBeenCalled()
    const [tokens, actual] = wrapper.findAll('button')
    expect(tokens.attributes('aria-pressed')).toBe('true')
    await actual.trigger('click')
    expect(wrapper.emitted('update:metric')).toEqual([['actual_cost']])
    await wrapper.setProps({ metric: 'actual_cost' })
    expect(actual.attributes('aria-pressed')).toBe('true')
    expect(wrapper.getComponent(Doughnut).props('data').datasets[0].data).toEqual([stats.actual_cost])
  })

  it('keeps the admin cost between actual and standard and expands across all six columns', async () => {
    getUserBreakdown.mockResolvedValueOnce({ users: [] })
    const wrapper = mount(component, { props: { ...props, showAccountCost: true } })
    const row = wrapper.get('tbody tr')
    const labels = row.findAll('td[data-label]').map(cell => cell.attributes('data-label'))
    expect(labels).toEqual(['requests', 'tokens', 'actual', 'accountCost', 'standard'])
    expect(labels).toEqual(wrapper.findAll('thead th').slice(1).map(th => th.text()))
    expect(row.get('[data-label="accountCost"]').text()).toBe('$0.127')
    await row.trigger('click')
    await flushPromises()
    expect(wrapper.get('td[colspan]').attributes('colspan')).toBe('6')
    await row.trigger('click')
    expect(wrapper.find('td[colspan]').exists()).toBe(false)
  })
})

it('keeps endpoint source selection, metric ordering and chart labels in sync', async () => {
  const wrapper = mount(EndpointDistributionChart, {
    props: {
      endpointStats: [{ ...stats, endpoint: '/inbound' }],
      endpointPathStats: [
        { ...stats, endpoint: '/path-a' },
        { ...stats, endpoint: '/path-b', total_tokens: 1, actual_cost: 1 }
      ],
      showSourceToggle: true
    }
  })
  const path = wrapper.findAll('button').find(button => button.text() === 'path')!
  await path.trigger('click')
  expect(wrapper.emitted('update:source')).toEqual([['path']])
  await wrapper.setProps({ source: 'path', metric: 'actual_cost' })
  expect(path.attributes('aria-pressed')).toBe('true')
  const chart = wrapper.getComponent(Doughnut).props('data')
  expect(chart.labels).toEqual(['/path-b', '/path-a'])
  expect(chart.datasets[0].data).toEqual([1, stats.actual_cost])
  expect(wrapper.findAll('td[title]').map(cell => cell.text())).toEqual(chart.labels)
})
