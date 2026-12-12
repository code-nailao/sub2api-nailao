import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { Line } from 'vue-chartjs'
import { appearance } from '@/features/sources/useAppearance'
import type { DailyPaymentStats } from '@/types/payment'
import DailyRevenueChart from '../DailyRevenueChart.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-chartjs', () => ({ Line: { props: ['data', 'options'], template: '<canvas />' } }))

enableAutoUnmount(afterEach)

const daily: DailyPaymentStats[] = [
  { date: '2026-01-01', amount: { USD: 1.25 }, count: 1 },
  { date: '2026-01-02', amount: { USD: 0.05, EUR: 2.37 }, count: 3 },
  { date: '2026-01-03', amount: {}, count: 0 }
]

function mountLine(data = daily) {
  return mount(DailyRevenueChart, { props: { data } }).getComponent(Line)
}

describe('DailyRevenueChart', () => {
  it('updates axis, grid and legend colors when the theme changes in place', async () => {
    const theme = appearance()
    const initialMode = theme.state.mode
    try {
      theme.setMode('light')
      const line = mountLine()
      const expectTheme = (color: string, gridColor: string) => {
        const grid = { color: gridColor }
        expect(line.props('options')).toMatchObject({
          scales: {
            x: { grid, ticks: { color } },
            y: { grid, ticks: { color }, title: { color } },
            y1: { ticks: { color }, title: { color } }
          },
          plugins: { legend: { labels: { color, usePointStyle: true } } }
        })
      }
      expectTheme('#454547', '#e4e4e5')
      theme.setMode('dark')
      await nextTick()
      expectTheme('#c7c7c9', '#2a2a2b')
    } finally {
      theme.setMode(initialMode)
    }
  })

  it('limits date ticks without dropping daily labels or revenue points', () => {
    const days = Array.from({ length: 9 }, (_, i) => ({
      date: `2026-01-0${i + 1}`, amount: { USD: i + 1 }, count: 1
    }))
    const line = mountLine(days)
    expect(line.props('options').scales.x.ticks).toMatchObject({ maxTicksLimit: 8, maxRotation: 25 })
    expect(line.props('data').labels).toEqual(days.map(day => day.date))
    expect(line.props('data').datasets[0].data).toEqual(days.map(day => day.amount.USD))
  })

  it('sorts currencies, zero-fills missing amounts and keeps orders on an integer axis', () => {
    const line = mountLine()
    expect(line.props('data').datasets).toMatchObject([
      { label: 'EUR payment.admin.revenue', data: [0, 2.37, 0] },
      { label: 'USD payment.admin.revenue', data: [1.25, 0.05, 0] },
      { label: 'payment.admin.orderCount', data: [1, 3, 0], yAxisID: 'y1' }
    ])
    expect(line.props('options').scales).toMatchObject({
      y: { position: 'left', title: { text: 'payment.admin.revenue' } },
      y1: { position: 'right', ticks: { precision: 0 }, grid: { drawOnChartArea: false } }
    })
  })
})
