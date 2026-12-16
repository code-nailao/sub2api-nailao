import { reactive, shallowRef } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import AdminSidebarMetrics from './AdminSidebarMetrics.vue'
import { adminOverviewKey, formatDashboardCount } from './adminMetrics'
import { consolePageKey, type ConsolePage } from './consoleShell'

const { getStats } = vi.hoisted(() => ({ getStats: vi.fn() }))
const compliance = reactive({ initialized: true, loading: false, shouldShow: false })
vi.mock('@/api/admin/dashboard', () => ({ dashboardAPI: { getStats } }))
vi.mock('@/stores/adminCompliance', () => ({ useAdminComplianceStore: () => compliance }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 1 } }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

let visibility: DocumentVisibilityState
const render = (userId: number, overview?: object) => mount(AdminSidebarMetrics, {
  props: { userId },
  global: { stubs: { RouterLink: RouterLinkStub, Icon: true }, provide: overview ? { [adminOverviewKey]: overview } : {} },
})
const regularPage: ConsolePage = { mode: 'default', attrs: {} }
const renderConsole = (page = shallowRef<ConsolePage | undefined>(regularPage)) => mount(AdminSidebarMetrics, {
  props: { userId: 1 },
  global: { stubs: { RouterLink: RouterLinkStub, Icon: true }, provide: { [consolePageKey]: page } },
})
const stats = { today_tokens: 1234567, rpm: 3890 }
async function changeVisibility(state: DocumentVisibilityState) {
  visibility = state
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] })
  Object.assign(compliance, { initialized: true, loading: false, shouldShow: false })
  visibility = 'visible'
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility)
  getStats.mockReset().mockResolvedValue(stats)
})
afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers() })

describe('administrator sidebar indicators', () => {
  it('keeps the labels and numbers in separate columns and links the whole illuminated card to the overview', async () => {
    const view = render(1)
    const card = view.getComponent(RouterLinkStub)
    expect(card.props('to')).toBe('/admin/dashboard')
    expect(view.findAll('dt').map(node => node.text())).toEqual(['admin.dashboard.todayTokens', 'RPM'])
    expect(view.findAll('dd').map(node => node.text())).toEqual(['—', '—'])
    await flushPromises()
    expect(view.findAll('dd').map(node => node.text())).toEqual(['1.23M', '3.89K'])
    expect(view.find('.console-shortcuts').exists()).toBe(false)
    const trail = view.get('.balance-trail').element
    await view.get('dd').trigger('click')
    expect(view.get('.balance-halo').attributes('aria-hidden')).toBe('true')
    expect(view.get('.balance-trail').element).toBe(trail)
    expect(view.find('.balance-flash').exists()).toBe(true)
    expect(view.emitted('navigate')).toEqual([['/admin/dashboard']])
    expect(getStats).toHaveBeenCalledOnce()
  })

  it('shares the full dashboard snapshot, including manual refresh, without a second stats request', async () => {
    const snapshot = shallowRef<typeof stats | null>(null)
    const refresh = vi.fn()
    const view = render(2, { stats: snapshot, refresh })
    expect(getStats).not.toHaveBeenCalled()
    expect(refresh).not.toHaveBeenCalled()
    snapshot.value = stats
    await flushPromises()
    expect(view.findAll('dd')[1].text()).toBe('3.89K')
    snapshot.value = { today_tokens: 0, rpm: 0 }
    await flushPromises()
    expect(view.findAll('dd').map(node => node.text())).toEqual(['0', '0'])
    await vi.advanceTimersByTimeAsync(60_000)
    expect(refresh).toHaveBeenCalledOnce()
    await vi.advanceTimersByTimeAsync(4_000)
    expect(refresh).toHaveBeenCalledOnce()
    expect(getStats).not.toHaveBeenCalled()
  })

  it('shares in-flight reads across navigations and never publishes a stale response for a different admin', async () => {
    let finish!: (value: typeof stats) => void
    getStats.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const first = render(3)
    first.unmount()
    const second = render(3)
    expect(getStats).toHaveBeenCalledOnce()
    getStats.mockRejectedValueOnce(new Error('offline'))
    await second.setProps({ userId: 4 })
    finish(stats)
    await flushPromises()
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(second.findAll('dd').map(node => node.text())).toEqual(['—', '—'])
    await vi.advanceTimersByTimeAsync(60_000)
    expect(second.findAll('dd')[1].text()).toBe('3.89K')
    second.unmount()
    const cached = render(4)
    expect(cached.findAll('dd')[1].text()).toBe('3.89K')
    expect(getStats).toHaveBeenCalledTimes(3)
  })

  it('stops polling in the background and on unmount, and refreshes expired values after returning', async () => {
    visibility = 'hidden'
    const view = render(5)
    expect(getStats).not.toHaveBeenCalled()
    await changeVisibility('visible')
    await changeVisibility('hidden')
    await vi.advanceTimersByTimeAsync(180_000)
    expect(getStats).toHaveBeenCalledOnce()
    await changeVisibility('visible')
    expect(getStats).toHaveBeenCalledTimes(2)
    view.unmount()
    await vi.advanceTimersByTimeAsync(120_000)
    expect(getStats).toHaveBeenCalledTimes(2)
  })

  it('waits for a registered page and the compliance decision, including a late challenge', async () => {
    const page = shallowRef<ConsolePage>()
    const view = renderConsole(page)
    expect(getStats).not.toHaveBeenCalled()
    compliance.initialized = false
    compliance.loading = true
    page.value = regularPage
    await flushPromises()
    expect(getStats).not.toHaveBeenCalled()
    compliance.initialized = true
    compliance.loading = false
    compliance.shouldShow = true
    await vi.advanceTimersByTimeAsync(120_000)
    expect(getStats).not.toHaveBeenCalled()
    compliance.shouldShow = false
    await flushPromises()
    expect(view.findAll('dd')[1].text()).toBe('3.89K')
    compliance.shouldShow = true
    await vi.advanceTimersByTimeAsync(120_000)
    expect(view.findAll('dd')[1].text()).toBe('—')
    expect(getStats).toHaveBeenCalledOnce()
    compliance.shouldShow = false
    await flushPromises()
    expect(getStats).toHaveBeenCalledTimes(2)
  })

  it('does not cache the compliance rejection after the dialog is accepted', async () => {
    getStats.mockImplementationOnce(async () => {
      compliance.shouldShow = true
      throw { status: 423, code: 'ADMIN_COMPLIANCE_ACK_REQUIRED' }
    })
    const view = renderConsole()
    await flushPromises()
    expect(getStats).toHaveBeenCalledOnce()
    expect(view.findAll('dd')[1].text()).toBe('—')
    compliance.shouldShow = false
    await flushPromises()
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(view.findAll('dd')[1].text()).toBe('3.89K')
  })

  it('shares an in-flight read only within the same layout and ignores a detached session', async () => {
    let finish!: (value: typeof stats) => void
    getStats.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const page = shallowRef<ConsolePage | undefined>(regularPage)
    renderConsole(page).unmount()
    const reopened = renderConsole(page)
    expect(getStats).toHaveBeenCalledOnce()
    reopened.unmount()
    getStats.mockResolvedValueOnce({ today_tokens: 0, rpm: 0 })
    const fresh = renderConsole()
    finish(stats)
    await flushPromises()
    expect(getStats).toHaveBeenCalledTimes(2)
    expect(fresh.findAll('dd').map(node => node.text())).toEqual(['0', '0'])
  })

  it('never shows or refreshes an overview owned by the previous account', async () => {
    const overview = { userId: 1, stats: shallowRef(stats), refresh: vi.fn() }
    const page = shallowRef<ConsolePage | undefined>({ ...regularPage, overview })
    const view = renderConsole(page)
    expect(view.findAll('dd')[1].text()).toBe('3.89K')
    await view.setProps({ userId: 2 })
    overview.stats.value = { today_tokens: 0, rpm: 0 }
    await vi.advanceTimersByTimeAsync(120_000)
    expect(view.findAll('dd')[1].text()).toBe('—')
    expect(overview.refresh).not.toHaveBeenCalled()
    expect(getStats).not.toHaveBeenCalled()
    page.value = regularPage
    await flushPromises()
    expect(getStats).toHaveBeenCalledOnce()
  })

  it('distinguishes unknown readings from zero and scales large counts', () => {
    expect([undefined, NaN, Infinity, -1, 0, 999, 1000, 1e9, 1e12].map(formatDashboardCount))
      .toEqual(['—', '—', '—', '—', '0', '999', '1.00K', '1.00B', '1.00T'])
  })
})
