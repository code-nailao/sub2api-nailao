import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import UserOrdersView from '../UserOrdersView.vue'
import Select from '@/components/common/Select.vue'
import Pagination from '@/components/common/Pagination.vue'

const api = vi.hoisted(() => ({
  getOrder: vi.fn(), getMyOrders: vi.fn(), getRefundEligibleProviders: vi.fn(), cancelOrder: vi.fn(), requestRefund: vi.fn(),
  getHistory: vi.fn(), getStats: vi.fn(),
}))
const state = vi.hoisted(() => ({
  query: {} as Record<string, unknown>,
  settings: {} as Record<string, unknown>,
  auth: { isSimpleMode: false, user: { id: 1, balance: 0 } },
}))
vi.mock('@/api/redeem', () => ({ redeemAPI: api }))
vi.mock('@/api/usage', () => ({ usageAPI: api }))
vi.mock('@/api/payment', () => ({ paymentAPI: api }))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ cachedPublicSettings: state.settings, showError: vi.fn(), showSuccess: vi.fn() }),
  useAuthStore: () => state.auth,
}))
vi.mock('vue-router', async original => ({
  ...await original<typeof import('vue-router')>(),
  useRoute: () => ({ path: '/orders', query: state.query }),
  useRouter: () => ({ push: vi.fn() }),
}))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: 'en' })
}))
enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.clearAllMocks()
  state.settings = {}
  state.query = {}
  state.auth.isSimpleMode = false
  state.auth.user.id = 1
  api.getStats.mockResolvedValue({ total_actual_cost: 0 })
  api.getHistory.mockResolvedValue({ items: [], total: 0 })
  api.getMyOrders.mockResolvedValue({ data: { items: [], total: 100 } })
  api.getRefundEligibleProviders.mockResolvedValue({ data: { provider_instance_ids: [] } })
})

async function openOrders(page = 4) {
  const wrapper = mount(UserOrdersView, {
    global: { stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      RouterLink: RouterLinkStub, Icon: true, Pagination: true, teleport: true,
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot /><slot name="footer" /></div>' },
    } }
  })
  await flushPromises()
  if (page !== 1) wrapper.getComponent(Pagination).vm.$emit('update:page', page)
  await flushPromises()
  return wrapper
}

describe('order status filtering', () => {
  it('loads the first page with the selected status', async () => {
    const wrapper = await openOrders()
    const select = wrapper.getComponent(Select)
    await select.get('button').trigger('click')
    await select.findAll('[role="option"]').find(option => option.text() === 'payment.status.pending')!.trigger('click')
    await flushPromises()
    expect(api.getMyOrders).toHaveBeenLastCalledWith({ page: 1, page_size: 20, status: 'PENDING' })
    expect(wrapper.getComponent(Pagination).props('page')).toBe(1)
    expect(api.getMyOrders).toHaveBeenCalledTimes(3)
  })

  it('keeps the current page on manual refresh', async () => {
    const wrapper = await openOrders()
    await wrapper.get('[title="common.refresh"]').trigger('click')
    await flushPromises()
    expect(api.getMyOrders).toHaveBeenLastCalledWith({ page: 4, page_size: 20, status: undefined })
  })
})

describe('orders workspace', () => {
  it('reserves the same amount slot while waiting for today’s spending', async () => {
    state.auth.user.id = 2
    let finish!: (value: unknown) => void
    api.getStats.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = await openOrders(1)
    const amount = wrapper.get('[aria-labelledby="spending-heading"] .tabular-nums span')
    expect(amount.classes()).toEqual(expect.arrayContaining(['inline-block', 'min-w-[10ch]']))
    expect(amount.text()).toBe('—')
    finish({ total_actual_cost: 1.2345 })
    await flushPromises()
    expect(amount.text()).toBe('$1.23')
  })

  it('links only to visible voucher shops via the configured custom route', async () => {
    state.settings.custom_menu_items = [
      { id: 'hidden', visibility: 'admin', label: '兑换码购买' },
      { id: 'other', visibility: 'user', label: 'Other' },
      { id: 'shop', visibility: 'user', label: '兑换码购买' },
    ]
    const wrapper = await openOrders(1)
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to')))
      .toEqual(['/usage', '/purchase', '/custom/shop', '/redeem'])
  })

  it.each([{ payment_enabled: false }, { payment_balance_disabled: true }])('hides disabled recharge for %o', async settings => {
    state.settings = settings
    const wrapper = await openOrders(1)
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual(['/usage', '/redeem'])
  })

  it('does not offer hidden actions or read spend in simple mode', async () => {
    state.auth.isSimpleMode = true
    const wrapper = await openOrders(1)
    expect(wrapper.findComponent(RouterLinkStub).exists()).toBe(false)
    expect(api.getStats).not.toHaveBeenCalled()
  })

  it('distinguishes original currency, pending value, credited balance and historic subscriptions', async () => {
    const row = { currency: 'EUR', pay_amount: 1, amount: 2, payment_type: 'test', order_type: 'balance' }
    api.getMyOrders.mockResolvedValue({ data: { total: 3, items: [
      { ...row, id: 1, status: 'PENDING' },
      { ...row, id: 2, status: 'COMPLETED', provider_instance_id: 'eligible' },
      { ...row, id: 3, status: 'COMPLETED', order_type: 'subscription', provider_instance_id: 'other' },
    ] } })
    api.getRefundEligibleProviders.mockResolvedValue({ data: { provider_instance_ids: ['eligible'] } })
    const wrapper = await openOrders(1)
    const [pending, paid, historical] = wrapper.findAll('.record-row')
    expect(pending.text()).toContain('€1.00')
    expect(pending.text()).toContain('payment.orders.orderValue')
    expect(pending.text()).not.toContain('payment.orders.creditedAmount')
    expect(paid.text()).toContain('payment.orders.creditedAmount $2.00')
    expect(historical.text()).toContain('nav.subscribe')
    expect(historical.text()).not.toContain('payment.orders.creditedAmount')
    expect(historical.find('button').exists()).toBe(false)
    await pending.get('button').trigger('click')
    expect(api.cancelOrder).not.toHaveBeenCalled()
    await wrapper.get('[role=dialog] .btn-danger').trigger('click')
    await flushPromises()
    expect(api.cancelOrder).toHaveBeenCalledWith(1)
    await paid.get('button').trigger('click')
    expect(wrapper.get('[role=dialog] .btn-primary').attributes('disabled')).toBeDefined()
    expect(wrapper.get('label[for="order-refund-reason"]').text()).toBe('payment.refundReason')
    expect(wrapper.get('textarea').attributes('id')).toBe('order-refund-reason')
    await wrapper.get('textarea').setValue('   ')
    expect(wrapper.get('[role=dialog] .btn-primary').attributes('disabled')).toBeDefined()
    await wrapper.get('textarea').setValue(' example ')
    await wrapper.get('[role=dialog] .btn-primary').trigger('click')
    expect(api.requestRefund).toHaveBeenCalledWith(2, { reason: 'example' })
  })

  it('separates invoice charges and refunds from redeemable codes in order history', async () => {
    api.getHistory.mockResolvedValue({ total: 3, items: [
      { id: 1, type: 'invoice_fee', value: -0.01, code: 'INTERNAL-A' },
      { id: 2, type: 'invoice_refund', value: 0.01, code: 'INTERNAL-B', notes: '#42' },
      { id: 3, type: 'balance', value: 1, code: 'EXAMPLE-CODE' },
    ] })
    const wrapper = await openOrders(1)
    await wrapper.findAll('button[aria-pressed]')[1].trigger('click')
    await flushPromises()
    const [fee, refund, code] = wrapper.findAll('[data-test="redeem-history"] .record-row')
    expect(fee.text()).toContain('common.invoiceFee')
    expect(fee.get('span.text-red-600').text()).toBe('-¥0.01')
    expect(refund.text()).toContain('common.invoiceRefund #42')
    expect(refund.get('span.text-emerald-600').text()).toBe('+¥0.01')
    expect(fee.text() + refund.text()).not.toMatch(/INTERNAL|redeem.requests|adminAdjustment|common.unknown/)
    expect(code.text()).toContain('EXAMPLE-…')
    expect(code.text()).toContain('+$1.00')
  })

  it('loads redemptions lazily, keeps the page between tabs and retries a failed refresh', async () => {
    const entry = { id: 1, type: 'balance', value: 1, code: 'EXAMPLE-CODE' }
    api.getHistory.mockResolvedValue({ items: [entry], total: 21 })
    const wrapper = await openOrders(1)
    const [payments, redemptions] = wrapper.findAll('button[aria-pressed]')
    expect(api.getHistory).not.toHaveBeenCalled()
    await redemptions.trigger('click')
    await flushPromises()
    const section = '[data-test="redeem-history"]'
    expect(wrapper.get(section).text()).not.toContain(entry.code)
    wrapper.get(section).getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    await payments.trigger('click')
    await redemptions.trigger('click')
    expect(api.getHistory).toHaveBeenCalledTimes(2)
    expect(api.getHistory).toHaveBeenLastCalledWith(2, 20)
    const refresh = wrapper.get('[title="common.refresh"]')
    api.getHistory.mockRejectedValueOnce(new Error('offline'))
    await refresh.trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toBe('redeem.historyLoadFailed')
    await refresh.trigger('click')
    await flushPromises()
    expect(wrapper.get(section).text()).toContain('redeem.balanceAddedRedeem')
    expect(api.getHistory).toHaveBeenLastCalledWith(2, 20)
  })

  it('ignores old page responses when a newer request finishes first', async () => {
    const wrapper = await openOrders(1)
    let finish!: (response: unknown) => void
    api.getMyOrders.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const pagination = wrapper.getComponent(Pagination)
    pagination.vm.$emit('update:page', 2)
    pagination.vm.$emit('update:page', 3)
    await flushPromises()
    finish({ data: { items: [{ id: 1 }], total: 1 } })
    await flushPromises()
    expect(pagination.props('total')).toBe(100)
    expect(wrapper.find('.record-row').exists()).toBe(false)
  })
})

it('loads the linked personal order without first flashing the full list', async () => {
  state.query.order = '7'
  api.getOrder.mockResolvedValueOnce({ data: { id: 7, status: 'COMPLETED', amount: 1, pay_amount: 1 } })
  const wrapper = await openOrders(1)
  expect(api.getOrder).toHaveBeenCalledWith(7)
  expect(api.getMyOrders).not.toHaveBeenCalled()
  expect(wrapper.text()).toContain('#7')
})

it('keeps the payment panel in place until redemption data arrives and ignores a superseded selection', async () => {
  let finish!: (data: unknown) => void
  api.getHistory.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  const wrapper = await openOrders(1)
  const [payment, redemption, billing] = wrapper.findAll('.history-header .tab')
  expect(billing.text()).toBe('nav.balanceHistory')
  await redemption.trigger('click')
  expect(payment.attributes('aria-pressed')).toBe('true')
  expect(wrapper.get('[data-test=redeem-history]').isVisible()).toBe(false)
  await payment.trigger('click')
  finish({ total: 0, items: [] })
  await flushPromises()
  expect(payment.attributes('aria-pressed')).toBe('true')
  await redemption.trigger('click')
  expect(redemption.attributes('aria-pressed')).toBe('true')
  expect(wrapper.get('[data-test=payment-history]').isVisible()).toBe(false)
  expect(api.getHistory).toHaveBeenCalledOnce()
})

it('keeps the scrollable viewport when switching from long redemptions to a shorter payment list', async () => {
  const wrapper = await openOrders(1)
  const [payments, redemptions] = wrapper.findAll('.history-header .tab')
  await redemptions.trigger('click')
  await flushPromises()
  const root = wrapper.get<HTMLElement>('.orders-workspace').element
  const main = root.parentElement!
  main.style.paddingBottom = '32px'
  const bounds = vi.spyOn(root, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, -230.5, 896, 1113))
  try {
    vi.stubGlobal('innerHeight', 900)
    vi.stubGlobal('scrollY', 327)
    await payments.trigger('click')
    expect(root.style.minHeight).toBe('1099px')
    expect(payments.attributes('aria-pressed')).toBe('true')
    vi.stubGlobal('scrollY', 0)
    window.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(root.style.minHeight).toBe('')
    await redemptions.trigger('click')
    expect(root.style.minHeight).toBe('')
  } finally {
    bounds.mockRestore()
    vi.unstubAllGlobals()
  }
})
