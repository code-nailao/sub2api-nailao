import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { nextTick, reactive } from 'vue'
import type { Header, Invoice, InvoiceAttachment, InvoiceTerms, Order } from '@/api/invoices'
import type { SupportMode } from '@/types'
import Select from '@/components/common/Select.vue'
import InvoicesView from './InvoicesView.vue'
import { money } from './useInvoicePage'

const client = vi.hoisted(() => ({
  get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn(), patch: vi.fn()
}))
const app = vi.hoisted(() => ({
  showSuccess: vi.fn(), showError: vi.fn(), showInfo: vi.fn(), fetchPublicSettings: vi.fn(),
  cachedPublicSettings: { invoice_mode: undefined as SupportMode | undefined }
}))
const refreshUser = vi.hoisted(() => vi.fn(async () => undefined))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ refreshUser }) }))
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
function previewData(orders: Order[], headers = [header, other], options: InvoiceTerms[] = []) {
  return { data: {
    request_id: 'quote-ref', available_cents: 1500,
    amount_cents: orders.reduce((sum, row) => sum + row.paid_cents, 0),
    processing_days: 0,
    lines: orders,
    headers: headers.map(row => ({ ...row, preview_revision: 'version-' + row.id })),
    options
  } }
}
function applicationWrites() {
  return client.post.mock.calls.filter(([path]) => path === '/invoices')
}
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
  app.cachedPublicSettings = reactive({ invoice_mode: undefined })
  client.put.mockResolvedValue({ data: other })
  client.post.mockImplementation(async (path, data) => {
    if (path === '/invoices/preview') return previewData([order, transfer].filter(row => data.order_ids.includes(row.id)))
    return { data: null }
  })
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

describe('Invoice availability', () => {
  it.each(['/invoices', '/invoices/records', '/invoices/headers', '/invoices/headers/new', '/invoices/headers/2/edit'])(
    'shows history only when opening %s during a pause', async path => {
      app.cachedPublicSettings.invoice_mode = 'paused'
      await render(path)
      expect(wrapper.get('[role=status]').text()).toContain('开票申请和抬头管理已暂停')
      expect(wrapper.get('.iv-records').text()).toContain(header.name)
      expect(wrapper.find('.iv-orders, .iv-header-row, .iv-nav, [role=dialog]').exists()).toBe(false)
      expect(client.get).toHaveBeenCalledOnce()
      expect(client.get).toHaveBeenCalledWith('/invoices', expect.objectContaining({
        params: expect.objectContaining({ stage: '' })
      }))
    }
  )

  it('unmounts the inline profile form if invoicing pauses during a preview', async () => {
    await render()
    await wrapper.get('tbody tr').trigger('click')
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    await wrapper.get('#invoice-preview fieldset button').trigger('click')
    await wrapper.get('input[value=person]').setValue(true)
    await wrapper.get('#invoice-name').setValue(header.name)
    const form = wrapper.get('.iv-header-form')
    app.cachedPublicSettings.invoice_mode = 'paused'
    await form.trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role=dialog], .iv-orders').exists()).toBe(false)
    expect(wrapper.find('.iv-records').exists()).toBe(true)
    expect(applicationWrites()).toHaveLength(0)
    app.cachedPublicSettings.invoice_mode = 'enabled'
    await flushPromises()
    expect(wrapper.find('.iv-orders').exists()).toBe(true)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('blocks submission from the old preview before a pending mode change renders', async () => {
    await render()
    await wrapper.get('tbody tr').trigger('click')
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    const form = wrapper.get('#invoice-preview')
    app.cachedPublicSettings.invoice_mode = 'paused'
    await form.trigger('submit')
    expect(applicationWrites()).toHaveLength(0)
  })

  it('keeps a non-mode permission failure local to the profile editor', async () => {
    await render('/invoices/headers/2/edit')
    client.put.mockRejectedValueOnce({ status: 403, reason: 'FORBIDDEN' })
    await wrapper.get('.iv-header-form').trigger('submit')
    await flushPromises()
    expect(app.showError).toHaveBeenCalledOnce()
    expect(app.fetchPublicSettings).not.toHaveBeenCalled()
    expect(wrapper.get('#invoice-name').element).toHaveProperty('value', other.name)
  })

  it('switches a stale preview to history on a pause without replaying the application', async () => {
    await render()
    await wrapper.get('tbody tr').trigger('click')
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    client.post.mockRejectedValueOnce({ status: 403, reason: 'INVOICE_PAUSED' })
    app.fetchPublicSettings.mockResolvedValueOnce(null)
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(app.fetchPublicSettings).toHaveBeenCalledWith(true)
    expect(wrapper.get('.iv-records').text()).toContain(header.name)
    expect(wrapper.find('#invoice-preview, .iv-orders').exists()).toBe(false)
    expect(applicationWrites()).toHaveLength(1)
    expect(app.showError).not.toHaveBeenCalled()
  })

  it.each(['create', 'edit', 'default', 'delete'])('honors a pause on a stale profile %s', async action => {
    const write = action === 'delete' ? client.delete : action === 'create' ? client.post : client.put
    write.mockRejectedValueOnce({ status: 403, reason: 'INVOICE_PAUSED' })
    await render('/invoices/headers')
    if (action === 'delete') {
      await wrapper.get('.iv-header-row .text-error').trigger('click')
      await wrapper.get('.btn-danger').trigger('click')
    } else if (action === 'default') {
      await wrapper.get('.iv-header-row .iv-link').trigger('click')
    } else {
      await wrapper.get(action === 'create' ? '.iv-tools button' : '.iv-header-row .btn-secondary').trigger('click')
      if (action === 'create') {
        await wrapper.get('input[value=person]').setValue(true)
        await wrapper.get('#invoice-name').setValue(header.name)
      }
      await wrapper.get('.iv-header-form').trigger('submit')
    }
    await flushPromises()
    expect(write).toHaveBeenCalledOnce()
    expect(app.fetchPublicSettings).toHaveBeenCalledWith(true)
    expect(wrapper.find('.iv-header-row, [role=dialog]').exists()).toBe(false)
    expect(wrapper.get('.iv-records').text()).toContain(header.name)
  })

  it('clears disabled history and leaves staff review available', async () => {
    client.get.mockRejectedValueOnce({ status: 403, reason: 'INVOICE_DISABLED' })
    const router = await render('/invoices/records')
    expect(wrapper.text()).toContain('发票服务已关闭')
    expect(app.fetchPublicSettings).toHaveBeenCalledWith(true)
    app.cachedPublicSettings.invoice_mode = 'disabled'
    await router.push('/invoices/headers/new')
    await flushPromises()
    expect(wrapper.find('.invoice-workspace').exists()).toBe(false)
    expect(client.get).toHaveBeenCalledOnce()
    await router.push('/admin/orders/invoices')
    await flushPromises()
    expect(wrapper.get('a[href$="/credit"]').attributes('href')).toBe('/admin/orders/invoices/credit')
    await wrapper.get('tbody .iv-link').trigger('click')
    expect(wrapper.find('#invoice-decision').exists()).toBe(true)
    expect(client.get).toHaveBeenLastCalledWith('/admin/invoices', expect.anything())
  })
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
    await wrapper.get('#iv-buyer').trigger('click')
    await wrapper.findAll('[role=option]')[1].trigger('click')
    await wrapper.get('textarea').setValue('  test  ')
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(client.post).toHaveBeenCalledWith('/invoices', {
      order_ids: [3, -3], header_id: 2, email: other.email, note: 'test', preview_revision: 'version-2', request_id: 'quote-ref'
    }, { _retry: true })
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
    expect(applicationWrites()).toHaveLength(1)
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
    client.post.mockResolvedValueOnce(previewData([order], []))
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    await wrapper.get('#invoice-preview fieldset button').trigger('click')
    await wrapper.get('input[value="person"]').setValue(true)
    await wrapper.get('#invoice-name').setValue(header.name)
    await wrapper.get('#invoice-email').setValue(header.email)
    client.post.mockResolvedValueOnce({ data: header })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(client.post).toHaveBeenCalledWith('/invoices/headers', { ...header, id: 0 }, { _retry: true })
    expect(app.showError).not.toHaveBeenCalled()
    expect(wrapper.get('#invoice-preview input[type="email"]').element).toHaveProperty('value', header.email)
    const form = wrapper.get('#invoice-preview')
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    expect(applicationWrites()).toHaveLength(1)
    expect(client.post.mock.calls.filter(([path]) => path === '/invoices/headers')).toHaveLength(1)
  })
})

describe('Confirmed invoice terms', () => {
  const company: Header = { ...header, kind: 'company', tax: 'A'.repeat(18) }
  const standard: InvoiceTerms = {
    rule_id: 'standard', item: '信息服务', seller: 'default', category: 'normal', tax_bps: 600,
    net_cents: 473, tax_cents: 28, processing_days: 0
  }
  const special: InvoiceTerms = { ...standard, rule_id: 'special', category: 'special' }
  const alternate: InvoiceTerms = {
    ...standard, rule_id: 'alternate', seller: 'tech', item: '技术服务', tax_bps: null, net_cents: 501, tax_cents: 0
  }
  async function open() {
    client.post.mockResolvedValueOnce(previewData([order], [company, other], [standard, special, alternate]))
    await render()
    await wrapper.get('tbody tr').trigger('click')
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
  }
  async function choose(id: string, label: string) {
    await wrapper.get(id).trigger('click')
    const option = wrapper.findAll('[role=option]').find(node => node.text().includes(label))
    expect(option).toBeDefined()
    await option!.trigger('click')
    await flushPromises()
  }
  it('selects only a configured combination, preserving the full price and clearing special on personal profiles', async () => {
    await open()
    expect(wrapper.get('#iv-rate').text()).toBe('0%')
    expect(wrapper.get('label[for=iv-category]').element.parentElement?.textContent).not.toContain('6%')
    await choose('#iv-category', '专用发票')
    await choose('#iv-buyer', other.name)
    expect(wrapper.get('#iv-category').text()).toContain('普通发票')
    await wrapper.get('#iv-category').trigger('click')
    expect(wrapper.findAll('[role=option]').map(row => row.text())).toEqual(['增值税普通发票（推荐）'])
    await wrapper.get('[role=option]').trigger('click')
    expect(wrapper.find('#iv-seller').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('开票主体')
    await choose('#iv-project', '技术服务')
    expect(wrapper.get('#iv-project').text()).toContain('技术服务')
    expect(wrapper.get('#iv-rate').text()).toBe('0%')
    expect(wrapper.get('label[for=iv-category]').element.parentElement?.textContent).not.toContain('免税')
    expect(wrapper.find('.iv-fee').exists()).toBe(false)
    expect(wrapper.find('#invoice-fee-confirm').exists()).toBe(false)
    expect(wrapper.text()).toContain('不另扣余额')
    expect(wrapper.get('#invoice-preview strong').text()).toBe(money(order.paid_cents))
    await wrapper.get('#invoice-preview').trigger('submit')
    expect(applicationWrites()[0][1]).toEqual({
      order_ids: [order.id], header_id: other.id, preview_revision: 'version-2', request_id: 'quote-ref',
      rule_id: 'alternate', email: other.email, note: ''
    })
  })
  it('edits a profile inside the preview without leaking the revision or losing order and note state', async () => {
    await open()
    await wrapper.get('textarea').setValue('保留')
    await wrapper.findAll('#invoice-preview button').find(node => node.text() === '编辑抬头')!.trigger('click')
    await wrapper.get('#invoice-name').setValue('更新名称')
    const update = { ...company, name: '更新名称' }
    client.put.mockResolvedValueOnce({ data: update })
    client.post.mockResolvedValueOnce(previewData([order], [update], [standard]))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(client.put).toHaveBeenCalledWith('/invoices/headers/1', update, { _retry: true })
    expect(wrapper.get('#iv-buyer').text()).toContain('更新名称')
    expect(wrapper.get('#invoice-preview textarea').element).toHaveProperty('value', '保留')
    expect(wrapper.findAll('.iv-selected')).toHaveLength(1)
    expect(applicationWrites()).toHaveLength(0)
  })

  const priced = { ...standard, fee_cents: 15, fee_bps: 300 }
  const pricedSpecial = { ...special, fee_cents: 30, fee_bps: 600 }
  async function openFee(available = 1500) {
    const response = previewData([order], [company, other], [priced, pricedSpecial])
    response.data.available_cents = available
    client.post.mockResolvedValueOnce(response)
    await render()
    await wrapper.get('tbody tr').trigger('click')
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
  }
  const consent = '#invoice-fee-confirm'
  const send = 'button[form=invoice-preview]'
  it('separates fees from tax and requires fresh consent for any change of rate or profile', async () => {
    await openFee()
    const form = wrapper.get('#invoice-preview')
    expect(wrapper.get('.iv-fee').text()).toContain(money(15))
    expect(form.get('#iv-rate').text()).toBe('3%')
    expect(form.get('label[for=iv-category]').element.parentElement?.textContent).not.toContain('票面税率 6%')
    expect(form.text()).not.toContain('不含税金额')
    expect(form.text()).not.toContain('税额')
    expect(form.text()).not.toContain(money(28))
    expect(wrapper.get('.iv-parity').text()).toBe('人民币 ¥1 = 站内余额 $1')
    expect(wrapper.get('.iv-debit').text()).toContain('−$0.15')
    expect(wrapper.get('.iv-balance').text()).toContain('$15.00')
    expect(wrapper.get('.iv-balance').text()).toContain('$14.85')
    expect(wrapper.get(consent).attributes('aria-describedby')).toBe('iv-deduction')
    expect(form.get('strong').text()).toBe(money(order.paid_cents))
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    await form.trigger('submit')
    expect(applicationWrites()).toHaveLength(0)
    await wrapper.get(consent).setValue(true)
    await choose('#iv-category', '专用发票')
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    expect(wrapper.get('.iv-fee').text()).toContain(money(30))
    expect(wrapper.get('.iv-balance').text()).toContain('$14.70')
    await wrapper.get(consent).setValue(true)
    await choose('#iv-buyer', other.name)
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    await wrapper.get(consent).setValue(true)
    const mail = form.get('input[type=email]')
    expect(mail.attributes('required')).toBeUndefined()
    expect(mail.element).toHaveProperty('value', other.email)
    await mail.setValue('broken')
    await form.trigger('submit')
    expect(applicationWrites()).toHaveLength(0)
    await mail.setValue('')
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    await flushPromises()
    expect(applicationWrites()).toHaveLength(1)
    expect(applicationWrites()[0][1]).toEqual({
      order_ids: [order.id], header_id: other.id, preview_revision: 'version-2', rule_id: 'standard',
      request_id: 'quote-ref', confirmed_fee: true, email: '', note: ''
    })
    expect(refreshUser).toHaveBeenCalledOnce()
  })

  it('keeps the wallet unit distinct from the invoice currency for English users too', async () => {
    client.post.mockResolvedValueOnce(previewData([order], [company], [priced]))
    await render('/invoices', 'en')
    await wrapper.get('tbody tr').trigger('click')
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    expect(wrapper.get('.iv-parity').text()).toBe('¥1 CNY = $1 in site credit')
    expect(wrapper.get('.iv-debit').text()).toContain('−$0.15')
    expect(wrapper.get('#iv-rate').text()).toBe('3%')
    expect(wrapper.get('label[for=iv-category]').element.parentElement?.textContent).not.toContain('VAT rate 6%')
    expect(wrapper.get('.iv-fee').text()).toContain('3%')
    expect(wrapper.get('.iv-fee').text()).toContain(money(15))
    expect(wrapper.get('.iv-balance').text()).toContain('$14.85')
  })

  it('prevents partial payment and refreshes only the quote when funds change', async () => {
    await openFee(14)
    expect(wrapper.find(consent).exists()).toBe(false)
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    expect(wrapper.get('.iv-fee').text()).toContain('$0.01')
    expect(wrapper.get('.iv-balance').text()).toContain('$0.14')
    expect(wrapper.get('.iv-balance').text()).not.toContain('→')
    await wrapper.get('#invoice-preview').trigger('submit')
    expect(applicationWrites()).toHaveLength(0)
    client.post.mockResolvedValueOnce(previewData([order], [company], [priced]))
    await wrapper.get('.iv-fee button').trigger('click')
    await flushPromises()
    await wrapper.get(consent).setValue(true)
    client.post.mockRejectedValueOnce({ status: 409, reason: 'INVOICE_INSUFFICIENT_BALANCE' })
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('余额已变化')
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    expect(applicationWrites()).toHaveLength(1)
  })

  it('reselects the same combination across revisions and keeps the cleared email and fee unconfirmed', async () => {
    await openFee()
    await choose('#iv-category', '专用发票')
    await wrapper.get('#invoice-preview input[type=email]').setValue('')
    await wrapper.get(consent).setValue(true)
    client.post.mockRejectedValueOnce({ status: 409 })
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    client.post.mockResolvedValueOnce(previewData([order], [company], [priced, {
      ...pricedSpecial, rule_id: 'new-special', fee_bps: 100, fee_cents: 5
    }]))
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(wrapper.get('#iv-category').text()).toContain('专用发票')
    expect(wrapper.get('#invoice-preview input[type=email]').element).toHaveProperty('value', '')
    expect(wrapper.get(consent).element).toHaveProperty('checked', false)
    expect(wrapper.get('.iv-fee').text()).toContain(money(5))
    expect(wrapper.get('[role=alert]').text()).toContain('已变更')
    expect(applicationWrites()).toHaveLength(1)
  })

  it('directs an uncertain paid submission to history without replay', async () => {
    await openFee()
    await wrapper.get(consent).setValue(true)
    client.post.mockRejectedValueOnce({ status: 0 })
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=alert] a').attributes('href')).toBe('/invoices/records')
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    expect(applicationWrites()).toHaveLength(1)
  })

  it('lets the user discard stale selections even when those orders are no longer listed', async () => {
    await render()
    await wrapper.get('tbody tr').trigger('click')
    client.post.mockRejectedValueOnce({ status: 409 })
    await wrapper.get('.iv-sum button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert] button').text()).toContain('重新选择')
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('.iv-selected')).toHaveLength(0)
    expect(wrapper.find('#invoice-preview').exists()).toBe(false)
  })

  it('requires a fresh confirmation after a conflict and never retries a write', async () => {
    await open()
    await choose('#iv-category', '专用发票')
    client.post.mockRejectedValueOnce({ status: 409 })
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('重新预览')
    expect(wrapper.get('button[form=invoice-preview]').attributes('disabled')).toBeDefined()
    expect(applicationWrites()[0][1].rule_id).toBe('special')
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(applicationWrites()).toHaveLength(1)
    expect(wrapper.find('#iv-category').exists()).toBe(false)
    expect(wrapper.get('#invoice-preview').text()).toContain('电子普通发票')
  })
})

describe('Invoice profiles', () => {
  it('shows all company fields immediately and saves a wrapped address without email', async () => {
    await render('/invoices/headers/new')
    const form = wrapper.get('form')
    expect(form.find('details').exists()).toBe(false)
    expect(form.findAll('[required]').map(field => field.attributes('id'))).toEqual(['invoice-name', 'invoice-tax'])
    expect(form.get('label[for="invoice-email"]').text()).toContain('用于接收发票')
    const company = { ...header, id: 0, kind: 'company', name: '企业示例', tax: 'A'.repeat(18),
      address: '测试园区 示例楼', email: '', is_default: false }
    await form.get('#invoice-name').setValue(company.name)
    await form.get('#invoice-tax').setValue(company.tax)
    await form.get('textarea#invoice-address').setValue('测试园区\n示例楼')
    await form.get('#invoice-email').setValue('incorrect')
    await form.trigger('submit')
    expect(client.post).not.toHaveBeenCalled()
    await form.get('#invoice-email').setValue('')
    client.post.mockResolvedValueOnce({ data: { ...company, id: 3 } })
    await form.trigger('submit')
    await flushPromises()
    expect(client.post).toHaveBeenCalledWith('/invoices/headers', company, { _retry: true })
  })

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
    expect(client.put).toHaveBeenCalledWith('/invoices/headers/2', { ...other, name: '测试丙' }, { _retry: true })
    expect(router.currentRoute.value.path).toBe('/invoices/headers')
  })

  it('sends full default profiles and deletes only on confirmation', async () => {
    await render('/invoices/headers')
    await wrapper.get('.iv-header-row .iv-link').trigger('click')
    await flushPromises()
    expect(client.put).toHaveBeenCalledWith('/invoices/headers/2', { ...other, is_default: true }, { _retry: true })
    await wrapper.get('.iv-header-row .text-error').trigger('click')
    expect(client.delete).not.toHaveBeenCalled()
    await wrapper.get('.btn-danger').trigger('click')
    await flushPromises()
    expect(client.delete).toHaveBeenCalledWith('/invoices/headers/1', { _retry: true })
    expect(client.get).toHaveBeenCalledTimes(3)
  })
})

describe('Invoice history and offline review', () => {
  it('opens the exact invoice linked by a notification and consumes only that parameter', async () => {
    const router = await render('/invoices/records?invoice=5&from=alerts')
    expect(client.get).toHaveBeenCalledWith('/invoices', {
      params: { invoice_id: 5, page_size: 1 }, signal: expect.any(AbortSignal)
    })
    expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
    expect(router.currentRoute.value.query).toEqual({ from: 'alerts' })
  })

  it('keeps user records read-only', async () => {
    await render('/invoices/records', 'en')
    expect(client.get).toHaveBeenCalledWith('/invoices', { params: { page: 1, page_size: 20, q: '', stage: '' } })
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.text()).toContain('Request details')
    expect(wrapper.find('#invoice-decision').exists()).toBe(false)
  })

  it.each(['issued', 'rejected'])('validates %s, sends one decision and refreshes the admin queue', async status => {
    await render('/admin/orders/invoices')
    expect(client.get).toHaveBeenCalledWith('/admin/invoices', {
      params: { page: 1, page_size: 20, q: '', stage: 'open' }
    })
    expect(wrapper.get('a[href$="/credit"]').attributes('href')).toBe('/admin/orders/invoices/credit')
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
    }, { _retry: true })
    expect(client.get).toHaveBeenCalledTimes(2)
  })
})

describe('Invoice files', () => {
  const pdf = new File(['%PDF-1.7'], 'draft.PDF', { type: 'application/pdf' })
  const xml = new File(['<Invoice/>'], 'draft.xml', { type: 'application/xml' })
  const ofd = new File(['PK\x03\x04'], 'draft.ofd', { type: 'application/octet-stream' })
  const attachments: InvoiceAttachment[] = [
    { id: 10, format: 'xml', created_at: invoice.created_at, size: xml.size },
    { id: 2, format: 'pdf', created_at: invoice.created_at, size: pdf.size }
  ]
  const issued: Invoice = { ...invoice, number: '001', status: 'issued', attachments }
  const adminPath = '/admin/orders/invoices'
  const userPath = '/invoices/records'
  const submit = () => wrapper.get('#invoice-decision').trigger('submit')
  const drop = (...files: File[]) => wrapper.get('.iv-drop').trigger('drop', { dataTransfer: { files } })
  const pick = async (...files: File[]) => {
    const input = wrapper.get('input[type=file]')
    Object.defineProperty(input.element, 'files', { configurable: true, value: files })
    await input.trigger('change')
  }
  async function review(row = invoice, locale = 'zh') {
    client.post.mockResolvedValue({ data: { status: 'issued' } })
    client.get.mockResolvedValueOnce(page([row]))
    await render(adminPath, locale)
    await wrapper.get('tbody .iv-link').trigger('click')
  }

  it('combines number and repeated files in one write, preserving the upload controls across edits', async () => {
    await review()
    const rows = () => wrapper.findAll('.iv-file-row, .iv-drop, .iv-submit').map(entry => entry.element)
    const initial = rows()
    const primary = wrapper.get('.iv-submit')
    expect(primary.text()).toBe('仅登记号码')
    await pick(pdf, xml)
    expect(primary.text()).toBe('上传并确认开具')
    await submit()
    expect(client.post).not.toHaveBeenCalled()
    await wrapper.get('#invoice-decision input[type=text]').setValue(' 001 ')
    await wrapper.get('.iv-remove-file').trigger('click')
    expect(wrapper.get('.iv-files').text()).not.toContain(pdf.name)
    await drop(pdf, ofd)
    expect(rows().map((el, i) => el === initial[i])).toEqual(initial.map(() => true))
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.findAll('.iv-remove-file')).toHaveLength(3)
    expect(primary.attributes('disabled')).toBeUndefined()
    let finish!: () => void
    client.post.mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve({ data: { status: 'issued' } }) }))
    await Promise.all([submit(), submit()])
    expect(rows().map((el, i) => el === initial[i])).toEqual(initial.map(() => true))
    expect(primary.text()).toBe('上传中…')
    expect(wrapper.get('.iv-drop').attributes('disabled')).toBeDefined()
    expect(client.patch).not.toHaveBeenCalled()
    expect(client.post).toHaveBeenCalledOnce()
    const [url, data, config] = client.post.mock.calls[0]
    expect(url).toBe('/admin/invoices/5/attachments')
    expect(config).toMatchObject({
      _retry: true, headers: { 'Content-Type': 'multipart/form-data' },
      adapter: 'fetch', fetchOptions: { mode: 'same-origin', redirect: 'error' }
    })
    expect(data).toBeInstanceOf(FormData)
    expect(data.get('number')).toBe('001')
    expect(data.get('revision')).toBe('')
    expect(data.getAll('files')).toEqual([xml, pdf, ofd])
    finish()
    await flushPromises()
    expect(client.get).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('rejects invalid selections atomically and prevents accidental number-only submission', async () => {
    await review()
    await wrapper.get('#invoice-decision input[type=text]').setValue('001')
    await drop(pdf, new File(['text'], 'draft.txt'))
    expect(wrapper.get('[role=alert]').text()).toContain('仅支持')
    expect(wrapper.find('.iv-remove-file').exists()).toBe(false)
    await submit()
    expect(client.patch).not.toHaveBeenCalled()
    await pick(new File([], 'empty.xml'))
    expect(wrapper.get('[role=alert]').text()).toContain('不能为空')
    const limit = 10 * 1024 * 1024
    await drop(new File([new Uint8Array(limit + 1)], 'large.pdf'))
    expect(wrapper.get('[role=alert]').text()).toContain('10 MiB')
    await drop(new File([new Uint8Array(limit)], 'limit.pdf'))
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    await pick(pdf)
    expect(wrapper.get('[role=alert]').text()).toContain('每种格式')
    expect(wrapper.text()).toContain('limit.pdf')
    await drop(xml, ofd, pdf)
    expect(wrapper.get('[role=alert]').text()).toContain('最多选择')
    await wrapper.get('.iv-remove-file').trigger('click')
    expect(wrapper.get('.iv-submit').text()).toBe('仅登记号码')
    expect(client.post).not.toHaveBeenCalled()
  })

  it('keeps the number immutable and requires fresh confirmation for changed replacements', async () => {
    await review(issued)
    expect(wrapper.find('#invoice-decision input[type=text]').exists()).toBe(false)
    expect(wrapper.get('.iv-submit').attributes('disabled')).toBeDefined()
    await drop(ofd)
    expect(wrapper.find('[type=checkbox]').exists()).toBe(false)
    expect(wrapper.get('.iv-submit').attributes('disabled')).toBeUndefined()
    await pick(pdf)
    expect(wrapper.text()).toContain('确认替换已有的 PDF')
    await submit()
    expect(client.post).not.toHaveBeenCalled()
    await wrapper.get('[type=checkbox]').setValue(true)
    await wrapper.get('.iv-remove-file').trigger('click')
    expect(wrapper.findAll('.iv-files .iv-download')).toHaveLength(2)
    await pick(pdf)
    expect(wrapper.get('[type=checkbox]').element).toHaveProperty('checked', false)
    await wrapper.get('[type=checkbox]').setValue(true)
    await submit()
    await flushPromises()
    const form: FormData = client.post.mock.calls[0][1]
    expect(form.get('number')).toBe(issued.number)
    expect(form.get('revision')).toBe('2,10')
    expect(form.getAll('files')).toEqual([ofd, pdf])
    expect(attachments.map(file => file.id)).toEqual([10, 2])
    expect(client.patch).not.toHaveBeenCalled()
  })

  it('can add a first file to a number-only invoice without changing status', async () => {
    await review({ ...issued, attachments: undefined }, 'en')
    expect(wrapper.text()).toContain('No files')
    await pick(xml)
    await submit()
    await flushPromises()
    const form: FormData = client.post.mock.calls[0][1]
    expect(form.get('number')).toBe(issued.number)
    expect(form.get('revision')).toBe('')
    expect(form.getAll('files')).toEqual([xml])
    expect(client.patch).not.toHaveBeenCalled()
  })

  it('preserves the draft on failure, never replays, and blocks stale writes on conflict', async () => {
    await review(issued)
    client.post.mockRejectedValueOnce({ status: 0 }).mockRejectedValueOnce({ status: 409 })
    await drop(ofd)
    await submit()
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('上传结果')
    expect(wrapper.text()).toContain(ofd.name)
    expect(client.post).toHaveBeenCalledOnce()
    await submit()
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('发票状态已变')
    await submit()
    expect(client.post).toHaveBeenCalledTimes(2)
    await wrapper.get('.modal-footer .btn-secondary').trigger('click')
    await flushPromises()
    expect(client.get).toHaveBeenCalledTimes(2)
  })

  it.each([
    [400, '文件完整'], [413, '文件完整'], [401, '登录已过期'], [503, '文件服务暂不可用']
  ] as const)('reports upload failure %s without discarding the selection', async (status, hint) => {
    await review(issued)
    client.post.mockRejectedValueOnce({ status })
    await drop(ofd)
    await submit()
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain(hint)
    expect(wrapper.text()).toContain(ofd.name)
    expect(client.post).toHaveBeenCalledOnce()
  })

  it('does not upload a draft when rejecting an application', async () => {
    await review()
    await drop(pdf)
    await wrapper.get('.modal-footer .btn-secondary').trigger('click')
    await wrapper.get('textarea').setValue('reason')
    await submit()
    await flushPromises()
    expect(client.post).not.toHaveBeenCalled()
    expect(client.patch).toHaveBeenCalledWith('/admin/invoices/5', {
      status: 'rejected', number: '', reason: 'reason'
    }, { _retry: true })
  })

  it('explains number-only records and never exposes admin controls in user history', async () => {
    client.get.mockResolvedValueOnce(page([{ ...issued, attachments: undefined }]))
    await render(userPath)
    expect(wrapper.text()).toContain('暂无附件')
    await wrapper.get('tbody .iv-link').trigger('click')
    expect(wrapper.text()).toContain('尚未上传原件')
    expect(wrapper.find('.iv-download, input[type=file], #invoice-decision').exists()).toBe(false)
  })

  it.each(['enabled', 'paused'] as const)('downloads all originals from history and individual files from details in %s mode', async mode => {
    app.cachedPublicSettings.invoice_mode = mode
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const create = vi.fn(() => 'blob:invoice')
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = create
      static revokeObjectURL = vi.fn()
    })
    try {
      const binaryPDF = new Blob([pdf], { type: 'application/octet-stream' })
      const binaryXML = new Blob([xml], { type: 'application/octet-stream' })
      client.get.mockResolvedValueOnce(page([issued]))
        .mockResolvedValueOnce({ data: binaryPDF }).mockResolvedValueOnce({ data: binaryXML })
        .mockResolvedValueOnce({ data: binaryXML })
      await render(userPath, 'en')
      const shortcut = wrapper.get('.iv-quick')
      expect(shortcut.text()).toBe('Download all (2)')
      await Promise.all([shortcut.trigger('click'), shortcut.trigger('click')])
      await vi.waitFor(() => expect(click).toHaveBeenCalledTimes(2))
      expect(client.get).toHaveBeenCalledWith('/invoices/5/attachments/2', expect.objectContaining({
        responseType: 'blob', headers: { Accept: 'application/octet-stream' },
        adapter: 'fetch', fetchOptions: expect.objectContaining({ mode: 'same-origin', redirect: 'error' })
      }))
      expect(create).toHaveBeenCalledWith(binaryPDF)
      expect(click.mock.instances[0]).toHaveProperty('download', 'invoice-5.pdf')
      expect(click.mock.instances[1]).toHaveProperty('download', 'invoice-5.xml')
      expect(app.showInfo).toHaveBeenCalledOnce()
      await wrapper.get('tbody .iv-link').trigger('click')
      expect(wrapper.findAll('.iv-files .iv-download')).toHaveLength(2)
      expect(wrapper.find('input[type=file]').exists()).toBe(false)
      await wrapper.get('[aria-label="Download XML original"]').trigger('click')
      await vi.waitFor(() => expect(click).toHaveBeenCalledTimes(3))
      expect(client.get).toHaveBeenLastCalledWith('/invoices/5/attachments/10', expect.anything())
      expect(create).toHaveBeenLastCalledWith(binaryXML)
    } finally {
      click.mockRestore()
      vi.unstubAllGlobals()
    }
  })

  it('uses the admin download route and surfaces invalid responses as errors', async () => {
    await review(issued)
    client.get.mockResolvedValueOnce({ data: new Blob(['<html />'], { type: 'text/html' }) })
    await wrapper.get('.iv-files .iv-download').trigger('click')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/admin/invoices/5/attachments/2', expect.objectContaining({ responseType: 'blob' }))
    expect(app.showError).toHaveBeenCalledWith(expect.stringContaining('无法下载'))
  })
})
