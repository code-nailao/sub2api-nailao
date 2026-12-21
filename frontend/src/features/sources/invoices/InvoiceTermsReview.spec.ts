import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { invoicesAPI, type Invoice, type InvoiceTerms } from '@/api/invoices'
import InvoiceRecords from './InvoiceRecords.vue'
import InvoiceTermsSummary from './InvoiceTermsSummary.vue'
import { money } from './useInvoicePage'

vi.mock('@/api/client', () => ({ default: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))

const terms: InvoiceTerms = {
  rule_id: 'internal-rule', seller: 'tech', item: '示例项目', category: 'special',
  tax_bps: 600, net_cents: 100, tax_cents: 6, processing_days: 1
}
const withFee = { ...terms, fee_bps: 235, fee_cents: 2 }
const pending: Invoice = {
  id: 1, status: 'pending', terms, amount_cents: 106, order_ids: [1, 2],
  header: { id: 1, name: '示例抬头', kind: 'company', tax: '', email: '', address: '', phone: '',
    bank: '', account: '', is_default: false },
  created_at: new Date(0).toISOString(), email: '', note: '', reason: '', number: ''
}
const file = new File(['%PDF-'], 'sample.pdf')
const issued: Invoice = {
  ...pending, status: 'issued', number: 'TEST',
  attachments: [{ id: 1, format: 'pdf', size: file.size, created_at: pending.created_at }]
}
let wrapper: VueWrapper

async function open(record: Invoice, admin = true, locale = 'zh') {
  vi.spyOn(invoicesAPI, 'records').mockResolvedValue({ items: [record], total: 1 })
  vi.spyOn(invoicesAPI, 'decide').mockResolvedValue(undefined)
  vi.spyOn(invoicesAPI, 'uploadAttachments').mockResolvedValue(undefined)
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: InvoiceRecords }] })
  const i18n = createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoiceRecords, {
    props: { admin },
    global: { plugins: [router, i18n], stubs: { teleport: true, Pagination: true } }
  })
  await flushPromises()
  await wrapper.get('tbody .iv-link').trigger('click')
}

const submit = () => wrapper.get('#invoice-decision').trigger('submit')
const drop = () => wrapper.get('.iv-drop').trigger('drop', { dataTransfer: { files: [file] } })
const checkbox = '#invoice-decision input[type=checkbox]'

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
})

describe('Invoice terms in history and review', () => {
  it.each([
    ['pending', 'zh', '已扣开票费', '从账户余额单独扣除'],
    ['issued', 'en', 'Fee charged', 'deducted separately from the account balance'],
    ['rejected', 'zh', '已退回开票费', '全额退回账户余额'],
    ['rejected', 'en', 'Fee refunded', 'returned in full to the account balance']
  ] as const)('keeps the saved fee separate from the gross total and tax for %s (%s)', async (status, locale, label, note) => {
    await open({ ...(status === 'issued' ? issued : pending), status, terms: { ...withFee, fee_refunded: status === 'rejected' } }, false, locale)
    expect(wrapper.get('tbody').text()).toContain(locale === 'zh' ? '税率 6%' : 'Tax rate 6%')
    expect(wrapper.get('tbody .iv-right strong').text()).toBe(money(pending.amount_cents))
    expect(wrapper.get('tbody .iv-record-fee').text()).toBe(`${label} ${money(withFee.fee_cents)}`)
    expect(wrapper.get('.invoice-dialog strong').text()).toBe(money(pending.amount_cents))
    const summary = wrapper.getComponent(InvoiceTermsSummary)
    expect(summary.text()).toContain(label)
    if (status === 'pending') expect(summary.text()).toContain('受理后预计 1 个工作日')
    expect(summary.text()).toContain(note)
    expect(summary.findAll('dd').slice(1).map(el => el.text())).toEqual([
      money(terms.net_cents), '6%', money(terms.tax_cents), money(withFee.fee_cents), '2.35%'
    ])
    expect(wrapper.find('#invoice-decision').exists()).toBe(false)
  })

  it.each([false, undefined])('does not infer a refund from a rejected status without a receipt (%s)', async receipt => {
    await open({ ...pending, status: 'rejected', terms: { ...withFee, fee_refunded: receipt } }, false)
    expect(wrapper.get('tbody .iv-record-fee').text()).toContain('开票费退款待核实')
    expect(wrapper.getComponent(InvoiceTermsSummary).text()).toContain('暂未确认退款')
    expect(wrapper.text()).not.toContain('已退回开票费')
  })

  it.each([undefined, 0, -1])('never infers a charge or refund from a rate alone (fee=%s)', async cents => {
    await open({ ...pending, terms: { ...withFee, fee_cents: cents } })
    expect(wrapper.find('.iv-record-fee').exists()).toBe(false)
    expect(wrapper.getComponent(InvoiceTermsSummary).text()).not.toMatch(/开票费|2\.35%/)
    await wrapper.get('.modal-footer .btn-secondary').trigger('click')
    expect(wrapper.find('#invoice-refund').exists()).toBe(false)
  })

  it('shows the saved charge even when tax is exempt and the fee rate is absent', async () => {
    await open({ ...pending, terms: {
      ...terms, seller: 'default', category: 'normal', tax_bps: null, tax_cents: 0,
      net_cents: pending.amount_cents, fee_cents: withFee.fee_cents
    } }, false)
    const summary = wrapper.getComponent(InvoiceTermsSummary)
    expect(summary.text()).not.toContain('开票主体')
    expect(summary.get('dd').text()).toBe(terms.item)
    expect(wrapper.get('tbody').text()).toContain('普通发票 · 免税')
    expect(summary.text()).toContain('免税')
    expect(summary.text()).toContain('已扣开票费')
    expect(summary.text()).toContain(money(withFee.fee_cents))
    expect(summary.text()).not.toContain('开票费率')
  })

  it.each([['zh', '开票主体', '接收邮箱', '未填写'], ['en', 'Issuer', 'Delivery email', 'Not provided']])(
    'keeps unknown issuers generic and a cleared delivery address empty (%s)', async (locale, issuer, email, empty) => {
      await open({
        ...pending, terms: { ...terms, seller: 'other' }, header: { ...pending.header, email: 'profile-contact' }
      }, true, locale)
      expect(wrapper.getComponent(InvoiceTermsSummary).get('dd').text()).toBe(issuer)
      const details = wrapper.get('.invoice-dialog > dl')
      expect(details.text()).toContain(email)
      expect(details.text()).toContain(empty)
      expect(wrapper.html()).not.toContain('profile-contact')
    }
  )

  it.each([['zh', '仅将已扣的开票费', '退回用户账户余额'], ['en', 'returns only', 'account balance']])(
    'confirms only the original fee refund and sends one rejection without amounts (%s)', async (locale, only, balance) => {
      await open({ ...pending, terms: withFee }, true, locale)
      const toggle = wrapper.get('.modal-footer .btn-secondary')
      expect(wrapper.find('#invoice-refund').exists()).toBe(false)
      await toggle.trigger('click')
      const notice = wrapper.get('#invoice-refund').text()
      expect(notice).toContain(money(pending.amount_cents))
      expect(notice).toContain(only)
      expect(notice).toContain(money(withFee.fee_cents))
      expect(notice).toContain(balance)
      expect(notice).not.toContain(money(terms.tax_cents))
      expect(wrapper.get('.iv-submit').attributes('aria-describedby')).toBe('invoice-refund')
      expect(wrapper.get('.iv-submit').attributes('disabled')).toBeDefined()
      await toggle.trigger('click')
      expect(wrapper.find('#invoice-refund').exists()).toBe(false)
      await toggle.trigger('click')
      await wrapper.get('textarea').setValue(' reason ')
      await Promise.all([submit(), submit()])
      expect(invoicesAPI.decide).toHaveBeenCalledOnce()
      expect(invoicesAPI.decide).toHaveBeenCalledWith(pending.id, { status: 'rejected', reason: 'reason', number: '' })
    }
  )

  it.each([
    [null, '免税', 0], [0, '0%', 0], [600, '6%', 6], [605, '6.05%', 6]
  ] as const)('shows the saved rate for %s bps in both views and keeps downloads available', async (bps, rate, tax) => {
    const snapshot = { ...terms, category: 'normal' as const, tax_bps: bps, tax_cents: tax, net_cents: 106 - tax }
    await open({ ...issued, terms: snapshot }, false)
    expect(wrapper.get('tbody').text()).toContain(`普通发票 · ${rate}`)
    const summary = wrapper.getComponent(InvoiceTermsSummary)
    expect(summary.text()).toContain('申请时快照')
    expect(summary.text()).not.toContain('开票主体')
    expect(summary.text()).toContain('普通发票')
    expect(summary.findAll('dd').map(el => el.text())).toEqual([
      snapshot.item, money(snapshot.net_cents), rate, money(snapshot.tax_cents)
    ])
    expect(summary.text()).not.toContain('受理后预计')
    expect(wrapper.get('.invoice-dialog').text()).toContain('价税合计')
    expect(wrapper.get('.invoice-dialog strong').text()).toBe(money(issued.amount_cents))
    expect(wrapper.html()).not.toContain(terms.rule_id)
    expect(wrapper.find('#invoice-decision').exists()).toBe(false)
    expect(wrapper.findAll('button.iv-download')).toHaveLength(2)
  })

  it.each([
    [false, false], [true, false], [false, true], [true, true]
  ] as const)('requires confirmation before issuance with upload=%s and fee=%s', async (upload, charged) => {
    const record = charged ? { ...pending, terms: withFee } : pending
    await open(record, true, 'en')
    expect(wrapper.get('tbody').text()).toContain(charged ? 'Special VAT · Tax rate 6%' : 'Special VAT · 6%')
    expect(wrapper.getComponent(InvoiceTermsSummary).text()).toContain('1 business day after acceptance')
    await wrapper.get('#invoice-decision input[type=text]').setValue('TEST')
    if (upload) await drop()
    expect(wrapper.get('.iv-submit').attributes('disabled')).toBeDefined()
    await submit()
    expect(invoicesAPI.decide).not.toHaveBeenCalled()
    expect(invoicesAPI.uploadAttachments).not.toHaveBeenCalled()
    await wrapper.get(checkbox).setValue(true)
    expect(wrapper.get('.iv-submit').attributes('disabled')).toBeUndefined()
    await submit()
    if (upload) {
      expect(invoicesAPI.uploadAttachments).toHaveBeenCalledWith(record, 'TEST', [file], true)
      expect(invoicesAPI.decide).not.toHaveBeenCalled()
    } else {
      expect(invoicesAPI.decide).toHaveBeenCalledWith(pending.id, {
        status: 'issued', number: 'TEST', reason: '', confirmed_terms: true
      })
      expect(invoicesAPI.uploadAttachments).not.toHaveBeenCalled()
    }
  })

  it('rejects without confirmation or a draft upload and hides a disabled time estimate', async () => {
    await open({ ...pending, terms: { ...terms, processing_days: 0 } })
    expect(wrapper.getComponent(InvoiceTermsSummary).text()).not.toContain('工作日')
    await drop()
    await wrapper.get('.modal-footer .btn-secondary').trigger('click')
    expect(wrapper.find(checkbox).exists()).toBe(false)
    await wrapper.get('textarea').setValue(' reason ')
    await submit()
    expect(invoicesAPI.decide).toHaveBeenCalledWith(pending.id, { status: 'rejected', reason: 'reason', number: '' })
    expect(invoicesAPI.uploadAttachments).not.toHaveBeenCalled()
  })

  it('requires a fresh check after returning from rejection, including for exempt invoices', async () => {
    const exempt = { ...terms, category: 'normal' as const, tax_bps: null, tax_cents: 0, net_cents: pending.amount_cents }
    await open({ ...pending, terms: exempt }, true, 'en')
    expect(wrapper.get('tbody').text()).toContain('Standard · Exempt')
    expect(wrapper.getComponent(InvoiceTermsSummary).text()).toContain('Exempt')
    await wrapper.get('#invoice-decision input[type=text]').setValue('TEST')
    await wrapper.get(checkbox).setValue(true)
    await wrapper.get('.modal-footer .btn-secondary').trigger('click')
    await wrapper.get('.modal-footer .btn-secondary').trigger('click')
    expect(wrapper.get(checkbox).element).toHaveProperty('checked', false)
    await submit()
    expect(invoicesAPI.decide).not.toHaveBeenCalled()
  })

  it.each([false, true])('preserves legacy requests without terms with upload=%s', async upload => {
    const legacy = { ...pending, terms: upload ? null : undefined }
    await open(legacy)
    expect(wrapper.get('tbody').text()).toContain('企业 · 订单明细')
    expect(wrapper.findComponent(InvoiceTermsSummary).exists()).toBe(false)
    expect(wrapper.find(checkbox).exists()).toBe(false)
    await wrapper.get('#invoice-decision input[type=text]').setValue('TEST')
    if (upload) await drop()
    await submit()
    if (upload) expect(invoicesAPI.uploadAttachments).toHaveBeenCalledWith(legacy, 'TEST', [file])
    else expect(invoicesAPI.decide).toHaveBeenCalledWith(legacy.id, { status: 'issued', number: 'TEST', reason: '' })
  })

  it.each([false, true])('keeps only the existing file confirmation when replacing=%s', async replacing => {
    const record = replacing ? issued : { ...issued, attachments: [] }
    await open(record)
    expect(wrapper.find(checkbox).exists()).toBe(false)
    await drop()
    if (replacing) {
      expect(wrapper.get('.iv-file-hint').text()).toContain('确认替换')
      await submit()
      expect(invoicesAPI.uploadAttachments).not.toHaveBeenCalled()
      await wrapper.get(checkbox).setValue(true)
    }
    await submit()
    expect(invoicesAPI.uploadAttachments).toHaveBeenCalledWith(record, 'TEST', [file])
  })
})
