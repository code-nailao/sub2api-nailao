import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DashboardStats } from '@/types/payment'
import AdminPaymentDashboardView from '../AdminPaymentDashboardView.vue'

const { getDashboard, showError } = vi.hoisted(() => ({ getDashboard: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getDashboard } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function response(count: number): { data: DashboardStats } {
  return { data: {
    today_amount: {}, total_amount: { USD: count }, avg_amount: { USD: 1 },
    today_count: 0, total_count: count,
    daily_series: [{ date: '2026-01-01', amount: { USD: count }, count }],
    payment_methods: [], top_users: {}
  } }
}

function nextRead() {
  let resolve!: (result: ReturnType<typeof response>) => void
  const promise = new Promise<ReturnType<typeof response>>(done => { resolve = done })
  getDashboard.mockReturnValueOnce(promise)
  return resolve
}

function mountView() {
  return mount(AdminPaymentDashboardView, { global: { stubs: { DailyRevenueChart: true } } })
}

let wrapper: ReturnType<typeof mountView>
const daysButton = (days: number) => wrapper.findAll('button').find(button => button.text() === `${days}payment.admin.daySuffix`)!
const refreshButton = () => wrapper.get('button[title="common.refresh"]')
const total = () => wrapper.findAll('.metric-grid .metric-cell')[1].get('.metric-detail').text()

describe('AdminPaymentDashboardView', () => {
  beforeEach(() => {
    getDashboard.mockReset().mockResolvedValue(response(4))
    showError.mockClear()
  })

  afterEach(() => wrapper.unmount())

  it('reserves four cells on first load, overlays the error and retries in place', async () => {
    getDashboard.mockRejectedValueOnce(new Error('Synthetic failure'))
    wrapper = mountView()
    const grid = wrapper.get('.metric-grid')
    expect(grid.findAll('.metric-cell')).toHaveLength(4)
    expect(grid.attributes('aria-busy')).toBe('true')
    expect(wrapper.get('[role="status"]').text()).toBe('common.loading')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('Synthetic failure')
    expect(grid.attributes('aria-hidden')).toBe('true')
    expect(grid.attributes('aria-busy')).toBe('false')
    expect(grid.findAll('.metric-cell')).toHaveLength(4)
    expect(grid.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.dashboard.failedToLoad')

    await wrapper.findAll('button').find(button => button.text() === 'payment.admin.retry')!.trigger('click')
    await flushPromises()
    expect(getDashboard.mock.calls).toEqual([[30], [30]])
    expect(wrapper.get('.metric-grid').element).toBe(grid.element)
    expect(grid.attributes('aria-hidden')).toBeUndefined()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(total()).toBe('4 payment.admin.orders')
  })

  it('keeps figures and chart mounted on refresh and ignores late results after fast period changes', async () => {
    wrapper = mountView()
    await flushPromises()
    const firstCell = wrapper.get('.metric-cell').element
    const chart = wrapper.getComponent({ name: 'DailyRevenueChart' })
    const finishRefresh = nextRead()
    await refreshButton().trigger('click')
    expect(refreshButton().attributes('disabled')).toBeDefined()
    expect(total()).toBe('4 payment.admin.orders')
    expect(wrapper.get('.metric-cell').element).toBe(firstCell)
    expect(wrapper.getComponent({ name: 'DailyRevenueChart' }).element).toBe(chart.element)
    expect(chart.props('loading')).toBeFalsy()
    finishRefresh(response(5))
    await flushPromises()
    expect(total()).toBe('5 payment.admin.orders')

    const finishShort = nextRead()
    const finishLong = nextRead()
    await daysButton(7).trigger('click')
    await daysButton(90).trigger('click')
    expect(getDashboard.mock.calls).toEqual([[30], [30], [7], [90]])
    expect(wrapper.get('.metric-cell').element).toBe(firstCell)
    expect(total()).toBe('5 payment.admin.orders')
    expect(daysButton(30).attributes('aria-pressed')).toBe('true')
    expect(daysButton(90).attributes('aria-busy')).toBe('true')
    finishLong(response(9))
    await flushPromises()
    finishShort(response(1))
    await flushPromises()
    expect(daysButton(90).attributes('aria-pressed')).toBe('true')
    expect(refreshButton().attributes('disabled')).toBeUndefined()
    expect(total()).toBe('9 payment.admin.orders')
    expect(chart.props('data')).toEqual(response(9).data.daily_series)
  })

  it('keeps the last successful period and its values if switching fails', async () => {
    wrapper = mountView()
    await flushPromises()
    getDashboard.mockRejectedValueOnce(new Error('Synthetic period failure'))
    await daysButton(7).trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('Synthetic period failure')
    expect(daysButton(30).attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('.metric-grid').attributes('aria-hidden')).toBeUndefined()
    expect(total()).toBe('4 payment.admin.orders')
    await refreshButton().trigger('click')
    await flushPromises()
    expect(getDashboard).toHaveBeenLastCalledWith(30)
  })
})
