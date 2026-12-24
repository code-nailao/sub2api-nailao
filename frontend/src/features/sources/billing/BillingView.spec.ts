import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { nextTick, reactive } from 'vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import en from '@/i18n/locales/en/core'
import zh from '@/i18n/locales/zh/core'
import { billingTypes, validBillingRange, type BillingData, type BillingItem } from './api'
import BillingView from './BillingView.vue'

const { get, showError } = vi.hoisted(() => ({ get: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: settings, showError }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))

const settings = reactive({ payment_enabled: true, affiliate_enabled: true, invoice_mode: 'enabled' })
const auth = reactive({ user: { balance: 0 }, isSimpleMode: false })
const date = '2000-02-29'
const entry = (type: BillingItem['type'], amount: string, extra: Partial<BillingItem> = {}): BillingItem =>
  ({ id: 'opaque-' + type, type, amount, date, occurred_at: date + 'T23:59:59Z', ...extra })
const response = (items: BillingItem[], fields: Partial<BillingData> = {}) => ({ data: {
  items, total: items.length, page: 1, page_size: 20, pages: 1,
  start_date: date, end_date: date, timezone: 'UTC',
  summary: { income: '0', expense: '0', net: '0' }, ...fields
} })
let wrapper: VueWrapper
async function render(locale = 'zh') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: BillingView }]
  })
  await router.push('/billing')
  const i18n = createI18n({ legacy: false, locale, messages: { zh, en } })
  wrapper = mount(BillingView, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return i18n
}
const links = () => wrapper.findAll('a').map(a => a.attributes('href'))
const lastQuery = () => get.mock.lastCall?.[1].params
const setType = (value: string) => wrapper.getComponent(Select).vm.$emit('update:modelValue', value)
const setDates = (startDate: string, endDate: string) =>
  wrapper.getComponent(DateRangePicker).vm.$emit('change', { startDate, endDate })

beforeEach(() => {
  vi.resetAllMocks()
  Object.assign(settings, { payment_enabled: true, affiliate_enabled: true, invoice_mode: 'enabled' })
  auth.isSimpleMode = false
  window.localStorage.clear()
})
afterEach(() => {
  wrapper.unmount()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('personal balance history', () => {
  it('uses GET, rounds server totals to cents across pages and keeps bonus and daily usage separate', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2000, 2, 1, 12))
    const rows = [
      entry('payment', '1', { order_id: 1 }), entry('bonus', '0.1', { order_id: 1 }),
      entry('usage', '-0.00000001', { requests: 2 })
    ]
    get.mockResolvedValue(response(rows, {
      total: 21, pages: 2, summary: { income: '123456789.12345678', expense: '0.00000001', net: '123456789.12345677' }
    }))
    const i18n = await render()
    expect(get).toHaveBeenCalledOnce()
    expect(get).toHaveBeenCalledWith('/billing', {
      params: { type: 'all', direction: 'all', start_date: '2000-02-01', end_date: '2000-03-01', page: 1, page_size: 20 },
      signal: expect.any(AbortSignal)
    })
    expect(wrapper.findAll('.metric-value').map(cell => cell.text())).toEqual([
      '$123,456,789.12', '$0.00', '+$123,456,789.12'
    ])
    expect(wrapper.findAll('.billing-amount').map(cell => cell.text())).toEqual(['+$1.00', '+$0.10', '$0.00'])
    expect(wrapper.text()).not.toContain('opaque-')
    const list = wrapper.findAll('.billing-row')
    expect(list[1].text()).toContain('赠送')
    expect(list[2].get('time').text()).toBe(date)
    expect(list[2].text()).toContain('2 次付费请求')
    i18n.global.locale.value = 'en'
    await nextTick()
    expect(list[2].text()).toContain('2 paid requests')
    expect(wrapper.text()).toContain('Bonus credit')
    expect(get).toHaveBeenCalledOnce()
  })

  it('only passes supported invoice queries, respecting settings and historical access', async () => {
    settings.invoice_mode = 'paused'
    get.mockResolvedValue(response([
      entry('payment', '1', { order_id: 1 }), entry('refund', '-1', { order_id: 1 }),
      entry('invoice_fee', '-1', { invoice_id: 2 }), entry('invoice_refund', '1', { invoice_id: -1 }),
      entry('redeem', '1'), entry('affiliate', '1'), entry('usage', '-1'),
      entry('admin_credit', '1'), entry('deduction', '-1'), entry('bonus', '1'),
      entry('team_deposit', '-1'), entry('team_withdraw', '1')
    ]))
    await render()
    const teamRows = wrapper.findAll('.billing-row').slice(-2)
    expect(teamRows.map(row => row.get('.billing-amount').text())).toEqual(['-$1.00', '+$1.00'])
    expect(teamRows[0].text()).toContain('转入团队')
    expect(teamRows[1].text()).toContain('团队转回')
    expect(links()).toEqual(['/orders?order=1', '/orders?order=1', '/invoices/records?invoice=2', '/invoices/records', '/redeem', '/affiliate', '/usage?date=2000-02-29'])
    expect(wrapper.getComponent(Select).props('options').slice(1).map(o => o.value)).toEqual(billingTypes)
    settings.invoice_mode = 'disabled'
    settings.affiliate_enabled = false
    await nextTick()
    expect(links()).toEqual(['/orders?order=1', '/orders?order=1', '/redeem', '/usage?date=2000-02-29'])
    settings.payment_enabled = false
    settings.invoice_mode = 'enabled'
    await nextTick()
    expect(links()).toEqual(['/redeem', '/usage?date=2000-02-29'])
    auth.isSimpleMode = true
    await nextTick()
    expect(links()).toEqual([])
    expect(wrapper.findAll('.billing-row')).toHaveLength(billingTypes.length)
  })

  it('paginates on the server, corrects out-of-range pages and resets to page one for filters', async () => {
    const items = [entry('usage', '-1')]
    get.mockResolvedValue(response(items, { total: 21, pages: 2 }))
    await render()
    get.mockResolvedValueOnce(response([], { page: 2, pages: 1, total: 1 }))
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(get.mock.calls.map(([, { params }]) => params.page)).toEqual([1, 2, 1])
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    await wrapper.get('.tabs button:last-child').trigger('click')
    setType('usage')
    setDates(date, date)
    await flushPromises()
    expect(lastQuery()).toMatchObject({ type: 'usage', direction: 'expense', start_date: date, end_date: date, page: 1 })
    wrapper.findAllComponents(Select).at(-1)!.vm.$emit('update:modelValue', 50)
    await flushPromises()
    expect(lastQuery()).toMatchObject({ page: 1, page_size: 50 })
  })

  it('limits site-wide page sizes and retries the same failed page from the footer', async () => {
    vi.stubGlobal('__APP_CONFIG__', { table_page_size_options: [20, 100, 200], table_default_page_size: 200 })
    const first = response([entry('bonus', '1')], { page_size: 100, pages: 2, total: 101 })
    get.mockResolvedValueOnce(first).mockRejectedValueOnce(new Error()).mockResolvedValueOnce(
      response([entry('usage', '-1')], { page: 2, page_size: 100, pages: 2, total: 101 })
    )
    await render()
    expect(lastQuery().page_size).toBe(100)
    expect(wrapper.findAllComponents(Select).at(-1)!.props('options').map(o => o.value)).toEqual([20, 100])
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(wrapper.getComponent(Pagination).props('page')).toBe(1)
    expect(wrapper.get('.billing-row').text()).toContain('赠送')
    expect(wrapper.get('[role=alert]').text()).toContain('第 2 页加载失败')
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(lastQuery()).toMatchObject({ page: 2, page_size: 100 })
    expect(wrapper.getComponent(Pagination).props('page')).toBe(2)
    expect(wrapper.get('.billing-row').text()).toContain('API 消费')
    setType('usage')
    await nextTick()
    expect(lastQuery()).toMatchObject({ page: 1, page_size: 100, type: 'usage' })
  })

  it('validates inclusive calendar limits and keeps the applied query when dates are invalid', async () => {
    expect(validBillingRange('2000-01-01', '2000-12-31')).toBe(true)
    get.mockResolvedValue(response([]))
    await render()
    for (const [start, end] of [['2000-01-01', '2001-01-01'], [date, ''], [date, '2000-02-28'], ['2000-02-30', '2000-03-01']]) {
      setDates(start, end)
    }
    await nextTick()
    expect(showError).toHaveBeenCalledTimes(4)
    expect(get).toHaveBeenCalledOnce()
    expect(wrapper.text()).toContain('没有符合条件的流水')
    setType('bonus')
    await flushPromises()
    await wrapper.get('.empty-state button').trigger('click')
    await flushPromises()
    expect(lastQuery()).toMatchObject({ page: 1, type: 'all', direction: 'all' })
  })

  it('cancels stale filters, does not show a previous total under a new filter, and aborts on exit', async () => {
    get.mockResolvedValueOnce(response([entry('payment', '1')]))
    await render()
    let finish!: (value: ReturnType<typeof response>) => void
    get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    setType('bonus')
    await nextTick()
    expect(wrapper.find('.billing-row').exists()).toBe(false)
    expect(wrapper.findAll('.metric-value')[1].text()).toBe('—')
    const stale = get.mock.lastCall?.[1].signal
    get.mockResolvedValueOnce(response([entry('usage', '-1')]))
    setType('usage')
    await flushPromises()
    expect(stale.aborted).toBe(true)
    finish(response([entry('bonus', '1')]))
    await flushPromises()
    expect(wrapper.get('.billing-row').text()).toContain('API 消费')
    get.mockReturnValueOnce(new Promise(() => {}))
    setType('refund')
    await nextTick()
    const active = get.mock.lastCall?.[1].signal
    wrapper.unmount()
    expect(active.aborted).toBe(true)
  })

  it('keeps the selected direction, rows and totals together on slow and superseded switches', async () => {
    const original = response([entry('payment', '1')], { summary: { income: '1', expense: '0', net: '1' } })
    get.mockResolvedValueOnce(original)
    await render()
    const row = wrapper.get('.billing-row').element
    const [all, income, expense] = wrapper.findAll('.tabs button')
    let resolve!: (value: ReturnType<typeof response>) => void
    get.mockReturnValueOnce(new Promise(r => { resolve = r }))
    await expense.trigger('click')
    await nextTick()
    expect(wrapper.get('.billing-row').element).toBe(row)
    expect(wrapper.findAll('.metric-value')[0].text()).toBe('$1.00')
    expect(all.attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[role=status]').exists()).toBe(false)
    const stale = get.mock.lastCall?.[1].signal
    get.mockResolvedValueOnce(response([entry('bonus', '1.235')]))
    await income.trigger('click')
    await flushPromises()
    resolve(response([entry('usage', '-2')]))
    await flushPromises()
    expect(stale.aborted).toBe(true)
    expect(income.attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('.billing-amount').text()).toBe('+$1.24')
    expect(wrapper.get('.billing-amount').attributes('title')).toBe('1.235')
    get.mockReturnValueOnce(new Promise(() => {}))
    await all.trigger('click')
    await nextTick()
    expect(all.attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('.billing-row').text()).toContain('在线充值本金')
  })

  it('distinguishes errors from empty results and keeps confirmed rows on refresh failure', async () => {
    get.mockRejectedValueOnce(new Error()).mockResolvedValueOnce(response([entry('bonus', '1')]))
    await render('en')
    expect(wrapper.get('[role=alert]').text()).toContain('Could not load balance history')
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    const row = wrapper.get('.billing-row').element
    get.mockRejectedValueOnce(new Error())
    ;(wrapper.vm as InstanceType<typeof BillingView>).refresh()
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('Showing the last results')
    expect(wrapper.get('.billing-row').element).toBe(row)
  })
})
