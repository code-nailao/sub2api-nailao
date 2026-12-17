import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { InvoiceRule } from '@/api/invoices'
import InvoiceEstimate from './InvoiceEstimate.vue'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({
  default: { get: request, post: request, put: request, patch: request, delete: request }
}))

const rule: InvoiceRule = {
  id: 'manual', seller: 'tech', item: '项目甲', category: 'special', enabled: true, tax_bps: 625
}
const feeRule: InvoiceRule = { ...rule, id: 'fee', item: '项目乙', fee_bps: 250 }
let wrapper: VueWrapper

function render(rules: InvoiceRule[] = [], locale = 'zh') {
  const i18n = createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoiceEstimate, {
    attachTo: document.body,
    props: { rules },
    global: { plugins: [i18n], stubs: { teleport: true } }
  })
}

async function choose(label: string, select = 'source') {
  await wrapper.get('#estimate-' + select).trigger('click')
  const option = wrapper.findAll('[role=option]').find(row => row.text().includes(label))
  expect(option).toBeDefined()
  await option!.trigger('click')
}

const field = (name: string) => wrapper.get<HTMLInputElement>('#estimate-' + name)
const amounts = (side: number) => wrapper.findAll('dl')[side].findAll('dd').map(cell => cell.text())

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  request.mockClear()
})

describe('InvoiceEstimate', () => {
  it('compares the full receipt to the saved minimum without suppressing a smaller estimate', async () => {
    render()
    expect(wrapper.find('.iv-minimum').exists()).toBe(false)
    await wrapper.setProps({ minimum: 10_000 })
    await field('total').setValue('118.49')
    await field('service').setValue('3')
    const hint = wrapper.get('.iv-minimum')
    expect(hint.text()).toContain('每次开票最低 ¥100.00')
    expect(hint.text()).toContain('还差 ¥0.01')
    expect(amounts(0)[2]).toBe('¥99.99')
    expect(amounts(1)[1]).toBe('−¥3.00')
    await choose('线上人民币订单', 'mode')
    await field('received').setValue('100')
    expect(hint.text()).not.toContain('还差')
    await field('received').setValue('1')
    expect(hint.text()).toContain('还差 ¥99.00')
    await field('received').setValue('')
    expect(hint.text()).not.toContain('还差')
    await wrapper.setProps({ minimum: 0 })
    expect(wrapper.find('.iv-minimum').exists()).toBe(false)
    expect(request).not.toHaveBeenCalled()
  })

  it('works without rules, never charges the included tax and only simulates a separately entered fee', async () => {
    const persist = vi.spyOn(Storage.prototype, 'setItem')
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    render()
    expect(wrapper.text()).toContain('不保存、不扣款')
    expect(field('service').element.value).toBe('')
    expect(field('total').attributes('inputmode')).toBe('decimal')
    await field('total').setValue('58.18')
    await field('bonus').setValue('12.89')
    await field('balance').setValue('1.13')
    await field('tax').setValue('6.25')
    expect(amounts(0)).toEqual(['¥42.63', '¥2.66', '¥45.29'])
    expect(amounts(1)).toEqual(['¥1.13', '¥0.00', '¥1.13'])
    await field('service').setValue('2.50')
    expect(amounts(1)).toEqual(['¥1.13', '−¥1.13', '¥0.00'])
    expect(wrapper.text()).not.toContain('余额不足')
    await field('balance').setValue('1.12')
    expect(wrapper.text()).toContain('余额不足')
    expect(amounts(1)[2]).toBe('¥0.01')
    await field('tax').setValue('0')
    expect(wrapper.text()).toContain('零税率')
    expect(amounts(0)).toEqual(['¥45.29', '¥0.00', '¥45.29'])
    expect(amounts(1)).toEqual(['¥1.12', '−¥1.13', '¥0.01'])
    await field('service').setValue('')
    expect(amounts(1)[2]).toBe('¥1.12')
    expect(wrapper.find('form, [type=submit]').exists()).toBe(false)
    expect(request).not.toHaveBeenCalled()
    expect(fetch).not.toHaveBeenCalled()
    expect(persist).not.toHaveBeenCalled()
  })

  it('distinguishes two fees on the same project and tax rate', async () => {
    render([feeRule, { ...feeRule, id: 'another', fee_bps: 325 }])
    await choose('开票费率 3.25%')
    expect(field('service').element.value).toBe('3.25')
    await choose('开票费率 2.5%')
    expect(field('service').element.value).toBe('2.5')
  })

  it('identifies rules by ID, follows updates and restores manual input if a rule disappears', async () => {
    render([rule])
    await field('tax').setValue('1.25')
    await choose('项目甲')
    expect(field('source').text()).toContain('专用发票')
    expect(field('tax').text()).toBe('6.25%')
    await wrapper.setProps({ rules: [{ ...rule, category: 'normal', tax_bps: 0 }] })
    expect(field('tax').text()).toContain('零税率')
    expect(amounts(0)[1]).toBe('¥0.00')
    await wrapper.setProps({ rules: [{ ...rule, category: 'normal', tax_bps: null }] })
    expect(field('tax').text()).toBe('免税')
    expect(amounts(0)[1]).toBe('¥0.00')
    await wrapper.setProps({ rules: [] })
    expect(field('source').text()).toContain('手动输入')
    expect(field('tax').element.value).toBe('1.25')
  })

  it('uses only the active payment basis and keeps the invoice total intact when simulating a fee', async () => {
    render([feeRule])
    expect(field('mode').text()).toContain('到账减赠送')
    await field('total').setValue('1')
    await field('bonus').setValue('2')
    expect(wrapper.text()).toContain('赠送不能超过到账总额')
    await choose('线上人民币订单', 'mode')
    expect(wrapper.find('#estimate-total, #estimate-bonus').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('赠送不能超过到账总额')
    expect(field('received').attributes('inputmode')).toBe('decimal')
    await field('received').setValue('45.29')
    await field('balance').setValue('3')
    await choose('项目乙')
    expect(field('service').element.value).toBe('2.5')
    expect(wrapper.text()).toContain('仅试算')
    expect(amounts(0)).toEqual(['¥42.63', '¥2.66', '¥45.29'])
    expect(amounts(1)).toEqual(['¥3.00', '−¥1.13', '¥1.87'])
    await choose('到账减赠送', 'mode')
    expect(field('total').element.value).toBe('1')
    expect(amounts(0)).toEqual(['—', '—', '—'])
    await field('bonus').setValue('0')
    expect(amounts(1)[1]).toBe('−¥0.03')
    await choose('直接输入实收', 'mode')
    expect(field('received').element.value).toBe('45.29')
    await field('received').setValue('')
    expect(field('received').attributes('aria-invalid')).toBe('true')
    expect(amounts(0)).toEqual(['—', '—', '—'])
    expect(amounts(1)).toEqual(['¥3.00', '—', '—'])
    expect(request).not.toHaveBeenCalled()
  })

  it('can clear a fee just for this estimate and reselect the rule to restore it', async () => {
    render([feeRule, { ...rule, fee_bps: 0 }])
    await choose('项目乙')
    await field('service').setValue('')
    expect(amounts(1)[1]).toBe('¥0.00')
    expect(feeRule.fee_bps).toBe(250)
    await choose('项目乙')
    expect(field('service').element.value).toBe('2.5')
    await choose('项目甲')
    expect(field('service').element.value).toBe('0')
    expect(amounts(1)[1]).toBe('¥0.00')
    await choose('手动输入')
    expect(field('service').element.value).toBe('')
    expect(request).not.toHaveBeenCalled()
  })

  it('discards fee overrides across rules, restores manual input and follows fee updates', async () => {
    const exempt: InvoiceRule = { ...feeRule, id: 'exempt', item: '项目丙', category: 'normal', tax_bps: null }
    render([rule, feeRule, exempt])
    await field('service').setValue('1.25')
    await choose('项目乙')
    await field('service').setValue('5')
    await choose('项目丙')
    expect(field('service').element.value).toBe('2.5')
    expect(amounts(0)[1]).toBe('¥0.00')
    expect(amounts(1)[1]).toBe('−¥6.25')
    await field('service').setValue('2.345')
    expect(field('service').attributes('aria-invalid')).toBe('true')
    await choose('项目甲')
    expect(field('service').element.value).toBe('0')
    expect(amounts(1)[1]).toBe('¥0.00')
    await choose('项目乙')
    await field('service').setValue('3')
    await wrapper.setProps({ rules: [{ ...feeRule, fee_bps: 1 }] })
    expect(field('service').element.value).toBe('0.01')
    await wrapper.setProps({ rules: [{ ...feeRule, enabled: false }] })
    expect(field('source').text()).toBe('手动输入')
    expect(field('service').element.value).toBe('1.25')
  })

  it('flags invalid inputs without reusing stale results or treating missing tax as exempt', async () => {
    render()
    await field('tax').setValue('')
    expect(field('tax').attributes('aria-invalid')).toBe('true')
    expect(amounts(0)[1]).toBe('—')
    await choose('免税')
    expect(amounts(0)[1]).toBe('¥0.00')
    await field('service').setValue('1.234')
    expect(amounts(1)[1]).toBe('—')
    expect(amounts(1)[2]).toBe('—')
    await field('total').setValue('1.11')
    await field('bonus').setValue('1.12')
    expect(wrapper.text()).toContain('赠送不能超过到账总额')
    expect(amounts(0)).toEqual(['—', '—', '—'])
  })

  it('offers distinct zero and exempt modes and calculation help in English', async () => {
    render([], 'en')
    await choose('online CNY', 'mode')
    expect(wrapper.text()).toContain('Total received in CNY')
    await choose('Zero-rated')
    expect(field('tax').text()).toContain('0%')
    await choose('Exempt')
    expect(field('tax').text()).toBe('Exempt')
    await field('service').setValue('3')
    await wrapper.get('.estimate-toolbar button').trigger('click')
    expect(field('mode').text()).toContain('Credit less bonus')
    expect(field('service').element.value).toBe('')
    expect(field('source').text()).toBe('Enter manually')
    await wrapper.get('.estimate-toolbar button:last-child').trigger('click')
    expect(wrapper.get('[role=dialog]').text()).toContain('does not affect the balance')
    expect(wrapper.get('[role=dialog]').text()).toContain('invoice total unchanged')
  })
})
