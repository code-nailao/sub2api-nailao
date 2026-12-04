import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import RechargeMethodPolicySettings from '../RechargeMethodPolicySettings.vue'
import type { RechargeMethodPolicies } from '@/api/admin/payment'
import en from '@/i18n/locales/en'

const { getPolicies, updatePolicies, showSuccess } = vi.hoisted(() => ({
  getPolicies: vi.fn(), updatePolicies: vi.fn(), showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: {
  getRechargeMethodPolicies: getPolicies,
  updateRechargeMethodPolicies: updatePolicies,
} }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess }) }))

enableAutoUnmount(afterEach)

const existingHiddenPolicy = { fee_mode: 'override', fee_rate: 2, benefit_mode: 'inherit', notice_mode: 'inherit' } as const
const fixture: RechargeMethodPolicies = {
  schema_version: 1,
  revision: 'starting-revision',
  methods: { hidden_method: existingHiddenPolicy },
  visible_methods: {
    usdt_tron: {
      display_name: 'Stablecoin test method', currency: 'CNY', route_sources: ['test_source'],
      fee_rate: 1, fee_source: 'global', benefit_mode: 'bonus', benefit_source: 'global',
      benefit_tiers: [{ min_amount: 20, bonus_percent: 5 }], notice: '', notice_source: 'global',
    },
  },
}

async function openEditor() {
  const wrapper = mount(RechargeMethodPolicySettings, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })],
      stubs: { Teleport: true, Transition: false },
    },
  })
  await flushPromises()
  const row = wrapper.get('[data-testid="recharge-policy-usdt_tron"]')
  await row.get('button').trigger('click')
  return { wrapper, row }
}

describe('recharge method policies', () => {
  beforeEach(() => {
    getPolicies.mockReset().mockResolvedValue({ data: fixture })
    updatePolicies.mockReset()
    showSuccess.mockReset()
  })

  it('saves explicit zero and promotion off without overwriting hidden methods', async () => {
    updatePolicies.mockResolvedValue({ data: {
      ...fixture,
      revision: 'next-revision',
      visible_methods: {
        usdt_tron: { ...fixture.visible_methods.usdt_tron, fee_rate: 0, fee_source: 'method', benefit_mode: 'off', benefit_source: 'method', benefit_tiers: [] },
      },
    } })
    const { wrapper, row } = await openEditor()
    expect(row.text()).toContain('Stablecoin test method')
    expect(row.text()).toContain('test_source')
    expect(row.text()).toContain('1%')
    expect(row.text()).toContain('Use global settings')

    await wrapper.get('#recharge-policy-fee-mode').trigger('click')
    await wrapper.findAll('[role="option"]').find((option) => option.text() === 'Custom')?.trigger('click')
    await wrapper.get('#recharge-policy-fee').setValue('0')
    await wrapper.get('#recharge-policy-benefit').trigger('click')
    await wrapper.findAll('[role="option"]').find((option) => option.text() === 'No promotion')?.trigger('click')
    await wrapper.get('[data-testid="save-recharge-policy"]').trigger('click')
    await flushPromises()

    expect(updatePolicies).toHaveBeenCalledTimes(1)
    expect(updatePolicies).toHaveBeenCalledWith({
      revision: 'starting-revision',
      methods: {
        hidden_method: existingHiddenPolicy,
        usdt_tron: { fee_mode: 'override', fee_rate: 0, benefit_mode: 'off', notice_mode: 'inherit' },
      },
    })
    expect(row.text()).toContain('0%')
    expect(row.text()).toContain('No promotion')
  })

  it('keeps the concurrent revision conflict visible until the administrator reloads', async () => {
    updatePolicies.mockRejectedValue({ status: 409, reason: 'RECHARGE_METHOD_POLICIES_CONFLICT' })
    const { wrapper } = await openEditor()
    await wrapper.get('[data-testid="save-recharge-policy"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toContain('Recharge policies have changed')
    expect(wrapper.find('[data-testid="save-recharge-policy"]').exists()).toBe(false)
    expect(getPolicies).toHaveBeenCalledTimes(1)
    await wrapper.findAll('button').find((button) => button.text() === 'Discard Edit and Refresh')?.trigger('click')
    await flushPromises()
    expect(getPolicies).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })
})
