import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import BalanceForecast from '../BalanceForecast.vue'
import { notificationPath } from '../useNotifications'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ default: api }))
const fixture = {
  enabled: true, threshold_type: 'percentage', threshold: 10, balance: 4, total_recharged: 40,
  rate_10m: 0.2, rate_60m: 0.2, status: 'ready', minutes: 20, tier: 20, as_of: new Date().toISOString()
}
async function render(data: object) {
  api.get.mockResolvedValue({ data })
  const wrapper = mount(BalanceForecast, { global: {
    plugins: [createI18n({ legacy: false, locale: 'zh' })],
    stubs: { Icon: true }
  } })
  await flushPromises()
  return wrapper
}
afterEach(() => vi.resetAllMocks())

describe('personal forecast', () => {
  it('checks thresholds, renders the ETA and never sends a target user', async () => {
    const wrapper = await render(fixture)
    expect(wrapper.text()).toContain('20 分钟')
    await wrapper.get('input[type=number]').setValue(101)
    await wrapper.get('form').trigger('submit')
    expect(api.put).not.toHaveBeenCalled()
    await wrapper.get('select').setValue('fixed')
    await wrapper.get('input[type=checkbox]').setValue(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/notifications/balance-forecast',
      { threshold_type: 'fixed', threshold: 101, enabled: false }, expect.anything())
    wrapper.unmount()
  })
  it.each([['reserved', '有冻结余额，暂停估算'], ['incomplete', '采样不完整'], ['idle', '近期无消耗'], ['insufficient', '样本不足'], ['unavailable', '暂时无法估算'], ['exhausted', '余额已耗尽']])('distinguishes %s', async (status, label) => {
    const wrapper = await render({ ...fixture, minutes: null, tier: 0, status })
    expect(wrapper.text()).toContain(label)
    wrapper.unmount()
  })
  it('uses different personal and administrator destinations', () => {
    const item = { id: 'fixture', target_id: 1, unread: true, created_at: '' }
    expect(notificationPath({ ...item, kind: 'balance_eta' })).toBe('/profile?tab=notifications')
    expect(notificationPath({ ...item, kind: 'wallet_eta' })).toBe('/admin/upstream-balances')
  })
})
