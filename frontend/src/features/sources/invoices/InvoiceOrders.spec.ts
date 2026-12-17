import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { invoicesAPI, type InvoiceOrderPage, type Order, type Page } from '@/api/invoices'
import SearchInput from '@/components/common/SearchInput.vue'
import Select from '@/components/common/Select.vue'
import InvoiceOrders from './InvoiceOrders.vue'
import InvoicePreview from './InvoicePreview.vue'
import { money } from './useInvoicePage'

vi.mock('@/api/invoices', () => ({ invoicesAPI: { orders: vi.fn(), policy: vi.fn(), preview: vi.fn() } }))
const showError = vi.hoisted(() => vi.fn())
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError }) }))
vi.mock('./InvoicePreview.vue', () => ({
  default: { name: 'InvoicePreview', props: ['orders', 'sum', 'show'], template: '<div />' }
}))

const legacy: Order = {
  id: 1, order_no: 'SAMPLE-A', paid_cents: 731, bonus: 0, currency: 'CNY',
  eligible: true, reason: '', created_at: new Date(0).toISOString()
}
const partial: Order = {
  ...legacy, id: -1, order_no: 'SAMPLE-B', bonus: 1.23,
  issued_cents: 211, pending_cents: 107, remaining_cents: 413
}
const list = vi.mocked(invoicesAPI.orders)
let wrapper: VueWrapper

async function render(items: Order[], total = items.length, locale = 'zh') {
  list.mockResolvedValue({ items, total })
  const i18n = createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoiceOrders, { global: { plugins: [i18n], stubs: { Pagination: true } } })
  await flushPromises()
}

afterEach(() => {
  wrapper.unmount()
  vi.useRealTimers()
  vi.resetAllMocks()
})

describe('Invoice order selection', () => {
  it('uses the page minimum and remaining cents across orders, without fetching a quote or policy', async () => {
    list.mockResolvedValueOnce({ items: [partial, legacy], total: 2, minimum_amount_cents: 1144 })
    await render([partial, legacy])
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const hint = wrapper.get('.iv-minimum')
    const button = wrapper.get<HTMLButtonElement>('.iv-sum button')
    expect(button.text()).toBe('申请开票')
    expect(hint.text()).toContain(money(1144))
    expect(hint.text()).toContain('合并')
    expect(hint.text()).not.toContain('还差')
    await wrapper.get('tbody tr').trigger('click')
    await vi.advanceTimersByTimeAsync(1000)
    expect(button.element.disabled).toBe(true)
    expect(hint.text()).toContain('还差 ' + money(731))
    await wrapper.findAll('tbody tr')[1].trigger('click')
    expect(wrapper.get('.iv-minimum').element).toBe(hint.element)
    expect(hint.text()).not.toContain('还差')
    expect(button.element.disabled).toBe(false)
    expect(invoicesAPI.preview).not.toHaveBeenCalled()
    expect(invoicesAPI.policy).not.toHaveBeenCalled()
    expect(list).toHaveBeenCalledOnce()
  })

  it('commits the minimum only with the latest page, including disabled and legacy responses', async () => {
    list.mockResolvedValueOnce({ items: [partial], total: 1, minimum_amount_cents: 414 })
    await render([partial], 1, 'en')
    await wrapper.get('tbody tr').trigger('click')
    const button = wrapper.get<HTMLButtonElement>('.iv-sum button')
    expect(wrapper.get('.iv-minimum').text()).toContain('Short by ' + money(1))
    let release!: (page: InvoiceOrderPage) => void
    list.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    const search = wrapper.getComponent(SearchInput)
    search.vm.$emit('search', 'stale')
    await flushPromises()
    expect(wrapper.get('.iv-minimum').text()).toContain(money(414))
    list.mockResolvedValueOnce({ items: [partial], total: 1, minimum_amount_cents: 413 })
    search.vm.$emit('search', 'current')
    await flushPromises()
    release({ items: [legacy], total: 1, minimum_amount_cents: 500 })
    await flushPromises()
    expect(wrapper.get('.iv-minimum').text()).toContain('Minimum per invoice ' + money(413))
    expect(button.element.disabled).toBe(false)
    list.mockResolvedValueOnce({ items: [partial], total: 1, minimum_amount_cents: 0 })
    search.vm.$emit('search', 'disabled')
    await flushPromises()
    expect(wrapper.find('.iv-minimum').exists()).toBe(false)
    expect(button.element.disabled).toBe(false)
    search.vm.$emit('search', 'legacy')
    await flushPromises()
    expect(wrapper.find('.iv-minimum').exists()).toBe(false)
    expect(button.element.disabled).toBe(false)
  })

  it('shows the breakdown and previews the available total without changing the original orders', async () => {
    await render([partial, legacy])
    expect(wrapper.findAll('th.iv-right').map(cell => cell.text())).toEqual(['实收本金', '已开票', '待审核', '剩余可开票'])
    const first = wrapper.get('tbody tr')
    expect(first.findAll('.iv-value').map(cell => cell.text())).toEqual([731, 211, 107, 413].map(n => money(n)))
    expect(first.get('.iv-paid small').text()).toContain('1.23')
    expect(first.get('.iv-state').text()).toBe('部分已用')
    await first.trigger('click')
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(413))
    await wrapper.get('.iv-selection input').setValue(true)
    expect(wrapper.get('.iv-sum span').text()).toBe('所选可开票总额')
    await wrapper.get('.iv-sum button').trigger('click')
    const preview = wrapper.getComponent(InvoicePreview)
    expect(preview.props()).toMatchObject({ show: true, orders: [partial, legacy], sum: money(1144) })
    preview.vm.$emit('submitted')
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.iv-sum button').element).toHaveProperty('disabled', true)
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(0))
  })

  it('blocks zero and ineligible orders for row and page selection, keeping currencies separate', async () => {
    const empty = { ...legacy, currency: 'USD', remaining_cents: 0 }
    const refund: Order = { ...partial, id: 2, order_no: 'SAMPLE-C', eligible: false, reason: 'refund' }
    const other = { ...legacy, id: 3, order_no: 'SAMPLE-D', currency: 'USD' }
    await render([empty, refund, partial, other])
    const [zero, blocked, eligible, mismatch] = wrapper.findAll('tbody tr')
    expect(zero.get('.iv-state').text()).toBe('无剩余额度')
    expect(blocked.get('.iv-state').text()).toBe('涉及退款')
    expect(blocked.get('.iv-remaining .iv-value').text()).toBe(money(0))
    for (const row of [zero, blocked]) {
      expect(row.get('input').element).toHaveProperty('disabled', true)
      await row.trigger('click')
    }
    expect(wrapper.findAll('.iv-selected')).toHaveLength(0)
    await wrapper.get('.iv-selection input').setValue(true)
    expect(eligible.get('input').element).toHaveProperty('checked', true)
    expect(mismatch.get('input').element).toHaveProperty('disabled', true)
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(413))
    await wrapper.get('.iv-selection input').setValue(false)
    expect(mismatch.get('input').element).toHaveProperty('disabled', false)
  })

  it('keeps selections across pages and updates or removes orders returned by a later query', async () => {
    await render([partial], 21)
    await wrapper.get('tbody input').setValue(true)
    list.mockResolvedValueOnce({ items: [legacy], total: 21 })
    wrapper.getComponent({ name: 'Pagination' }).vm.$emit('update:page', 2)
    await flushPromises()
    await wrapper.get('.iv-selection input').setValue(true)
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(1144))
    const row = wrapper.get('tbody tr').element
    let finish!: (page: Page<Order>) => void
    list.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    wrapper.getComponent(SearchInput).vm.$emit('search', ' SAMPLE-B ')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, q: 'SAMPLE-B', eligible: true })
    expect(wrapper.get('tbody tr').element).toBe(row)
    for (const selector of ['.iv-selection input', 'tbody input', '.iv-sum button']) {
      expect(wrapper.get(selector).element).toHaveProperty('disabled', true)
    }
    await wrapper.get('tbody tr').trigger('click')
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(1144))
    finish({ items: [{ ...partial, pending_cents: 519, remaining_cents: 1 }], total: 1 })
    await flushPromises()
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(732))
    list.mockResolvedValueOnce({ items: [{ ...partial, pending_cents: 520, remaining_cents: 0 }], total: 1 })
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'all')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, q: 'SAMPLE-B' })
    expect(wrapper.getComponent(InvoicePreview).props('orders')).toEqual([legacy])
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(legacy.paid_cents))
  })

  it('restores the mixed checkbox if a page selection exceeds the combined order limit', async () => {
    const items = Array.from({ length: 101 }, (_, i) => ({ ...legacy, id: i + 1, order_no: `SAMPLE-${i}` }))
    await render(items)
    await wrapper.get('tbody tr').trigger('click')
    const all = wrapper.get<HTMLInputElement>('.iv-selection input')
    all.element.indeterminate = false
    await all.setValue(true)
    expect(showError).toHaveBeenCalledOnce()
    expect(all.element.checked).toBe(false)
    expect(all.element.indeterminate).toBe(true)
    expect(wrapper.get('.iv-sum strong').text()).toBe(money(legacy.paid_cents))
  })

  it('keeps full amount titles and localizes the selection and status in English', async () => {
    const large = { ...partial, paid_cents: 9876543210123, remaining_cents: 9876543209805 }
    await render([large], 1, 'en')
    await wrapper.get('tbody tr').trigger('click')
    expect(wrapper.get('.iv-sum span').text()).toBe('Available total')
    expect(wrapper.get('.iv-state').text()).toBe('Partially used')
    for (const selector of ['.iv-sum strong', '.iv-remaining .iv-value']) {
      expect(wrapper.get(selector).text()).toBe(money(large.remaining_cents))
      expect(wrapper.get(selector).attributes('title')).toBe(money(large.remaining_cents))
    }
  })

  it('preserves both decimal places at the safe integer limit and across a carry in the total', async () => {
    const large = { ...legacy, paid_cents: Number.MAX_SAFE_INTEGER, remaining_cents: Number.MAX_SAFE_INTEGER }
    await render([large, partial])
    await wrapper.get('tbody tr').trigger('click')
    expect(wrapper.get('.iv-remaining .iv-value').text()).toMatch(/90,071,992,547,409\.91$/)
    expect(wrapper.get('.iv-sum strong').text()).toMatch(/90,071,992,547,409\.91$/)
    await wrapper.get('.iv-selection input').setValue(true)
    expect(wrapper.get('.iv-sum strong').text()).toMatch(/90,071,992,547,414\.04$/)
  })
})
