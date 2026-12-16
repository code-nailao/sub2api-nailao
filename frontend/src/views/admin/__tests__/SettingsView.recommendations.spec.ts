import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { SystemSettings, UpdateSettingsRequest } from '@/api/admin/settings'
import en from '@/i18n/locales/en/admin/settings'
import zh from '@/i18n/locales/zh/admin/settings'
import SettingsView from '../SettingsView.vue'

const { getSettings, updateSettings, getGroups, fetchPublicSettings } = vi.hoisted(() => ({
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
  getGroups: vi.fn(),
  fetchPublicSettings: vi.fn()
}))
vi.mock('@/api', () => ({
  adminAPI: { settings: { getSettings, updateSettings }, groups: { getAll: getGroups } }
}))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn(), fetchPublicSettings })
}))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({}) }))

enableAutoUnmount(afterEach)

const saved = { key_recommended_group_ids: [2], key_recommended_label: 'Starter picks' }
const picker = '[data-test="recommended-group-picker"]'

async function openFeatures(initial: Partial<SystemSettings>, locale = 'zh') {
  let current = initial
  getSettings.mockResolvedValueOnce(current)
  updateSettings.mockImplementation(async (patch: UpdateSettingsRequest) => {
    current = { ...current, ...patch }
    return current
  })
  const wrapper = mount(SettingsView, {
    global: {
      plugins: [createI18n({
        legacy: false, locale, missingWarn: false, fallbackWarn: false,
        messages: { zh: { admin: zh }, en: { admin: en } }
      })],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' }, GeneralTab: true, TotpStepUpDialog: true,
        AffiliateSettings: true, OpenAIFastPolicyUserSelector: true, RouterLink: true,
        Select: true, Icon: true, GroupBadge: true
      }
    }
  })
  await flushPromises()
  await wrapper.get('#settings-tab-features').trigger('click')
  await vi.dynamicImportSettled()
  await flushPromises()
  const card = wrapper.get('[data-test="key-recommended-settings"]')
  const toggle = card.get<HTMLButtonElement>('button[role="switch"]')
  const label = () => card.get<HTMLInputElement>('#key-recommended-label')
  const checks = () => card.findAll<HTMLInputElement>(`${picker} input[type="checkbox"]`)
  async function save() {
    await wrapper.get('form').trigger('submit')
    await flushPromises()
  }
  return { wrapper, card, toggle, label, checks, save }
}

describe('Group recommendations in feature settings', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getGroups.mockResolvedValue([{ id: 1, name: 'First' }, { id: 2, name: 'Second' }])
  })

  it('collapses the editor and saves only the switch, keeping the selection and label', async () => {
    const { card, toggle, label, checks, save } = await openFeatures({ ...saved, key_recommended_enabled: true })
    expect(toggle.element.labels?.[0]?.textContent?.trim()).toBe('启用站长推荐')
    expect(card.get(`#${toggle.attributes('aria-describedby')}`).text()).toContain('保留')
    await toggle.trigger('keydown', { key: 'Enter' })
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(card.find(picker).exists()).toBe(false)
    expect(card.find('#key-recommended-label').exists()).toBe(false)
    await save()
    expect(updateSettings).toHaveBeenCalledWith({ key_recommended_enabled: false })
    expect(fetchPublicSettings).toHaveBeenCalledWith(true)
    await save()
    expect(updateSettings).toHaveBeenCalledTimes(1)

    await toggle.trigger('click')
    expect(checks().map(box => box.element.checked)).toEqual([false, true])
    expect(label().element.value).toBe(saved.key_recommended_label)
    await save()
    expect(updateSettings).toHaveBeenLastCalledWith({ key_recommended_enabled: true })
  })

  it('respects a saved false and waits for activation to load the group list', async () => {
    const { card, toggle, label, checks, save } = await openFeatures({ ...saved, key_recommended_enabled: false }, 'en')
    expect(toggle.element.labels?.[0]?.textContent?.trim()).toBe('Enable group recommendations')
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(card.find(picker).exists()).toBe(false)
    expect(getGroups).not.toHaveBeenCalled()
    await save()
    expect(updateSettings).not.toHaveBeenCalled()
    await toggle.trigger('click')
    await flushPromises()
    expect(checks().map(box => box.element.checked)).toEqual([false, true])
    expect(label().element.value).toBe(saved.key_recommended_label)
  })

  it('defaults legacy settings to on without backfilling the switch or unedited recommendations', async () => {
    const { wrapper, toggle, label, checks, save } = await openFeatures({})
    expect(toggle.attributes('aria-checked')).toBe('true')
    await wrapper.get('#channel-monitor-degraded-seconds').setValue('25')
    await save()
    expect(updateSettings).toHaveBeenCalledWith({ channel_monitor_degraded_threshold_seconds: 25 })

    await checks()[0].setValue(true)
    await label().setValue('Draft')
    await toggle.trigger('click')
    await toggle.trigger('click')
    expect(checks()[0].element.checked).toBe(true)
    expect(label().element.value).toBe('Draft')
    await save()
    expect(updateSettings).toHaveBeenLastCalledWith({ key_recommended_group_ids: [1], key_recommended_label: 'Draft' })
  })
})
