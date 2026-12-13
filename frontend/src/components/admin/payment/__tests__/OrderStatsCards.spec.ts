import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { DashboardStats } from '@/types/payment'
import OrderStatsCards from '../OrderStatsCards.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const stats: DashboardStats = {
  today_amount: { USD: 5.4, EUR: 1.23 },
  total_amount: { USD: 27, EUR: 3.57 },
  avg_amount: { USD: 6.75, EUR: 1.19 },
  today_count: 2,
  total_count: 7,
  daily_series: [],
  payment_methods: [],
  top_users: {}
}

const money = (currency: string, value: number) => value.toLocaleString(undefined, { style: 'currency', currency })

describe('OrderStatsCards', () => {
  it('orders amounts by currency within each metric and keeps the matching order counts', () => {
    const wrapper = mount(OrderStatsCards, { props: { stats } })
    const cells = wrapper.get('.metric-grid').findAll('.metric-cell')
    expect(cells.map(cell => cell.get('.metric-label').text())).toEqual([
      'payment.admin.todayRevenue', 'payment.admin.totalRevenue', 'payment.admin.todayOrders', 'payment.admin.avgAmount'
    ])
    const amounts = (index: number) => cells[index].findAll('.metric-value span').map(amount => amount.text())
    expect(amounts(0)).toEqual([money('EUR', 1.23), money('USD', 5.4)])
    expect(cells[0].get('.metric-detail').text()).toBe('2 payment.admin.orders')
    expect(amounts(1)).toEqual([money('EUR', 3.57), money('USD', 27)])
    expect(cells[1].get('.metric-detail').text()).toBe('7 payment.admin.orders')
    expect(cells[2].get('.metric-value').text()).toBe('2')
    expect(amounts(3)).toEqual([money('EUR', 1.19), money('USD', 6.75)])
  })

  it('keeps zero counts and never invents a currency for empty amounts', () => {
    const wrapper = mount(OrderStatsCards, { props: { stats: {
      ...stats, today_amount: {}, total_amount: {}, avg_amount: {}, today_count: 0, total_count: 0
    } } })
    expect(wrapper.findAll('.metric-grid .metric-cell')).toHaveLength(4)
    expect(wrapper.findAll('.metric-value').map(value => value.text())).toEqual(['—', '—', '0', '—'])
    expect(wrapper.findAll('.metric-detail').map(detail => detail.text())).toEqual(['0 payment.admin.orders', '0 payment.admin.orders'])
  })
})
