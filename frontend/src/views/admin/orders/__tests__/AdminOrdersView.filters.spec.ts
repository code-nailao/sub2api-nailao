import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { routeLocationKey, START_LOCATION } from 'vue-router'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import AdminOrdersView from '../AdminOrdersView.vue'
import Select from '@/components/common/Select.vue'
import Pagination from '@/components/common/Pagination.vue'
import OrderTable from '@/components/payment/OrderTable.vue'

const api = vi.hoisted(() => ({ getOrders: vi.fn() }))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: api, default: api }))
vi.mock('vue-i18n', async (original) => ({
  ...await original<object>(),
  useI18n: () => ({ t: (key: string) => key })
}))
enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.clearAllMocks()
  api.getOrders.mockResolvedValue({ data: { items: [], total: 100 } })
})

async function openOrders() {
  const wrapper = mount(AdminOrdersView, {
    global: {
      plugins: [createPinia()],
      provide: { [routeLocationKey]: START_LOCATION },
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        OrderTable: true, BaseDialog: true, Icon: true, Pagination: true,
        AdminRefundDialog: true, OrderStatusBadge: true, teleport: true
      }
    }
  })
  await flushPromises()
  wrapper.getComponent(Pagination).vm.$emit('update:page', 4)
  await flushPromises()
  return wrapper
}

describe('admin order payment filters', () => {
  it('retries the order list on the same page after a failed refresh', async () => {
    const wrapper = await openOrders()
    api.getOrders.mockRejectedValueOnce(new Error('unavailable'))
    await wrapper.get('[title="common.refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.findComponent(OrderTable).exists()).toBe(false)
    await wrapper.getComponent(SourcesAdminLoadError).get('button').trigger('click')
    await flushPromises()
    expect(api.getOrders).toHaveBeenLastCalledWith(expect.objectContaining({ page: 4 }))
    expect(wrapper.getComponent(Pagination).props('page')).toBe(4)
    expect(wrapper.findComponent(SourcesAdminLoadError).exists()).toBe(false)
  })

  it('offers all USDT networks and loads the first page when selected', async () => {
    const wrapper = await openOrders()
    const select = wrapper.findAllComponents(Select)[1]!
    await select.get('button').trigger('click')
    const options = select.findAll('[role="option"]')
    for (const network of ['bsc', 'arbitrum', 'tron', 'ethereum', 'polygon', 'solana', 'aptos', 'xlayer', 'plasma']) {
      expect(options.some(option => option.text() === `payment.methods.usdt_${network}`)).toBe(true)
    }
    await options.find(option => option.text() === 'payment.admin.allUSDTNetworks')!.trigger('click')
    await flushPromises()
    expect(api.getOrders).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, page_size: 20, payment_type: 'usdt' }))
    expect(wrapper.getComponent(Pagination).props('page')).toBe(1)
    expect(api.getOrders).toHaveBeenCalledTimes(3)
  })

  it('combines a network with status and resets pagination for each change', async () => {
    const wrapper = await openOrders()
    const [status, method] = wrapper.findAllComponents(Select)
    await status!.get('button').trigger('click')
    await status!.findAll('[role="option"]').find(option => option.text() === 'payment.status.completed')!.trigger('click')
    await flushPromises()
    wrapper.getComponent(Pagination).vm.$emit('update:page', 3)
    await flushPromises()
    await method!.get('button').trigger('click')
    await method!.findAll('[role="option"]').find(option => option.text() === 'payment.methods.usdt_ethereum')!.trigger('click')
    await flushPromises()
    expect(api.getOrders).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, status: 'COMPLETED', payment_type: 'usdt_ethereum' }))
  })

  it('clears the method filter and keeps the page on manual refresh', async () => {
    const wrapper = await openOrders()
    const method = wrapper.findAllComponents(Select)[1]!
    await method.get('button').trigger('click')
    await method.findAll('[role="option"]').find(option => option.text() === 'payment.admin.allUSDTNetworks')!.trigger('click')
    await flushPromises()
    await method.get('button').trigger('click')
    await method.findAll('[role="option"]').find(option => option.text() === 'payment.admin.allPaymentTypes')!.trigger('click')
    await flushPromises()
    expect(api.getOrders).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, payment_type: undefined }))
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    await wrapper.get('[title="common.refresh"]').trigger('click')
    await flushPromises()
    expect(api.getOrders).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, payment_type: undefined }))
  })

  it('keeps the latest network results when the previous request finishes later', async () => {
    const wrapper = await openOrders()
    let finishPrevious!: (value: unknown) => void
    api.getOrders.mockReturnValueOnce(new Promise(resolve => { finishPrevious = resolve }))
    const method = wrapper.findAllComponents(Select)[1]!
    await method.get('button').trigger('click')
    await method.findAll('[role="option"]').find(option => option.text() === 'payment.admin.allUSDTNetworks')!.trigger('click')
    const ethereum = { id: 1, payment_type: 'usdt_ethereum' }
    api.getOrders.mockResolvedValueOnce({ data: { items: [ethereum], total: 1 } })
    await method.get('button').trigger('click')
    await method.findAll('[role="option"]').find(option => option.text() === 'payment.methods.usdt_ethereum')!.trigger('click')
    await flushPromises()
    finishPrevious({ data: { items: [{ id: 2, payment_type: 'usdt_bsc' }], total: 10 } })
    await flushPromises()
    expect(wrapper.getComponent(OrderTable).props('orders')).toEqual([ethereum])
    expect(wrapper.getComponent(Pagination).props('total')).toBe(1)
    expect(wrapper.getComponent(OrderTable).props('loading')).toBe(false)
  })
})
