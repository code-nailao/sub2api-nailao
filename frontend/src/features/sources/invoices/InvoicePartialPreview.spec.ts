import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { InvoiceQuote, Order } from '@/api/invoices'
import InvoicesView from './InvoicesView.vue'
import { money } from './useInvoicePage'
import { serviceInvoiceDraft, serviceItems } from './policy/rules'
import { estimateFeeCents } from './estimate/estimate'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const refreshUser = vi.hoisted(() => vi.fn(async () => undefined))
vi.mock('@/api/client', () => ({ default: api }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ refreshUser }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  cachedPublicSettings: { invoice_mode: 'enabled', ticket_mode: 'enabled' }, showSuccess: vi.fn(), showError: vi.fn()
}) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const order: Order = {
  id: 4, order_no: 'FIRST', created_at: new Date(0).toISOString(), currency: 'CNY', eligible: true, reason: '',
  paid_cents: 901, issued_cents: 200, pending_cents: 101, remaining_cents: 600, bonus: 1
}
const transfer: Order = { ...order, id: -1, order_no: 'SECOND', paid_cents: 401, issued_cents: 0, pending_cents: 0, remaining_cents: 401 }
const send = 'button[form=invoice-preview]'
const consent = '#invoice-fee-confirm'
let wrapper: VueWrapper
let revision = 0

function response(amount: number): { data: InvoiceQuote } {
  const key = 'quote-' + ++revision
  return { data: {
    request_id: key, amount_cents: amount, max_amount_cents: 1001, available_cents: 3500, processing_days: 3,
    headers: [{ id: 7, name: '示例抬头', tax: 'A'.repeat(18), email: 'buyer@example.invalid', is_default: true,
      kind: 'company', address: '', phone: '', bank: '', account: '', preview_revision: 'revision-' + key }],
    lines: [{ ...order, allocated_cents: Math.min(600, amount) }, { ...transfer, allocated_cents: Math.max(amount - 600, 0) }],
    options: serviceInvoiceDraft().map(rule => ({
      rule_id: 'public-' + rule.id, category: rule.category, item: rule.item, tax_bps: rule.tax_bps,
      fee_bps: rule.fee_bps, fee_cents: estimateFeeCents(amount, rule.fee_bps ?? 0), processing_days: 3,
      net_cents: amount, tax_cents: 0
    }))
  } }
}

async function open() {
  revision = 0
  api.get.mockResolvedValue({ data: { items: [transfer, order], total: 2 } })
  api.post.mockImplementation(async (path, data) => path === '/invoices/preview' ? response(data.amount_cents ?? 1001) : { data: null })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: InvoicesView }] })
  await router.push('/invoices')
  const i18n = createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoicesView, { attachTo: document.body, global: {
    plugins: [router, i18n], stubs: { teleport: true, Pagination: true }
  } })
  await flushPromises()
  await wrapper.get('.iv-selection input').setValue(true)
  await wrapper.get('.iv-sum button').trigger('click')
  await flushPromises()
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
}
async function settle() {
  await vi.advanceTimersByTimeAsync(280)
  await flushPromises()
}
afterEach(() => {
  wrapper.unmount()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

describe('Partial invoice confirmation', () => {
  it('uses available cents, server order, stable controls and the confirmed revision for the exact amount', async () => {
    await open()
    const input = wrapper.get('#invoice-amount')
    expect(input.attributes('inputmode')).toBe('decimal')
    expect(input.element).toHaveProperty('value', '10.01')
    await wrapper.get('textarea').setValue('保留备注')
    await wrapper.get('input[type=email]').setValue('')
    await wrapper.get(consent).setValue(true)
    await input.setValue('￥7.51')
    expect(wrapper.get(consent).element).toHaveProperty('checked', false)
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    await wrapper.get('#invoice-preview').trigger('submit')
    expect(api.post).toHaveBeenCalledTimes(1)
    await settle()
    expect(wrapper.get('#invoice-amount').element).toBe(input.element)
    expect(wrapper.get('textarea').element).toHaveProperty('value', '保留备注')
    expect(wrapper.get('input[type=email]').element).toHaveProperty('value', '')
    expect(wrapper.get('.iv-available').text()).toContain(money(250))
    expect(wrapper.get('.iv-debit').text()).toContain('−$0.38')
    await wrapper.get('[aria-controls=invoice-lines]').trigger('click')
    const rows = wrapper.findAll('.iv-breakdown > div').slice(1)
    expect(rows.map(row => row.text())).toEqual(['FIRST' + money(600) + money(0), 'SECOND' + money(151) + money(250)])
    await wrapper.get(consent).setValue(true)
    await wrapper.get('#invoice-preview').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenLastCalledWith('/invoices', {
      order_ids: [-1, 4], request_id: 'quote-2', preview_revision: 'revision-quote-2', amount_cents: 751,
      email: '', note: '保留备注', confirmed_fee: true, header_id: 7, rule_id: 'public-standard-0'
    }, { _retry: true })
    expect(refreshUser).toHaveBeenCalledOnce()
  })

  it('blocks unsafe amounts without quoting and restores the full available amount', async () => {
    await open()
    for (const value of ['', '0.00', '-1', '1e1', '1.003', '1,2', '10.02', 'NaN']) {
      await wrapper.get('#invoice-amount').setValue(value)
      await settle()
      expect(wrapper.get(send).attributes('disabled')).toBeDefined()
      expect(wrapper.get('#invoice-amount').attributes('aria-invalid')).toBe('true')
    }
    expect(api.post).toHaveBeenCalledTimes(1)
    await wrapper.get('.iv-fill').trigger('click')
    expect(wrapper.get('#invoice-amount').element).toHaveProperty('value', '10.01')
    expect(wrapper.find('.iv-error').exists()).toBe(false)
  })

  it('discards a delayed quote after the amount changes again and prevents stale consent', async () => {
    await open()
    let release!: (result: ReturnType<typeof response>) => void
    api.post.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    await wrapper.get('#invoice-amount').setValue('1.25')
    await settle()
    const signal = api.post.mock.calls[1][2].signal
    await wrapper.get('#invoice-amount').setValue('2.50')
    await settle()
    expect(signal.aborted).toBe(true)
    await wrapper.get(consent).setValue(true)
    release(response(125))
    await flushPromises()
    expect(wrapper.get('.iv-debit').text()).toContain('−$0.13')
    expect(wrapper.get(consent).element).toHaveProperty('checked', true)
    await wrapper.get('#invoice-preview').trigger('submit')
    expect(api.post.mock.calls[api.post.mock.calls.length - 1][1]).toMatchObject({ amount_cents: 250, request_id: 'quote-2' })
  })

  it('shows the tax inside the fee field only when requested, and supports multiple standard rates', async () => {
    const single = response(1001)
    single.data.options[0].show_tax_rate = true
    api.post.mockResolvedValueOnce(single)
    await open()
    expect(wrapper.get('#iv-rate').text()).toBe('5%（票面税率 1%）')
    expect(wrapper.get('#iv-rate').element.tagName).toBe('OUTPUT')
    expect(wrapper.get('label[for=iv-category]').element.parentElement?.textContent).not.toContain('票面税率')
    const multi = response(800)
    multi.data.options.push({ ...multi.data.options[0], rule_id: 'extra', fee_bps: 400, tax_bps: 300, fee_cents: 32 })
    api.post.mockResolvedValueOnce(multi)
    await wrapper.get('#invoice-amount').setValue('8')
    await settle()
    await wrapper.get('#iv-rate').trigger('click')
    const options = wrapper.findAll('[role=option]')
    expect(options.map(n => n.text().trim())).toEqual(['5%（票面税率 1%）', '4%（票面税率 3%）'])
    await options[1].trigger('click')
    expect(wrapper.get('.iv-debit').text()).toContain('−$0.32')
  })

  it('lists the recommended normal type first, hides single-rate VAT, and keeps unsupported projects out of checkout', async () => {
    await open()
    expect(wrapper.get('#invoice-preview').text()).not.toContain('票面税率')
    expect(wrapper.get('#iv-rate').text()).toBe('5%')
    expect(wrapper.get('#iv-rate').element.tagName).toBe('OUTPUT')
    expect(wrapper.get('#iv-category').text()).toContain('增值税普通发票（推荐）')
    expect(wrapper.get('#iv-project').text()).toBe('技术服务费')
    expect(wrapper.find('#iv-seller').exists()).toBe(false)
    await wrapper.get('#iv-category').trigger('click')
    const options = () => wrapper.findAll('[role=option]').map(n => n.text().trim())
    expect(options()).toEqual(['增值税普通发票（推荐）', '增值税专用发票'])
    await wrapper.findAll('[role=option]')[1].trigger('click')
    await wrapper.get('#iv-rate').trigger('click')
    expect(options()).toEqual(['6%（票面税率 3%）', '9%（票面税率 3%）'])
    await wrapper.findAll('[role=option]')[1].trigger('click')
    expect(wrapper.get('.iv-debit').text()).toContain('−$0.90')
    await wrapper.get(consent).setValue(true)
    await wrapper.get('#iv-project').trigger('click')
    expect(options()).toEqual([...serviceItems, '其他（请联系管理员）'])
    await wrapper.findAll('[role=option]')[5].trigger('click')
    expect(wrapper.get('.iv-contact a').attributes('href')).toContain('/tickets/new')
    expect(wrapper.get(send).attributes('disabled')).toBeDefined()
    await wrapper.get('#invoice-preview').trigger('submit')
    expect(api.post).toHaveBeenCalledTimes(1)
  })
})
