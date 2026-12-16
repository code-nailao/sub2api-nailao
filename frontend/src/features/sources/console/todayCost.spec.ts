import { shallowRef } from 'vue'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { consolePageKey, type ConsolePage } from './consoleShell'
import OrdersSummary from './OrdersSummary.vue'
import SidebarBalance from './SidebarBalance.vue'

const { getStats, user } = vi.hoisted(() => ({ getStats: vi.fn(), user: { id: 1, balance: 0 } }))
vi.mock('@/api/usage', () => ({ usageAPI: { getStats } }))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ cachedPublicSettings: {} }),
  useAuthStore: () => ({ user, isSimpleMode: false }),
}))
vi.mock('vue-i18n', async original => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

function layout() {
  const page = shallowRef<ConsolePage>({ mode: 'default', attrs: {} })
  const global = { provide: { [consolePageKey]: page }, stubs: { RouterLink: RouterLinkStub, Icon: true } }
  return {
    sidebar: () => mount(SidebarBalance, {
      global, props: { userId: user.id, balance: user.balance, usage: true, orders: true, recharge: true, frozen: 0 },
    }),
    orders: () => mount(OrdersSummary, { global }),
  }
}

function pendingRead() {
  let finish!: (stats: { total_actual_cost: number }) => void
  getStats.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  return (amount: number) => finish({ total_actual_cost: amount })
}

let visible: boolean
async function changeVisibility(next: boolean) {
  visible = next
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] })
  vi.setSystemTime(new Date(2026, 0, 1, 12))
  visible = true
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => !visible)
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visible ? 'visible' : 'hidden')
  getStats.mockReset().mockResolvedValue({ total_actual_cost: 0 })
})
afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers() })

describe('today’s actual spend in a persistent console', () => {
  it('shares the remaining TTL and a slow refresh across sidebar and orders, including drawer remounts', async () => {
    const session = layout()
    const sidebar = session.sidebar()
    await vi.advanceTimersByTimeAsync(45_000)
    const orders = session.orders()
    const amount = orders.get('.tabular-nums span')
    expect(amount.text()).toBe('$0.0000')
    const finish = pendingRead()
    await vi.advanceTimersByTimeAsync(14_999)
    expect(getStats).toHaveBeenCalledOnce()
    await vi.advanceTimersByTimeAsync(1)
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(sidebar.findAll('dd')[1].text()).toBe('$0.00')
    sidebar.unmount()
    await vi.advanceTimersByTimeAsync(65_000)
    const reopened = session.sidebar()
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(reopened.findAll('dd')[1].text()).toBe('$0.00')
    finish(2)
    await flushPromises()
    expect(amount.text()).toBe('$2.0000')
    expect(reopened.findAll('dd')[1].text()).toBe('$2.00')
    orders.unmount()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(getStats).toHaveBeenCalledTimes(3)
    reopened.unmount()
    await vi.advanceTimersByTimeAsync(120_000)
    expect(getStats).toHaveBeenCalledTimes(3)
  })

  it('keeps the last known value after errors or missing totals, then accepts a real zero', async () => {
    getStats.mockResolvedValueOnce({ total_actual_cost: 1 })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ total_cost: 2 })
    const cost = layout().sidebar().findAll('dd')[1]
    await vi.advanceTimersByTimeAsync(120_000)
    expect(cost.text()).toBe('$1.00')
    expect(getStats).toHaveBeenCalledTimes(3)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(cost.text()).toBe('$0.00')
  })

  it('coalesces balance changes during a read and only publishes the latest balance’s subtotal', async () => {
    const previous = pendingRead()
    const latest = pendingRead()
    const sidebar = layout().sidebar()
    await sidebar.setProps({ balance: 1 })
    await sidebar.setProps({ balance: 2 })
    expect(getStats).toHaveBeenCalledOnce()
    previous(3)
    await flushPromises()
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(sidebar.findAll('dd')[1].text()).toBe('—')
    latest(4)
    await flushPromises()
    expect(sidebar.findAll('dd')[1].text()).toBe('$4.00')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(getStats).toHaveBeenCalledTimes(3)
  })

  it('pauses while hidden or disabled and rechecks freshness only when visible', async () => {
    visible = false
    const sidebar = layout().sidebar()
    expect(getStats).not.toHaveBeenCalled()
    await changeVisibility(true)
    await changeVisibility(false)
    await vi.advanceTimersByTimeAsync(30_000)
    await changeVisibility(true)
    expect(getStats).toHaveBeenCalledOnce()
    await changeVisibility(false)
    await vi.advanceTimersByTimeAsync(180_000)
    expect(getStats).toHaveBeenCalledOnce()
    const finish = pendingRead()
    await changeVisibility(true)
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(sidebar.findAll('dd')[1].text()).toBe('$0.00')
    await sidebar.setProps({ balance: 1 })
    await sidebar.setProps({ usage: false })
    finish(1)
    await vi.advanceTimersByTimeAsync(120_000)
    expect(sidebar.findAll('dd')).toHaveLength(1)
    expect(getStats).toHaveBeenCalledTimes(2)
  })

  it.each([true, false])('drops yesterday’s subtotal and late response at local midnight (visible=%s)', async stayVisible => {
    vi.setSystemTime(new Date(2026, 0, 1, 23, 58, 55))
    getStats.mockResolvedValueOnce({ total_actual_cost: 1 })
    const yesterday = pendingRead()
    const today = pendingRead()
    const cost = layout().sidebar().findAll('dd')[1]
    await vi.advanceTimersByTimeAsync(60_000)
    expect(cost.text()).toBe('$1.00')
    if (!stayVisible) await changeVisibility(false)
    await vi.advanceTimersByTimeAsync(5_000)
    if (!stayVisible) {
      expect(getStats).toHaveBeenCalledTimes(2)
      await changeVisibility(true)
    }
    expect(getStats).toHaveBeenCalledTimes(3)
    expect(cost.text()).toBe('—')
    today(0)
    yesterday(2)
    await flushPromises()
    expect(cost.text()).toBe('$0.00')
  })

  it('isolates a new login even if the account and balance are unchanged', async () => {
    const finish = pendingRead()
    const old = layout()
    old.sidebar().unmount()
    old.sidebar().unmount()
    expect(getStats).toHaveBeenCalledOnce()
    const fresh = layout().sidebar()
    finish(3)
    await flushPromises()
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(fresh.findAll('dd')[1].text()).toBe('$0.00')
  })
})
