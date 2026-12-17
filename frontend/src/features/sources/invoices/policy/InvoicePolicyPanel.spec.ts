import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { InvoicePolicy, InvoiceRule } from '@/api/invoices'
import Select from '@/components/common/Select.vue'
import InvoicePolicyPanel from './InvoicePolicyPanel.vue'
import { parseRateBps, validPolicy } from './rules'

const api = vi.hoisted(() => ({ policy: vi.fn(), savePolicy: vi.fn() }))
vi.mock('@/api/invoices', () => ({ invoicesAPI: api }))

const normal: InvoiceRule = {
  id: 'Rule_a-1', seller: 'default', item: '测试项目', category: 'normal', tax_bps: 600, enabled: true
}
const initial: InvoicePolicy = { revision: 'initial', processing_days: 0, rules: [] }
const saved: InvoicePolicy = { revision: 'r1', processing_days: 3, rules: [normal] }
const unknownSeller = 'UNRECOGNIZED_ISSUER_TEXT'
const unsupported = {
  ...saved, rules: [normal, { ...normal, id: 'legacy', seller: unknownSeller, enabled: false }]
}
const add = 'header button'
const save = 'footer .btn-primary'
const reload = 'footer .btn-ghost'
const confirm = '[role=dialog] .modal-footer button:last-child'
const cancel = '[role=dialog] .modal-footer button:first-child'
const days = '#invoice-days'
const minimum = '#invoice-minimum'
const fee = '#invoice-rule-fee'
let wrapper: VueWrapper

beforeEach(() => {
  vi.resetAllMocks()
  api.policy.mockResolvedValue(saved)
  api.savePolicy.mockImplementation(async (value: InvoicePolicy) => ({ ...value, revision: 'r2' }))
})

afterEach(() => {
  wrapper.unmount()
  document.body.replaceChildren()
})

async function render(locale = 'zh') {
  const i18n = createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoicePolicyPanel, {
    attachTo: document.body,
    global: { plugins: [i18n], stubs: { teleport: true } }
  })
  await flushPromises()
}

const click = (selector: string) => wrapper.get(selector).trigger('click')
const disabled = (selector: string) => wrapper.get(selector).attributes('disabled') !== undefined
const value = (selector: string) => (wrapper.get(selector).element as HTMLInputElement).value
const apply = () => wrapper.get('#invoice-rule').trigger('submit')

async function choose(field: 'seller' | 'category' | 'rate', label: string) {
  await click('#invoice-rule-' + field)
  const option = wrapper.findAll('[role=option]').find(item => item.text() === label)
  expect(option?.attributes('aria-disabled')).toBe('false')
  await option!.trigger('click')
}

describe('Invoice policy drafts', () => {
  it('loads the per-invoice minimum in yuan and only saves cent changes, including zero', async () => {
    const policy = { ...saved, minimum_amount_cents: 10_000 }
    api.policy.mockResolvedValueOnce(policy)
    await render()
    expect(wrapper.get(minimum).attributes('inputmode')).toBe('decimal')
    expect(value(minimum)).toBe('100.00')
    expect(wrapper.text()).toContain('设为 0 关闭下限')
    await wrapper.get(minimum).setValue('100')
    expect(disabled(save)).toBe(true)
    for (const raw of ['', '-1', '1.234', '1e2', '1,000', '1000000000']) {
      await wrapper.get(minimum).setValue(raw)
      expect(wrapper.get(minimum).attributes('aria-invalid')).toBe('true')
      expect(wrapper.get('[role=alert]').text()).toContain('最多两位小数')
      expect(disabled(save)).toBe(true)
    }
    expect(api.savePolicy).not.toHaveBeenCalled()
    let revision = policy.revision
    for (const [raw, cents] of [['999999999.99', 99_999_999_999], ['0.29', 29], ['0', 0]] as const) {
      await wrapper.get(minimum).setValue(raw)
      expect(wrapper.get('footer [role=status]').text()).toContain('未保存')
      expect(disabled(save)).toBe(false)
      await click(save)
      await flushPromises()
      expect(api.savePolicy).toHaveBeenLastCalledWith({ ...policy, revision, minimum_amount_cents: cents })
      revision = 'r2'
      expect(value(minimum)).toBe((cents / 100).toFixed(2))
      expect(disabled(save)).toBe(true)
    }
  })

  it('preserves the draft on a missing save result and replaces it only after a confirmed reload', async () => {
    const policy = { ...initial, minimum_amount_cents: 0 }
    api.policy.mockResolvedValueOnce(policy).mockResolvedValueOnce({ ...saved, minimum_amount_cents: 1 })
    api.savePolicy.mockResolvedValueOnce(saved)
    await render('en')
    expect(value(minimum)).toBe('0.00')
    await wrapper.get(minimum).setValue('4.51')
    await click(save)
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('Save unconfirmed')
    expect(wrapper.emitted('loaded')).toEqual([[policy]])
    expect(value(minimum)).toBe('4.51')
    await click(reload)
    await click(confirm)
    await flushPromises()
    expect(value(minimum)).toBe('0.01')
    expect(disabled(save)).toBe(true)
  })

  it('omits the minimum on legacy servers and locks a stale draft on invalid configuration', async () => {
    await render()
    expect(wrapper.find(minimum).exists()).toBe(false)
    await wrapper.get(days).setValue('4')
    await click(save)
    await flushPromises()
    expect(api.savePolicy.mock.calls[0][0]).not.toHaveProperty('minimum_amount_cents')
    await wrapper.get(days).setValue('5')
    api.policy.mockResolvedValueOnce({ ...saved, minimum_amount_cents: null })
    await click(reload)
    await click(confirm)
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('最低开票金额无效')
    expect(disabled(save)).toBe(true)
    expect(value(days)).toBe('5')
    for (const invalid of [null, '0', -1, 0.01, 100_000_000_000, NaN]) {
      expect(validPolicy({ ...saved, minimum_amount_cents: invalid } as InvoicePolicy)).toBe(false)
    }
  })

  it('prepares the service schedule as an editable draft only on a blank site', async () => {
    api.policy.mockResolvedValueOnce(initial)
    await render()
    await click('[data-service-draft]')
    expect(api.savePolicy).not.toHaveBeenCalled()
    expect(wrapper.findAll('tbody tr')).toHaveLength(15)
    expect(wrapper.find('[data-service-draft]').exists()).toBe(false)
    expect(value(days)).toBe('3')
    await click(save)
    await flushPromises()
    expect(api.savePolicy).toHaveBeenCalledOnce()
    const policy: InvoicePolicy = api.savePolicy.mock.calls[0][0]
    expect(validPolicy(policy)).toBe(true)
    expect(policy.rules[0]).toMatchObject({ item: '技术服务费', category: 'normal', fee_bps: 500 })
    expect(policy.rules.filter(rule => rule.category === 'normal').every(rule => rule.fee_bps === 500)).toBe(true)
    expect(policy.rules.slice(1, 3).map(rule => [rule.fee_bps, rule.tax_bps])).toEqual([[600, 300], [900, 300]])
  })

  it('only enables editing and publishes a snapshot after a complete read', async () => {
    api.policy.mockRejectedValueOnce(new Error()).mockResolvedValueOnce({ revision: 'r1', rules: [] })
    await render()
    expect(wrapper.get('[role=alert]').text()).toContain('加载失败')
    await click('button')
    await flushPromises()
    expect(wrapper.find(days).exists()).toBe(false)
    expect(wrapper.emitted('loaded')).toBeUndefined()
    await click('button')
    await flushPromises()
    expect(wrapper.emitted('loaded')).toEqual([[saved]])
    expect(disabled(save)).toBe(true)
    expect(api.savePolicy).not.toHaveBeenCalled()
  })

  it('rejects the entire policy without revealing an unknown issuer even on a disabled rule', async () => {
    api.policy.mockResolvedValueOnce(unsupported)
    await render()
    expect(wrapper.get('[role=alert]').text()).toContain('无法识别的开票主体类型')
    expect(wrapper.html()).not.toContain(unknownSeller)
    expect(wrapper.find('tbody').exists()).toBe(false)
    expect(wrapper.find(save).exists()).toBe(false)
    expect(wrapper.emitted('loaded')).toBeUndefined()
    expect(api.savePolicy).not.toHaveBeenCalled()
  })

  it.each(['reload', 'save'])('locks an existing draft on an unknown issuer in a %s response', async action => {
    await render('en')
    await wrapper.get(days).setValue('4')
    if (action === 'reload') {
      api.policy.mockResolvedValueOnce(unsupported)
      await click(reload)
      await click(confirm)
    } else {
      api.savePolicy.mockResolvedValueOnce(unsupported)
      await click(save)
    }
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('Unrecognized issuer type')
    expect(wrapper.html()).not.toContain(unknownSeller)
    expect(wrapper.emitted('loaded')).toEqual([[saved]])
    expect(value(days)).toBe('4')
    expect(disabled(save)).toBe(true)
    await click(save)
    expect(api.savePolicy).toHaveBeenCalledTimes(action === 'reload' ? 0 : 1)
    await click(reload)
    await click(confirm)
    await flushPromises()
    expect(value(days)).toBe('3')
    await wrapper.get(days).setValue('5')
    expect(disabled(save)).toBe(false)
  })

  it('requires a fixed issuer type and an explicit rate, then saves the entire initial draft once', async () => {
    api.policy.mockResolvedValueOnce(initial)
    await render()
    expect(wrapper.text()).toContain('默认开具普通发票')
    await click(add)
    expect(value(fee)).toBe('0')
    expect(wrapper.get('#invoice-rule-fee-zero').text()).toContain('0% 不收费')
    const hint = wrapper.get('#invoice-rule-fee-hint').text()
    expect(hint).toContain('本次开票金额 × 扣费率')
    expect(hint).toContain('从账户余额扣费，开票金额不变')
    expect(hint).toContain('驳回后，费用全额退回余额')
    expect(wrapper.get('[role=dialog]').text()).toContain('实际交易')
    expect(wrapper.get('.input-hint').text()).toContain('对用户可见。请只填写真实服务名称')
    expect(wrapper.find('select').exists()).toBe(false)
    expect(wrapper.get('#invoice-rule-seller').attributes('aria-haspopup')).toBe('listbox')
    await wrapper.get('#invoice-rule-item').setValue('项'.repeat(61))
    await apply()
    expect(wrapper.get('#invoice-rule-seller-error').text()).toBe('请选择开票主体类型')
    expect(wrapper.get('#invoice-rule-seller').attributes('aria-describedby')).toBe('invoice-rule-seller-error')
    expect(wrapper.get('[role=dialog]').text()).toContain('60')
    expect(wrapper.get('#invoice-rule-rate-error').text()).toContain('请选择税率')
    await click('#invoice-rule-seller')
    expect(wrapper.find('[role=listbox] input').exists()).toBe(false)
    const options = wrapper.findAll('[role=option]')
    expect(options.map(option => option.text())).toEqual(['普通开票主体', '科技开票主体'])
    await options[1].trigger('click')
    await wrapper.get('#invoice-rule-item').setValue(' ' + normal.item + ' ')
    await choose('rate', '自定义')
    await wrapper.get('#invoice-rule-custom').setValue('1.234')
    await apply()
    expect(wrapper.get('[role=alert]').text()).toContain('两位小数')
    await wrapper.get('#invoice-rule-custom').setValue('0.29')
    await click(confirm)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('tbody .seller').text()).toBe('科技开票主体')
    const labels = wrapper.findAll('tbody [aria-label]').map(control => control.attributes('aria-label'))
    expect(labels).toEqual(['启用', '编辑规则', '复制规则', '删除规则'].map(action =>
      [action, '科技开票主体', normal.item, '普通发票'].join(' · ')))
    expect(wrapper.get('tbody').text()).toContain('0.29%')
    await wrapper.get(days).setValue('90')
    expect(wrapper.emitted('loaded')).toEqual([[initial]])
    expect(api.savePolicy).not.toHaveBeenCalled()
    await click(save)
    await flushPromises()
    const draft = {
      revision: 'initial', processing_days: 90,
      rules: [{ ...normal, seller: 'tech', id: expect.stringMatching(/^[A-Za-z0-9_-]{1,64}$/), tax_bps: 29, fee_bps: 0 }]
    }
    expect(api.savePolicy).toHaveBeenCalledOnce()
    expect(api.savePolicy).toHaveBeenCalledWith(draft)
    expect(wrapper.emitted('loaded')).toEqual([[initial], [{ ...draft, revision: 'r2' }]])
    expect(disabled(save)).toBe(true)
    await click('button[title="编辑规则"]')
    expect(wrapper.get('#invoice-rule-seller').text()).toBe('科技开票主体')
    expect(value('#invoice-rule-custom')).toBe('0.29')
    await wrapper.get('#invoice-rule-item').setValue('修改')
    await wrapper.get(fee).setValue('5')
    await click(cancel)
    expect(wrapper.get('tbody').text()).toContain(normal.item)
    expect(wrapper.get('tbody .fee').text()).toContain('不收费')
    expect(disabled(save)).toBe(true)
  })

  it('keeps legacy rules free and validates the fee independently of the tax rate', async () => {
    await render()
    expect(wrapper.get('thead').text()).toContain('扣费率')
    expect(wrapper.get('tbody .fee').text()).toContain('不收费')
    await click('button[title="编辑规则"]')
    expect(value(fee)).toBe('0')
    await apply()
    expect(disabled(save)).toBe(true)

    await click('button[title="编辑规则"]')
    for (const input of ['', '-1', '0.001', '1e1', '100.01']) {
      await wrapper.get(fee).setValue(input)
      await apply()
      expect(wrapper.get(fee).attributes('aria-invalid')).toBe('true')
      expect(wrapper.get(fee).attributes('aria-describedby')).toBe('invoice-rule-fee-error')
      expect(wrapper.get('#invoice-rule-fee-error').text()).toContain('两位小数')
      expect(disabled(save)).toBe(true)
    }
    await wrapper.get(fee).setValue('0.29')
    expect(wrapper.find('#invoice-rule-fee-error').exists()).toBe(false)
    await apply()
    expect(wrapper.get('tbody .fee').text()).toContain('0.29%')
    expect(wrapper.get('tbody .rate').text()).toContain('6%')
    expect(api.savePolicy).not.toHaveBeenCalled()
    await click(save)
    await flushPromises()
    const paid = { ...saved, rules: [{ ...normal, fee_bps: 29 }] }
    expect(api.savePolicy).toHaveBeenCalledWith(paid)
    expect(wrapper.emitted('loaded')).toEqual([[saved], [{ ...paid, revision: 'r2' }]])

    await click('button[title="编辑规则"]')
    expect(value(fee)).toBe('0.29')
    await wrapper.get(fee).setValue('0')
    await apply()
    expect(wrapper.get('tbody .fee').text()).toContain('不收费')
    await click(save)
    await flushPromises()
    expect(api.savePolicy).toHaveBeenLastCalledWith({ ...saved, revision: 'r2', rules: [{ ...normal, fee_bps: 0 }] })
  })

  it('rejects invalid fee data on load and prevents overwriting it with a previous draft', async () => {
    const invalid = { ...saved, rules: [{ ...normal, tax_bps: null, fee_bps: 1.5 }] }
    api.policy.mockResolvedValueOnce(invalid)
    await render()
    expect(wrapper.get('[role=alert]').text()).toContain('扣费率无效')
    expect(wrapper.emitted('loaded')).toBeUndefined()
    await click('button')
    await flushPromises()
    await wrapper.get(days).setValue('4')
    api.savePolicy.mockResolvedValueOnce(invalid)
    await click(save)
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('扣费率无效')
    expect(wrapper.emitted('loaded')).toEqual([[saved]])
    expect(value(days)).toBe('4')
    expect(disabled(save)).toBe(true)
    await click(save)
    expect(api.savePolicy).toHaveBeenCalledOnce()
  })

  it('does not echo or apply an unrecognized value passed to the issuer selector', async () => {
    await render()
    await click('button[title="编辑规则"]')
    const seller = wrapper.findAllComponents(Select).find(field => field.props('id') === 'invoice-rule-seller')
    seller!.vm.$emit('update:modelValue', unknownSeller)
    await apply()
    expect(wrapper.get('#invoice-rule-seller-error').text()).toBe('请选择开票主体类型')
    expect(wrapper.html()).not.toContain(unknownSeller)
    expect(disabled(save)).toBe(true)
    expect(api.savePolicy).not.toHaveBeenCalled()
  })

  it('allows a copy for a different issuer and localizes the selector, table and confirmation', async () => {
    const source = { ...normal, tax_bps: null, fee_bps: 10000 }
    api.policy.mockResolvedValueOnce({ ...saved, rules: [source] })
    await render('en')
    expect(wrapper.get('tbody .seller').text()).toBe('Standard issuer')
    expect(wrapper.get('thead').text()).toContain('Fee rate')
    expect(wrapper.get('tbody .fee').text()).toContain('100%')
    await click('button[title="Copy rule"]')
    expect(wrapper.get('#invoice-rule-fee-hint').text()).toContain('requested amount × fee rate')
    expect(value(fee)).toBe('100')
    expect(wrapper.get('.input-hint').text()).toContain('Users can see this item')
    expect(wrapper.get('#invoice-rule-seller').text()).toBe('Standard issuer')
    await choose('seller', 'Technology issuer')
    expect(wrapper.get('#invoice-rule-seller').attributes('aria-label')).toContain('Technology issuer')
    await apply()
    const copy = wrapper.findAll('tbody tr')[1]
    expect(copy.get('.seller').text()).toBe('Technology issuer')
    expect(copy.get('.rate').text()).toContain('Exempt')
    expect(copy.get('.fee').text()).toContain('100%')
    await copy.get('button[title="Delete rule"]').trigger('click')
    expect(wrapper.get('[role=dialog]').text()).toContain('Technology issuer · 测试项目 · Standard')
    await click(cancel)
    await click(add)
    expect(value(fee)).toBe('0')
    await click(cancel)
    await click(save)
    await flushPromises()
    expect(api.savePolicy).toHaveBeenCalledWith({
      ...saved, rules: [source, { ...source, id: expect.any(String), seller: 'tech' }]
    })
  })

  it('allows another rate for the same issuer and project and toggles single-rate VAT separately', async () => {
    await render()
    await click('button[title="编辑规则"]')
    await click('#invoice-rule-show-tax')
    await apply()
    await click('button[title="复制规则"]')
    await apply()
    expect(wrapper.get('[role=alert]').text()).toContain('已有相同')
    await wrapper.get(fee).setValue('2.33')
    await click('#invoice-rule-show-tax')
    await apply()
    await click(save)
    await flushPromises()
    const [first, second] = api.savePolicy.mock.calls[0][0].rules
    expect(first).toEqual({ ...normal, show_tax_rate: true })
    expect(second).toEqual({ ...normal, id: expect.any(String), fee_bps: 233 })
    await wrapper.findAll('button[title="删除规则"]')[1].trigger('click')
    expect(wrapper.get('[role=dialog]').text()).toContain('税率 6% · 扣费率 2.33%')
    expect(validPolicy({ ...saved, rules: [first, { ...second, tax_bps: 0, fee_bps: 0 }] })).toBe(true)
  })

  it('requires a distinct combination on copy and a positive rate for special VAT', async () => {
    await render('en')
    await click('button[title="Copy rule"]')
    expect(value(fee)).toBe('0')
    await click('#invoice-rule-enabled')
    await apply()
    expect(wrapper.get('[role=alert]').text()).toContain('already have the same')
    await wrapper.get(fee).setValue('0.01')
    await choose('rate', 'Exempt')
    await choose('category', 'Special VAT')
    await apply()
    expect(wrapper.get('[role=alert]').text()).toContain('above 0%')
    await choose('rate', 'Custom')
    await wrapper.get('#invoice-rule-custom').setValue('0.00')
    await apply()
    expect(wrapper.get('[role=alert]').text()).toContain('above 0%')
    await choose('rate', '13%')
    await apply()
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    await click(save)
    await flushPromises()
    const [first, copy] = api.savePolicy.mock.calls[0][0].rules
    expect(first).toEqual(normal)
    expect(copy).toEqual({ ...normal, id: expect.any(String), tax_bps: 1300, fee_bps: 1, category: 'special', enabled: false })
    expect(copy.id).not.toBe(first.id)
  })

  it('keeps exemption and zero distinct across edits without changing IDs or previous events', async () => {
    await render()
    await click('button[title="编辑规则"]')
    await choose('rate', '免税')
    await apply()
    expect(wrapper.get('tbody').text()).toContain('免税')
    await click(save)
    await flushPromises()
    await click('button[title="编辑规则"]')
    expect(wrapper.get('#invoice-rule-rate').text()).toBe('免税')
    await choose('rate', '0%（零税率）')
    await apply()
    expect(wrapper.get('tbody').text()).toContain('0%')
    await click(save)
    await flushPromises()
    const exempt = { ...saved, rules: [{ ...normal, tax_bps: null }] }
    expect(api.savePolicy).toHaveBeenNthCalledWith(1, exempt)
    expect(api.savePolicy).toHaveBeenNthCalledWith(2, {
      ...saved, revision: 'r2', rules: [{ ...normal, tax_bps: 0 }]
    })
    expect(wrapper.emitted('loaded')?.slice(0, 2)).toEqual([[saved], [{ ...exempt, revision: 'r2' }]])
  })

  it('blocks disabling the only normal rule but allows explicitly clearing all rules', async () => {
    await render()
    await click('tbody [role=switch]')
    expect(wrapper.get('[role=alert]').text()).toContain('至少启用')
    expect(disabled(save)).toBe(true)
    expect(wrapper.emitted('loaded')?.[0][0]).toEqual({ ...saved, rules: [{ ...normal, enabled: true }] })
    await click('button[title="删除规则"]')
    expect(wrapper.get('[role=dialog]').text()).toContain('普通开票主体')
    await click(cancel)
    expect(wrapper.find('tbody').exists()).toBe(true)
    await click('button[title="删除规则"]')
    await click(confirm)
    expect(wrapper.text()).toContain('保存后将恢复默认普通发票')
    expect(api.savePolicy).not.toHaveBeenCalled()
    await click(save)
    expect(api.savePolicy).toHaveBeenCalledWith({ ...saved, rules: [] })
  })

  it('disables only add and copy at the rule limit', async () => {
    const rules = Array.from({ length: 32 }, (_, index) => ({ ...normal, id: 'r' + index, item: '项目' + index }))
    api.policy.mockResolvedValueOnce({ ...saved, rules })
    await render()
    expect(disabled(add)).toBe(true)
    expect(disabled('button[title="复制规则"]')).toBe(true)
    expect(disabled('button[title="编辑规则"]')).toBe(false)
    await click('button[title="删除规则"]')
    await click(confirm)
    expect(disabled(add)).toBe(false)
    expect(disabled('button[title="复制规则"]')).toBe(false)
  })

  it('validates integer days and locks controls until a complete save response is received', async () => {
    let finish!: (policy: InvoicePolicy) => void
    api.savePolicy.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await render()
    for (const invalid of ['', '-1', '1.5', '1e1', '91']) {
      await wrapper.get(days).setValue(invalid)
      expect(disabled(save)).toBe(true)
      expect(wrapper.get('[role=alert]').text()).toContain('整数')
    }
    await wrapper.get(days).setValue('0')
    await click(save)
    for (const control of [save, reload, add, days, 'tbody [role=switch]', 'button[title="编辑规则"]']) {
      expect(disabled(control)).toBe(true)
    }
    await click(save)
    expect(api.savePolicy).toHaveBeenCalledOnce()
    expect(api.savePolicy).toHaveBeenCalledWith({ ...saved, processing_days: 0 })
    const current = { ...saved, processing_days: 0, revision: 'r3' }
    finish(current)
    await flushPromises()
    expect(wrapper.emitted('loaded')).toEqual([[saved], [current]])
    expect(wrapper.text()).toContain('已保存')
    await wrapper.get(days).setValue('1')
    await click(save)
    expect(api.savePolicy).toHaveBeenLastCalledWith({ ...current, processing_days: 1 })
  })

  it('preserves the draft after a failed or incomplete save and never broadcasts it', async () => {
    api.savePolicy.mockRejectedValueOnce({ status: 503 }).mockResolvedValueOnce({ revision: 'r2' })
    await render()
    await wrapper.get(days).setValue('4')
    for (let attempt = 0; attempt < 2; attempt++) {
      await click(save)
      await flushPromises()
      expect(wrapper.get('[role=alert]').text()).toContain('草稿已保留')
      expect(wrapper.emitted('loaded')).toEqual([[saved]])
      expect(value(days)).toBe('4')
      expect(disabled(save)).toBe(false)
    }
    expect(api.savePolicy).toHaveBeenCalledTimes(2)
  })

  it.each([{ status: 409 }, { reason: 'INVOICE_POLICY_CONFLICT' }])('preserves drafts on conflict %j until confirmed reload succeeds', async failure => {
    api.savePolicy.mockRejectedValueOnce(failure)
    await render()
    await wrapper.get(days).setValue('5')
    await click(save)
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('已在别处更新')
    expect(disabled(save)).toBe(true)
    await click(reload)
    await click(cancel)
    expect(api.policy).toHaveBeenCalledOnce()
    api.policy.mockRejectedValueOnce(new Error())
    await click(reload)
    await click(confirm)
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('重新加载失败')
    expect(value(days)).toBe('5')
    expect(disabled(save)).toBe(true)
    expect(wrapper.emitted('loaded')).toEqual([[saved]])
    const latest = { ...saved, revision: 'latest', processing_days: 6 }
    api.policy.mockResolvedValueOnce(latest)
    await click(reload)
    await click(confirm)
    await flushPromises()
    expect(value(days)).toBe('6')
    expect(wrapper.emitted('loaded')).toEqual([[saved], [latest]])
    expect(api.savePolicy).toHaveBeenCalledOnce()
    await wrapper.get(days).setValue('7')
    await click(save)
    expect(api.savePolicy).toHaveBeenLastCalledWith({ ...latest, processing_days: 7 })
  })
})

describe('Invoice policy validation', () => {
  it('parses decimal percentages exactly and rejects excess precision and non-decimal forms', () => {
    expect(['0', '0.01', '0.29', '6.5', '99.99', '100.00'].map(parseRateBps)).toEqual([0, 1, 29, 650, 9999, 10000])
    for (const input of ['', '1.', '-1', '2.123', '100.01', '1e1', '10%', '3,2']) {
      expect(parseRateBps(input)).toBeUndefined()
    }
  })

  it('rejects malformed, duplicate and incomplete rules even when disabled', () => {
    const extra = { ...normal, id: 'extra', item: '项目乙', enabled: false }
    for (const invalid of [
      { id: 'a '.repeat(2) }, { id: 'x'.repeat(65) }, { id: normal.id },
      { seller: unknownSeller }, { seller: 'other' }, { seller: ' tech ' }, { seller: 'Default' },
      { seller: '' }, { seller: undefined }, { seller: null }, { item: 'a\tb' },
      { item: ' ' + normal.item + ' ', fee_bps: 0 }, { show_tax_rate: null }, { show_tax_rate: 'true' },
      { category: 'special', tax_bps: null }, { category: 'special', tax_bps: 0 },
      { tax_bps: 1.5 }, { tax_bps: 10001 }, { tax_bps: -1 },
      { fee_bps: 1.5 }, { fee_bps: 10001 }, { fee_bps: -1 }, { fee_bps: NaN },
      { fee_bps: null, tax_bps: 0 }, { fee_bps: '100', tax_bps: null }
    ]) {
      expect(validPolicy({ ...saved, rules: [normal, { ...extra, ...invalid } as InvoiceRule] })).toBe(false)
    }
  })
})
