import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { SystemSettings, UpdateSettingsRequest } from '@/api/admin/settings'
import en from '@/i18n/locales/en/admin/settings'
import zh from '@/i18n/locales/zh/admin/settings'
import SettingsView from '../../SettingsView.vue'

const { getSettings, updateSettings, fetchPublicSettings } = vi.hoisted(() => ({
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
  fetchPublicSettings: vi.fn()
}))
vi.mock('@/api', () => ({ adminAPI: { settings: { getSettings, updateSettings } } }))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn(), fetchPublicSettings })
}))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({}) }))

enableAutoUnmount(afterEach)

async function openFeatures(initial: Partial<SystemSettings>, locale = 'zh') {
  let settings = { key_recommended_enabled: false, ...initial }
  getSettings.mockResolvedValueOnce(settings)
  updateSettings.mockImplementation(async (patch: UpdateSettingsRequest) => {
    settings = { ...settings, ...patch }
    return settings
  })
  const wrapper = mount(SettingsView, {
    global: {
      plugins: [createI18n({
        legacy: false, locale, missingWarn: false, fallbackWarn: false,
        messages: { zh: { admin: zh }, en: { admin: en } }
      })],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' }, GeneralTab: true, TotpStepUpDialog: true,
        AffiliateSettings: true, OpenAIFastPolicyUserSelector: true, RouterLink: true, Icon: true,
        teleport: true
      }
    }
  })
  await flushPromises()
  await wrapper.get('#settings-tab-features').trigger('click')
  await vi.dynamicImportSettled()
  await flushPromises()

  function mode(feature: string) {
    const trigger = wrapper.get<HTMLButtonElement>(`#${feature}-mode`)
    const hint = wrapper.get(`#${trigger.attributes('aria-describedby')}`)
    async function choose(label: string) {
      await trigger.trigger('click')
      const option = wrapper.findAll('[role="option"]').find(item => item.text() === label)
      expect(option).toBeDefined()
      await option!.trigger('click')
    }
    return { trigger, hint, choose }
  }
  async function save() {
    await wrapper.get('form').trigger('submit')
    await flushPromises()
  }
  const limit = wrapper.get<HTMLInputElement>('#ticket-daily-limit')
  return { invoice: mode('invoice'), ticket: mode('ticket'), limit, save }
}

describe('Invoice and ticket modes in feature settings', () => {
  beforeEach(() => vi.clearAllMocks())

  it('shows both legacy defaults without backfilling them on a daily limit edit', async () => {
    const { invoice, ticket, limit, save } = await openFeatures({})
    expect(invoice.trigger.text()).toBe('开启')
    expect(ticket.trigger.text()).toBe('开启')
    expect(invoice.trigger.element.labels?.[0]?.textContent).toBe('发票')
    expect(ticket.trigger.element.labels?.[0]?.textContent).toBe('工单')
    expect(invoice.hint.text()).toContain('支付')
    await ticket.choose('暂停受理')
    await ticket.choose('开启')
    await save()
    expect(updateSettings).not.toHaveBeenCalled()
    await limit.setValue('0')
    await save()
    expect(updateSettings).toHaveBeenCalledWith({ ticket_daily_limit: 0 })
  })

  it('saves each mode independently and preserves unlimited tickets and payment settings', async () => {
    const { invoice, ticket, limit, save } = await openFeatures({
      invoice_mode: 'paused', ticket_mode: 'disabled', ticket_daily_limit: 0, payment_enabled: false
    })
    expect(invoice.trigger.text()).toBe('暂停受理')
    expect(invoice.hint.text()).toContain('下载发票')
    expect(ticket.trigger.text()).toBe('关闭')
    expect(ticket.hint.text()).toContain('工单通知')
    await ticket.choose('暂停受理')
    expect(ticket.hint.text()).toContain('回复和添加附件')
    await save()
    expect(updateSettings).toHaveBeenCalledWith({ ticket_mode: 'paused' })
    expect(fetchPublicSettings).toHaveBeenCalledWith(true)
    await invoice.choose('关闭')
    expect(invoice.hint.text()).toContain('管理员')
    await save()
    expect(updateSettings).toHaveBeenLastCalledWith({ invoice_mode: 'disabled' })
    expect(limit.element.value).toBe('0')
    expect(ticket.trigger.text()).toBe('暂停受理')
    await save()
    expect(updateSettings).toHaveBeenCalledTimes(2)
  })

  it('restores both services in English without bypassing daily limit validation', async () => {
    const { invoice, ticket, limit, save } = await openFeatures({
      invoice_mode: 'disabled', ticket_mode: 'paused', ticket_daily_limit: 7
    }, 'en')
    expect(invoice.trigger.attributes('aria-label')).toBe('Invoices Disabled')
    expect(ticket.trigger.attributes('aria-label')).toBe('Support tickets Paused')
    await invoice.choose('Enabled')
    await ticket.choose('Enabled')
    await limit.setValue('101')
    await save()
    expect(updateSettings).not.toHaveBeenCalled()
    await limit.setValue('7')
    await save()
    expect(updateSettings).toHaveBeenCalledWith({ invoice_mode: 'enabled', ticket_mode: 'enabled' })
  })
})
