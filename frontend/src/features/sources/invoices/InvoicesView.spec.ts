import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { nextTick } from 'vue'
import type { Header, Invoice, Order } from '@/api/invoices'
import Select from '@/components/common/Select.vue'
import InvoicesView from './InvoicesView.vue'
import { money } from './useInvoicePage'

const client = vi.hoisted(() => ({
  get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn(), patch: vi.fn()
}))
const app = vi.hoisted(() => ({ showSuccess: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/client', () => ({ default: client }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const header: Header = {
  id: 1, kind: 'person', name: '测试甲', tax: '', email: 'a@example.invalid', address: '', phone: '',
  bank: '', account: '', is_default: true
}
const other: Header = { ...header, id: 2, name: '测试乙', email: 'b@example.invalid', is_default: false }
const order: Order = {
  id: 3, order_no: 'PAY', paid_cents: 501, bonus: 2.5, currency: 'CNY', eligible: true,
  reason: '', created_at: new Date(0).toISOString()
}
const transfer: Order = { ...order, id: -3, order_no: 'TRANSFER', paid_cents: 202 }
const refund: Order = { ...order, id: 4, order_no: 'REFUND', eligible: false, reason: 'refund' }
const invoice: Invoice = {
  id: 5, header, amount_cents: 703, order_ids: [3, -3], status: 'pending', email: header.email,
  note: '', number: '', reason: '', created_at: order.created_at
}
const page = (items: unknown[]) => ({ data: { items, total: items.length } })
let wrapper: VueWrapper
async function render(path = '/invoices', locale = 'zh') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: InvoicesView }]
  })
  await router.push(path)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoicesView, {
    attachTo: document.body,
    global: { plugins: [router, i18n], stubs: { teleport: true, Pagination: true } }
  })
  await flushPromises()
  return router
}

beforeEach(() => {
  vi.resetAllMocks()
  client.put.mockResolvedValue({ data: other })
  client.get.mockImplementation(async (path: string) => {
    if (path.endsWith('/headers')) return { data: [header, other] }
    if (path.endsWith('/orders')) return page([order, transfer, refund])
    return page([invoice])
  })
})
afterEach(() => {
  wrapper.unmount()
  document.body.replaceChildren()
})

describe('Invoice orders', () => {
  it.each(['/invoices', '/invoices/records', '/invoices/headers'])('keeps a single state slot while loading %s', async path => {
    let resolve!: (value: { data: unknown }) => void
    client.get.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    await render(path)
    const state = wrapper.get('.iv-list-state').element
    expect(wrapper.get('.console-placeholder').exists()).toBe(true)
    expect(wrapper.find('.empty-state').exists()).toBe(false)
    expect(wrapper.find('select').exists()).toBe(false)
    if (!path.endsWith('headers')) expect(wrapper.findComponent(Select).exists()).toBe(true)
    resolve(path.endsWith('headers') ? { data: [] } : page([]))
    await flushPromises()
    expect(wrapper.get('.iv-list-state').element).toBe(state)
    expect(wrapper.get('.empty-state').exists()).toBe(true)
  })

  it('keeps control nodes and columns mounted across selection, clear and filtering', async () => {
    await render()
    expect(client.get).toHaveBeenCalledWith('/invoices/orders', {
      params: { page: 1, page_size: 20, q: '', eligible: true }
    })
    const nodes = () => wrapper.findAll('col, tbody tr, .iv-selection button, .iv-sum strong').map(n => n.element)
    const before = nodes()
    const boxes = wrapper.findAll('tbody input')
    expect(boxes[2].attributes('disabled')).toBeDefined()
    await boxes[0].setValue(true)
    expect((wrapper.get('.iv-selection input').element as HTMLInputElement).indeterminate).toBe(true)
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(order.paid_cents))
    await wrapper.get('.iv-selection button').trigger('click')
    expect(wrapper.get('.iv-selection button').classes()).toContain('invisible')
    await wrapper.get('.iv-selection input').setValue(true)
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'all')
    await nextTick()
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/invoices/orders', { params: { page: 1, page_size: 20, q: '' } })
    expect(wrapper.findAll('.iv-selected')).toHaveLength(2)
    expect(nodes().every((node, index) => node === before[index])).toBe(true)
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(703))
    expect(wrapper.get('tbody tr td:nth-child(3)').text()).toContain('2.50')
    expect(money(202, 'USDT')).toBe('2.02 USDT')
  })

  it('passes signed IDs unchanged, excludes bonus, switches profiles and refreshes without mutation data', async () => {
    await render()
    await wrapper.get('.iv-selection input').setValue(true)
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    expect(wrapper.get('#invoice-preview strong').text()).toBe(money(703))
    await wrapper.get('input[name="header"][value="2"]').setValue(true)
    await wrapper.get('textarea').setValue('  test  ')
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(client.post).toHaveBeenCalledWith('/invoices', {
      order_ids: [3, -3], header_id: 2, email: other.email, note: 'test'
    })
    expect(client.get.mock.calls.filter(([path]) => path === '/invoices/orders')).toHaveLength(2)
    expect(wrapper.findAll('.iv-selected')).toHaveLength(0)
  })

  it('merges selections across pages and removes a stale selection when eligibility changes', async () => {
    client.get.mockResolvedValueOnce({ data: { items: [order], total: 21 } })
    await render()
    await wrapper.get('tbody tr').trigger('click')
    client.get.mockResolvedValueOnce({ data: { items: [transfer], total: 21 } })
    wrapper.getComponent({ name: 'Pagination' }).vm.$emit('update:page', 2)
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/invoices/orders', {
      params: { page: 2, page_size: 20, eligible: true, q: '' }
    })
    await wrapper.get('.iv-selection input').setValue(true)
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(703))
    client.get.mockResolvedValueOnce(page([{ ...order, eligible: false, reason: 'occupied' }]))
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'all')
    await nextTick()
    await flushPromises()
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(transfer.paid_cents))
  })

  it('preserves a failed application and never retries it automatically', async () => {
    await render()
    await wrapper.get('tbody tr').trigger('click')
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    await wrapper.get('textarea').setValue('test')
    client.post.mockRejectedValueOnce(new Error())
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(client.post).toHaveBeenCalledTimes(1)
    expect(app.showError).toHaveBeenCalledOnce()
    expect(wrapper.get('textarea').element.value).toBe('test')
    expect(wrapper.findAll('.iv-selected')).toHaveLength(1)
  })

  it('retains the previous rows during requests and ignores older responses', async () => {
    await render()
    let release!: (result: ReturnType<typeof page>) => void
    client.get.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'all')
    await nextTick()
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'eligible')
    await nextTick()
    await flushPromises()
    release(page([]))
    await flushPromises()
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
  })

  it('supports a fresh profile in the preview and prevents duplicate submissions', async () => {
    await render()
    await wrapper.get('tbody tr').trigger('click')
    client.get.mockResolvedValueOnce({ data: [] })
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    await wrapper.get('#invoice-preview fieldset button').trigger('click')
    await wrapper.get('input[value="person"]').setValue(true)
    await wrapper.get('#invoice-name').setValue(header.name)
    await wrapper.get('#invoice-email').setValue(header.email)
    client.post.mockResolvedValueOnce({ data: header })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(client.post).toHaveBeenCalledWith('/invoices/headers', { ...header, id: 0 })
    expect(app.showError).not.toHaveBeenCalled()
    expect(wrapper.get('#invoice-preview input[type="email"]').element).toHaveProperty('value', header.email)
    const form = wrapper.get('#invoice-preview')
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    expect(client.post).toHaveBeenCalledTimes(2)
  })
})

describe('Invoice profiles', () => {
  it('opens profile dialogs over the same list without a page load, then cancels in place', async () => {
    const router = await render('/invoices/headers')
    const list = wrapper.get('.iv-list').element
    await wrapper.get('.iv-tools button').trigger('click')
    expect(wrapper.get('[role="dialog"] #invoice-name').exists()).toBe(true)
    expect(router.currentRoute.value.path).toBe('/invoices/headers')
    await wrapper.get('[role="dialog"] form .btn-secondary').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    await wrapper.get('.iv-header-row .btn-secondary').trigger('click')
    expect(wrapper.get('[role="dialog"] #invoice-name').element).toHaveProperty('value', header.name)
    expect(wrapper.get('.iv-list').element).toBe(list)
    expect(client.get).toHaveBeenCalledTimes(1)
    expect(client.post).not.toHaveBeenCalled()
  })

  it('uses the path for new and edit, clears company-only data and submits a full header', async () => {
    const router = await render('/invoices/headers/new')
    expect(wrapper.get('#invoice-tax').exists()).toBe(true)
    await router.push('/invoices/headers/2/edit')
    await flushPromises()
    await wrapper.get('#invoice-name').setValue('  测试丙  ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(client.put).toHaveBeenCalledWith('/invoices/headers/2', { ...other, name: '测试丙' })
    expect(router.currentRoute.value.path).toBe('/invoices/headers')
  })

  it('sends full default profiles and deletes only on confirmation', async () => {
    await render('/invoices/headers')
    await wrapper.get('.iv-header-row .iv-link').trigger('click')
    await flushPromises()
    expect(client.put).toHaveBeenCalledWith('/invoices/headers/2', { ...other, is_default: true })
    await wrapper.get('.iv-header-row .text-error').trigger('click')
    expect(client.delete).not.toHaveBeenCalled()
    await wrapper.get('.btn-danger').trigger('click')
    await flushPromises()
    expect(client.delete).toHaveBeenCalledWith('/invoices/headers/1')
    expect(client.get).toHaveBeenCalledTimes(3)
  })
})

describe('Invoice history and offline review', () => {
  it('keeps user records read-only', async () => {
    await render('/invoices/records', 'en')
    expect(client.get).toHaveBeenCalledWith('/invoices', { params: { page: 1, page_size: 20, q: '', status: '' } })
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.text()).toContain('Request details')
    expect(wrapper.find('#invoice-decision').exists()).toBe(false)
  })

  it.each(['issued', 'rejected'])('validates %s, sends one decision and refreshes the admin queue', async status => {
    await render('/admin/orders/invoices')
    expect(client.get).toHaveBeenCalledWith('/admin/invoices', {
      params: { page: 1, page_size: 20, q: '', status: 'pending' }
    })
    expect(wrapper.get('a').attributes('href')).toBe('/admin/orders/invoices/credit')
    await wrapper.get('tbody button').trigger('click')
    await wrapper.get('#invoice-decision').trigger('submit')
    expect(client.patch).not.toHaveBeenCalled()
    await wrapper.get('#invoice-decision input').setValue(' TEST ')
    if (status === 'rejected') {
      await wrapper.get('.modal-footer .btn-secondary').trigger('click')
      await wrapper.get('textarea').setValue(' reason ')
    }
    await nextTick()
    await wrapper.get('#invoice-decision').trigger('submit')
    await flushPromises()
    expect(client.patch).toHaveBeenCalledWith('/admin/invoices/5', {
      status, number: status === 'issued' ? 'TEST' : '', reason: status === 'rejected' ? 'reason' : ''
    })
    expect(client.get).toHaveBeenCalledTimes(2)
  })
})
