import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { useEventBus } from '@vueuse/core'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { AdminInvoiceOrder, Invoice, InvoiceAllocation } from '@/api/invoices'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Select from '@/components/common/Select.vue'
import InvoicesView from './InvoicesView.vue'
import InvoiceAllocationList from './InvoiceAllocationList.vue'
import { money } from './useInvoicePage'

const client = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }))
vi.mock('@/api/client', () => ({ default: client }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({}) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const adminPath = '/admin/orders/invoices'
const ordersPath = adminPath + '?tab=orders'
const endpoint = '/admin/invoices/orders'
const query = { page: 1, page_size: 20, q: '' }
const order: AdminInvoiceOrder = {
  id: 7, order_no: 'SAMPLE-PAY', currency: 'CNY', bonus: 0, eligible: true, reason: '',
  paid_cents: 901, issued_cents: 300, pending_cents: 201, remaining_cents: 400,
  user_id: 1, user_email: 'sample@example.invalid', created_at: new Date(0).toISOString()
}
const lines: InvoiceAllocation[] = [
  { id: order.id, order_no: order.order_no, paid_cents: 901, allocated_cents: 101,
    issued_cents: 300, pending_cents: 201, remaining_cents: 400 },
  { id: -order.id, order_no: 'SAMPLE-CREDIT', paid_cents: 99, allocated_cents: 99,
    issued_cents: 0, pending_cents: 99, remaining_cents: 0 }
]
const invoice: Invoice = {
  id: 1, status: 'pending', lines, amount_cents: 200, order_ids: lines.map(line => line.id),
  header: { id: 1, kind: 'company', name: '示例抬头', tax: '', address: '', phone: '', email: '',
    bank: '', account: '', is_default: false },
  created_at: order.created_at, number: '', reason: '', email: '', note: ''
}
const page = (items: unknown[], total = items.length) => ({ data: { items, total } })
let wrapper: VueWrapper

async function render(path: string, locale = 'zh', stubTeleport = true) {
  const router = createRouter({
    history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: InvoicesView }]
  })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoicesView, {
    global: { plugins: [router, i18n], stubs: { teleport: stubTeleport, Pagination: true } }
  })
  await flushPromises()
  return router
}

afterEach(() => {
  wrapper.unmount()
  vi.resetAllMocks()
})

describe('Admin invoice orders', () => {
  it('loads only order balances on direct entry and distinguishes missing amounts from zero', async () => {
    client.get.mockResolvedValue(page([order, {
      ...order, id: -order.id, order_no: 'SAMPLE-REFUND', eligible: false, reason: 'refund',
      issued_cents: 0, pending_cents: undefined, remaining_cents: 0
    }]))
    await render(ordersPath)
    expect(client.get).toHaveBeenCalledOnce()
    expect(client.get).toHaveBeenCalledWith(endpoint, { params: query })
    expect(wrapper.get('nav [aria-current=page]').text()).toBe('订单额度')
    expect(wrapper.get('.iv-tools input').attributes('placeholder')).toContain('用户邮箱或订单号')
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain(order.user_email)
    expect(rows[0].text()).toContain(order.order_no)
    expect(rows[0].findAll('.iv-right').map(cell => cell.text())).toEqual([
      '实收' + money(901), '已开' + money(300), '待审' + money(201), '剩余额度' + money(400)
    ])
    expect(rows[1].text()).toContain('涉及退款')
    expect(rows[1].text()).toContain('已开' + money(0))
    expect(rows[1].text()).toContain('待审—')
    expect(rows[1].text()).toContain('剩余额度' + money(0))
    expect(wrapper.find('input[type=checkbox]').exists()).toBe(false)
  })

  it('sends both eligibility values, resets pages on search and omits the all filter', async () => {
    client.get.mockResolvedValue(page([order], 42))
    const router = await render(ordersPath, 'en')
    expect(wrapper.get('nav [aria-current=page]').text()).toBe('Order balances')
    const select = wrapper.getComponent(Select)
    const search = wrapper.getComponent(SearchInput)
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith(endpoint, { params: { ...query, page: 2 } })
    search.vm.$emit('search', ' ' + order.user_email + ' ')
    select.vm.$emit('update:modelValue', 'ineligible')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith(endpoint, { params: { ...query, q: order.user_email, eligible: false } })
    expect(router.currentRoute.value.query).toEqual({ tab: 'orders' })
    search.vm.$emit('search', order.order_no)
    select.vm.$emit('update:modelValue', 'eligible')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith(endpoint, { params: { ...query, q: order.order_no, eligible: true } })
    select.vm.$emit('update:modelValue', 'all')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith(endpoint, { params: { ...query, q: order.order_no } })
  })

  it('keeps the two filters independent and reloads balances after reviews', async () => {
    client.get.mockImplementation(async path => path === endpoint ? page([order]) : page([invoice]))
    const router = await render(adminPath + '?from=alerts#list')
    expect(client.get).toHaveBeenCalledWith('/admin/invoices', { params: { ...query, stage: 'open' } })
    expect(wrapper.get('a[href$="/credit"]').attributes('href')).toBe(adminPath + '/credit')
    expect(wrapper.find(`a[href="${adminPath}/settings"]`).exists()).toBe(true)
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'awaiting_delivery')
    await flushPromises()
    const switchTab = async (index: number) => {
      await wrapper.findAll('.iv-admin-tabs a')[index].trigger('click')
      await flushPromises()
    }
    await switchTab(1)
    expect(router.currentRoute.value.query).toEqual({ tab: 'orders', from: 'alerts' })
    expect(router.currentRoute.value.hash).toBe('#list')
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'eligible')
    await flushPromises()
    await switchTab(0)
    expect(router.currentRoute.value.query).toEqual({ from: 'alerts' })
    expect(wrapper.getComponent(Select).props('modelValue')).toBe('awaiting_delivery')
    client.get.mockClear()
    await switchTab(1)
    expect(client.get).toHaveBeenCalledOnce()
    expect(client.get).toHaveBeenCalledWith(endpoint, { params: { ...query, eligible: true } })
    client.get.mockImplementation(async path => path === endpoint ? page([]) : page([invoice]))
    useEventBus<number>('sources-invoice-reviewed').emit(invoice.id)
    await flushPromises()
    expect(wrapper.text()).toContain('暂无符合条件的订单')
  })

  it('shows a retry after failure and ignores a late search response', async () => {
    let finish!: () => void
    client.get.mockRejectedValueOnce(new Error('test'))
      .mockResolvedValueOnce(page([order]))
      .mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve(page([order])) }))
      .mockResolvedValueOnce(page([]))
    await render(ordersPath)
    await wrapper.get('.iv-list-state button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain(order.order_no)
    const search = wrapper.getComponent(SearchInput)
    search.vm.$emit('search', 'first')
    await flushPromises()
    expect(wrapper.get('.iv-list').attributes('aria-busy')).toBe('true')
    expect(wrapper.text()).toContain(order.order_no)
    search.vm.$emit('search', 'second')
    await flushPromises()
    finish()
    await flushPromises()
    expect(wrapper.text()).toContain('暂无符合条件的订单')
    expect(wrapper.text()).not.toContain(order.order_no)
  })

  it('closes the teleported review when navigating back to the order tab', async () => {
    client.get.mockImplementation(async path => path === endpoint ? page([order]) : page([invoice]))
    const router = await render(ordersPath, 'zh', false)
    await router.push(adminPath)
    await flushPromises()
    await wrapper.get('tbody button').trigger('click')
    expect(document.querySelector('[role=dialog]')).not.toBeNull()
    router.back()
    await flushPromises()
    expect(wrapper.find('.iv-admin-orders').exists()).toBe(true)
    expect(document.querySelector('[role=dialog]')).toBeNull()
    expect(document.body.classList.contains('modal-open')).toBe(false)
  })
})

describe('Invoice allocations', () => {
  it.each(['invoice', 'invoice_id'])('opens %s in the review queue even on an orders link', async key => {
    client.get.mockResolvedValue(page([invoice]))
    const router = await render(ordersPath + '&' + key + '=' + invoice.id + '&from=alerts#list')
    expect(router.currentRoute.value.query).toEqual({ from: 'alerts' })
    expect(router.currentRoute.value.hash).toBe('#list')
    expect(client.get).toHaveBeenCalledTimes(2)
    expect(client.get).toHaveBeenCalledWith('/admin/invoices', {
      params: { invoice_id: invoice.id, page_size: 1 }, signal: expect.any(AbortSignal)
    })
    expect(wrapper.get('nav [aria-current=page]').text()).toBe('开票申请')
    expect(wrapper.get('.invoice-dialog > dl').text()).toContain(invoice.header.name)
    const list = wrapper.getComponent(InvoiceAllocationList)
    expect(list.text()).toContain('本次占用')
    const rows = list.findAll('li')
    expect(rows.map(row => row.get('strong').text())).toEqual(lines.map(line => money(line.allocated_cents)))
    expect(rows[0].findAll('dd').map(cell => cell.text())).toEqual([901, 300, 201, 400].map(cents => money(cents)))
    expect(rows[1].text()).toContain('#' + lines[1].id)
    expect(rows[1].get('dd').text()).toBe(money(lines[1].paid_cents))
    await wrapper.get('#invoice-decision input[type=text]').setValue('SAMPLE')
    await wrapper.get('#invoice-decision').trigger('submit')
    await flushPromises()
    expect(client.patch).toHaveBeenCalledWith('/admin/invoices/' + invoice.id,
      { status: 'issued', number: 'SAMPLE', reason: '' }, { _retry: true })
  })

  it('keeps user history read-only with allocations and file downloads', async () => {
    client.get.mockResolvedValue(page([{
      ...invoice, status: 'issued', number: 'SAMPLE',
      attachments: [{ id: 1, format: 'pdf', size: 1, created_at: invoice.created_at }]
    }]))
    await render('/invoices/records?tab=orders&invoice_id=' + invoice.id, 'en')
    expect(client.get.mock.calls.every(([path]) => path === '/invoices')).toBe(true)
    expect(wrapper.getComponent(InvoiceAllocationList).text()).toContain('On this invoice')
    expect(wrapper.find('.invoice-dialog .iv-download').exists()).toBe(true)
    expect(wrapper.find('.iv-admin, #invoice-decision').exists()).toBe(false)
  })

  it('does not present a rejected allocation as a current hold', async () => {
    client.get.mockResolvedValue(page([{ ...invoice, status: 'rejected' }]))
    await render('/invoices/records')
    await wrapper.get('tbody button').trigger('click')
    const list = wrapper.getComponent(InvoiceAllocationList)
    expect(list.text()).toContain('原申请金额')
    expect(list.text()).toContain('不再占用订单额度')
    expect(list.text()).not.toContain('本次占用')
  })

  it('preserves signed order IDs for historical requests without lines', async () => {
    client.get.mockResolvedValue(page([{ ...invoice, lines: undefined }]))
    await render(adminPath)
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.findComponent(InvoiceAllocationList).exists()).toBe(false)
    expect(wrapper.get('.invoice-dialog > dl').text()).toContain(invoice.order_ids.join(', '))
  })
})
