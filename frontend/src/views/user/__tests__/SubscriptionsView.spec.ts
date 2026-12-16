import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import SubscriptionsView from '../SubscriptionsView.vue'

const { getMySubscriptions, showError } = vi.hoisted(() => ({
  getMySubscriptions: vi.fn(),
  showError: vi.fn(),
}))
vi.mock('@/api/subscriptions', () => ({ default: { getMySubscriptions } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError }) }))
vi.mock('vue-i18n', async original => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({
    t: (key: string, params?: { used: string; limit: string }) =>
      params?.used ? `${params.used} / ${params.limit}` : key,
  }),
}))

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

function render() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/', '/purchase'].map(path => ({ path, component: { template: '<div />' } })),
  })
  const view = mount(SubscriptionsView, {
    global: { plugins: [router], stubs: { AppLayout: { template: '<main><slot /></main>' } } },
  })
  return { view, router }
}

describe('SubscriptionsView', () => {
  it('distinguishes a failed request from an empty account and retries on demand', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    getMySubscriptions.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([])
    const { view } = render()
    expect(view.get('[role="status"]').exists()).toBe(true)
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('userSubscriptions.failedToLoad')
    expect(view.text()).not.toContain('userSubscriptions.noActiveSubscriptions')
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(getMySubscriptions).toHaveBeenCalledTimes(2)
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expect(view.text()).toContain('userSubscriptions.noActiveSubscriptions')
  })

  it('keeps quota periods, actual usage and renewal targets distinct for each plan', async () => {
    const now = new Date().toISOString()
    getMySubscriptions.mockResolvedValueOnce([
      {
        id: 1, status: 'active', group_id: 7, starts_at: now,
        expires_at: new Date(Date.now() + 3_600_000).toISOString(),
        group: { name: 'Metered', daily_limit_usd: 10, weekly_limit_usd: 20, monthly_limit_usd: 50 },
        daily_usage_usd: 12, weekly_usage_usd: 15, monthly_usage_usd: 20,
        daily_window_start: now, weekly_window_start: now, monthly_window_start: now,
      },
      { id: 2, status: 'expired', group_id: 8, group: { name: 'Unlimited' } },
    ])
    const { view, router } = render()
    await flushPromises()
    const bars = view.findAll('[role="progressbar"]')
    expect(bars.map(bar => bar.attributes('aria-label'))).toEqual([
      'userSubscriptions.daily', 'userSubscriptions.weekly', 'userSubscriptions.monthly',
    ])
    expect(bars.map(bar => bar.attributes('aria-valuenow'))).toEqual(['100', '75', '40'])
    expect(bars[0].attributes('aria-valuetext')).toBe('$12.00 / $10.00')
    expect(view.text()).toContain('userSubscriptions.quotaEndsIn')
    expect(view.text().match(/userSubscriptions\.resetIn/g)).toHaveLength(2)
    expect(view.text()).toContain('userSubscriptions.unlimitedDesc')
    expect(view.findAll('button')).toHaveLength(1)
    await view.get('button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value).toMatchObject({ path: '/purchase', query: { tab: 'subscription', group: '7' } })
  })
})
