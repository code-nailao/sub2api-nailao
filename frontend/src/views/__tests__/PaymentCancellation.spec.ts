import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { routeLocationKey, routerKey, START_LOCATION } from 'vue-router'
import { i18n } from '@/i18n'
import { ensureRouteLocale } from '@/i18n/scopes'
import { useAppStore } from '@/stores/app'
import AdminOrdersView from '@/views/admin/orders/AdminOrdersView.vue'
import UserOrdersView from '@/views/user/UserOrdersView.vue'

const user = vi.hoisted(() => ({
  getMyOrders: vi.fn(), getRefundEligibleProviders: vi.fn(), cancelOrder: vi.fn()
}))
const admin = vi.hoisted(() => ({ getOrders: vi.fn(), cancelOrder: vi.fn() }))
vi.mock('@/api/payment', () => ({ paymentAPI: user }))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: admin, default: admin }))

const originalLocale = i18n.global.locale.value
afterEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = originalLocale
})

enableAutoUnmount(afterEach)

const pending = { id: 1, status: 'PENDING', payment_type: 'usdt_bsc', order_type: 'balance', amount: 1, pay_amount: 1 }

describe.each(['zh', 'en'] as const)('unconfirmed cancellation (%s)', locale => {
  it.each(['/orders', '/admin/orders'])('keeps the pending order and shows the local warning at %s', async path => {
    i18n.global.locale.value = locale
    await ensureRouteLocale(path)
    expect(i18n.global.te('payment.errors.PAYMENT_VERIFICATION_PENDING', locale)).toBe(true)
    const isAdmin = path === '/admin/orders'
    const list = isAdmin ? admin.getOrders : user.getMyOrders
    const cancel = isAdmin ? admin.cancelOrder : user.cancelOrder
    list.mockResolvedValue({ data: { items: [pending], total: 1 } })
    user.getRefundEligibleProviders.mockResolvedValue({ data: { provider_instance_ids: [] } })
    cancel.mockRejectedValue({ status: 409, code: 409, reason: 'PAYMENT_VERIFICATION_PENDING', message: 'raw error' })
    const pinia = createPinia()
    const wrapper = mount(isAdmin ? AdminOrdersView : UserOrdersView, {
      global: {
        plugins: [pinia, i18n],
        provide: { [routeLocationKey]: { ...START_LOCATION, path }, [routerKey]: {} },
        stubs: {
          AppLayout: { template: '<main><slot /></main>' },
          OrdersSummary: true, Select: true, Pagination: true, Icon: true, AdminRefundDialog: true,
          OrderTable: { props: ['orders', 'loading', 'showUser'], template: '<div v-for="row in orders" :key="row.id"><slot name="actions" :row="row" /></div>' },
          BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot name="footer" /></div>' }
        }
      }
    })
    await flushPromises()
    const action = wrapper.findAll('button').find(button => button.text() === i18n.global.t('payment.orders.cancel'))
    expect(action).toBeDefined()
    await action!.trigger('click')
    if (!isAdmin) {
      expect(cancel).not.toHaveBeenCalled()
      await wrapper.get('[role=dialog] .btn-danger').trigger('click')
    }
    await flushPromises()
    expect(cancel).toHaveBeenCalledOnce()
    expect(cancel).toHaveBeenCalledWith(pending.id)
    expect(list).toHaveBeenCalledOnce()
    const toasts = useAppStore(pinia).toasts
    expect(toasts).toHaveLength(1)
    expect(toasts[0].type).toBe('error')
    expect(toasts[0].message).toMatch(locale === 'zh'
      ? /暂未取消.*请勿重复付款.*刷新/
      : /was not cancelled.*Do not pay again.*Refresh/)
  })
})
