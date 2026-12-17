import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import InvoiceSettings from './InvoiceSettings.vue'
import InvoiceEstimate from './estimate/InvoiceEstimate.vue'
import { serviceInvoiceDraft } from './policy/rules'

const policy = vi.hoisted(() => vi.fn())
vi.mock('@/api/invoices', () => ({ invoicesAPI: { policy } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({
  default: { template: '<main style="padding-bottom: 24px"><slot /></main>' }
}))

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('keeps the visible tab position and both drafts without reloading settings', async () => {
  const path = '/admin/orders/invoices/settings'
  const router = createRouter({
    history: createMemoryHistory(), routes: [{ path, component: InvoiceSettings }, { path: '/admin/orders/invoices', component: {} }]
  })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })
  const [enabled, other] = serviceInvoiceDraft()
  policy.mockResolvedValue({ revision: 'initial', processing_days: 0, minimum_amount_cents: 1401,
    rules: [enabled, { ...other, enabled: false }] })
  const wrapper = mount(InvoiceSettings, { global: { plugins: [router, i18n], stubs: { teleport: true } } })
  try {
    await flushPromises()
    const root = wrapper.get<HTMLElement>('.invoice-workspace').element
    const tabs = wrapper.findAll('nav a')
    const days = wrapper.get<HTMLInputElement>('#invoice-days')
    const minimum = wrapper.get<HTMLInputElement>('#invoice-minimum')
    await days.setValue('4')
    await minimum.setValue('0')
    vi.stubGlobal('scrollY', 16)
    vi.spyOn(root, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 72, 900, 1200))
    await tabs[1].trigger('click')
    await flushPromises()
    expect(root.style.minHeight).toBe('calc(100dvh - 96px)')
    const amount = wrapper.get<HTMLInputElement>('#estimate-total')
    await amount.setValue('32.50')
    const estimate = wrapper.getComponent(InvoiceEstimate)
    expect(estimate.props('rules')).toEqual([enabled])
    expect(estimate.props('minimum')).toBe(1401)
    expect(estimate.get('.iv-minimum').text()).toContain('还差 ¥0.01')
    vi.stubGlobal('scrollY', 0)
    await tabs[0].trigger('click')
    await flushPromises()
    expect(root.style.minHeight).toBe('')
    expect(days.element.value).toBe('4')
    expect(minimum.element.value).toBe('0')
    await tabs[1].trigger('click')
    await flushPromises()
    expect(amount.element.value).toBe('32.50')
    expect(policy).toHaveBeenCalledOnce()
  } finally {
    wrapper.unmount()
  }
})
