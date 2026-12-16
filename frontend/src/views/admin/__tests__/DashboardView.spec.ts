import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'

import { dashboardAPI } from '@/api/admin/dashboard'
import AppLayout from '@/components/layout/AppLayout.vue'
import AdminSidebarMetrics from '@/features/sources/console/AdminSidebarMetrics.vue'
import { useAuthStore } from '@/stores/auth'
import { useAdminComplianceStore } from '@/stores/adminCompliance'
import type { DashboardStats, User } from '@/types'
import DashboardView from '../DashboardView.vue'

const { getSiteActivity, getSnapshotV2, getUsageTrend, getModelStats, getUserUsageTrend, getUserSpendingRanking } = vi.hoisted(() => ({
  getSiteActivity: vi.fn(),
  getSnapshotV2: vi.fn(),
  getUsageTrend: vi.fn(),
  getModelStats: vi.fn(),
  getUserUsageTrend: vi.fn(),
  getUserSpendingRanking: vi.fn()
}))

vi.mock('vue-chartjs', () => ({
  Line: { name: 'Line', props: ['data', 'options'], template: '<div class="line-chart" />' }
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    settings: { getSettings: vi.fn() },
    dashboard: { getSiteActivity, getSnapshotV2, getUsageTrend, getModelStats, getUserUsageTrend, getUserSpendingRanking }
  }
}))

vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }), useRoute: () => ({ path: '/admin/dashboard' }) }))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

const createDashboardStats = (): DashboardStats => ({
  total_users: 13,
  today_new_users: 2,
  active_users: 3,
  hourly_active_users: 1,
  stats_updated_at: '',
  stats_stale: false,
  total_api_keys: 76,
  active_api_keys: 10,
  total_accounts: 2,
  normal_accounts: 1,
  error_accounts: 1,
  ratelimit_accounts: 0,
  overload_accounts: 0,
  total_requests: 12,
  total_input_tokens: 100,
  total_output_tokens: 32,
  total_cache_creation_tokens: 0,
  total_cache_read_tokens: 0,
  total_tokens: 132,
  total_cost: 4,
  total_actual_cost: 3,
  total_account_cost: 2.3456,
  today_requests: 7,
  today_input_tokens: 69,
  today_output_tokens: 31,
  today_cache_creation_tokens: 0,
  today_cache_read_tokens: 0,
  today_tokens: 100,
  today_cost: 1.35,
  today_actual_cost: 1.16,
  today_account_cost: 0.6789,
  average_duration_ms: 297,
  uptime: 40,
  rpm: 1,
  tpm: 12
})

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

function mountView() {
  return mount(DashboardView, { global: { stubs: {
    AppLayout: { template: '<div><slot /></div>' },
    LoadingSpinner: true,
    Icon: true,
    DateRangePicker: true,
    Select: true,
    ModelDistributionChart: {
      name: 'ModelDistributionChart',
      props: { rankingTotalTokens: Number, spendingViews: Boolean },
      emits: ['view-change'],
      template: '<div><slot name="freshness" /></div>'
    },
    TokenUsageTrend: true,
    ActivityCalendar: true
  } } })
}

const errorSelector = (section: string) => `[data-testid="dashboard-${section}-error"]`
const generatedAtSelector = (section: string) => `[data-testid="dashboard-${section}-generated-at"]`
const selectDistributionView = (wrapper: ReturnType<typeof mountView>, view: 'model_distribution' | 'spending_ranking') =>
  wrapper.getComponent({ name: 'ModelDistributionChart' }).vm.$emit('view-change', view)

function selectDates(wrapper: ReturnType<typeof mountView>, startDate: string, endDate: string) {
  const picker = wrapper.getComponent({ name: 'DateRangePicker' })
  picker.vm.$emit('update:startDate', startDate)
  picker.vm.$emit('update:endDate', endDate)
  picker.vm.$emit('change', { startDate, endDate, preset: null })
}

const emptyRanking = () => ({
  ranking: [],
  total_actual_cost: 0,
  total_requests: 0,
  total_tokens: 0,
  start_date: '',
  end_date: ''
})

let wrapper: ReturnType<typeof mountView> | undefined

beforeEach(() => {
  setActivePinia(createPinia())
  getSiteActivity.mockReset().mockResolvedValue({ end_date: '2026-02-02', trend: [] })
  getSnapshotV2.mockReset().mockResolvedValue({ stats: createDashboardStats() })
  getUsageTrend.mockReset().mockResolvedValue({ trend: [] })
  getModelStats.mockReset().mockResolvedValue({ models: [] })
  getUserUsageTrend.mockReset().mockResolvedValue({ trend: [] })
  getUserSpendingRanking.mockReset().mockResolvedValue(emptyRanking())
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('admin overview in the persistent console', () => {
  function mountConsole(initialDashboard = true) {
    vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] })
    const auth = useAuthStore()
    auth.user = { id: 1, role: 'admin' } as User
    const dashboard = ref(initialDashboard)
    const expanded = ref(true)
    const sidebar = defineComponent(() => () => expanded.value ? h(AdminSidebarMetrics, { userId: auth.user!.id }) : null)
    const view = mount(AppLayout, {
      props: { persistent: true },
      slots: { default: () => dashboard.value ? h(DashboardView) : h(AppLayout) },
      global: { stubs: {
        AppSidebar: sidebar, AppHeader: true, RouterLink: RouterLinkStub, Icon: true, DateRangePicker: true,
        Select: true, TokenUsageTrend: true, ModelDistributionChart: true, DashboardActivity: true,
      } },
    })
    const readings = () => view.getComponent(AdminSidebarMetrics).findAll('dd').map(item => item.text())
    return { view, dashboard, expanded, readings }
  }

  it('uses one snapshot on entry, manual and timed refresh, then returns polling to the same card', async () => {
    const getStats = vi.spyOn(dashboardAPI, 'getStats').mockResolvedValue(createDashboardStats())
    const { view, dashboard, expanded, readings } = mountConsole()
    try {
      await flushPromises()
      const card = view.get('.admin-sidebar-metrics').element
      expect(readings()).toEqual(['100', '1'])
      expect(getSnapshotV2).toHaveBeenCalledOnce()
      expect(getStats).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(30_000)
      getSnapshotV2.mockResolvedValueOnce({ stats: { ...createDashboardStats(), rpm: 0 } })
      await view.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
      await flushPromises()
      expect(readings()).toEqual(['100', '0'])
      await vi.advanceTimersByTimeAsync(59_999)
      expect(getSnapshotV2).toHaveBeenCalledTimes(2)
      await vi.advanceTimersByTimeAsync(1)
      expect(getSnapshotV2).toHaveBeenCalledTimes(3)
      expect(getUsageTrend).toHaveBeenCalledTimes(2)
      dashboard.value = false
      await flushPromises()
      expect(view.get('.admin-sidebar-metrics').element).toBe(card)
      expect(readings()).toEqual(['100', '1'])
      expect(getStats).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(60_000)
      expect(getStats).toHaveBeenCalledOnce()
      expect(getSnapshotV2).toHaveBeenCalledTimes(3)
      expanded.value = false
      await flushPromises()
      await vi.advanceTimersByTimeAsync(120_000)
      expect(getStats).toHaveBeenCalledOnce()
    } finally {
      view.unmount()
    }
  })

  it('ignores a late sidebar read and pauses dashboard polling for a late compliance challenge', async () => {
    const stale = deferred<DashboardStats>()
    const getStats = vi.spyOn(dashboardAPI, 'getStats').mockReturnValue(stale.promise)
    const { view, dashboard, readings } = mountConsole(false)
    try {
      await flushPromises()
      expect(getStats).toHaveBeenCalledOnce()
      dashboard.value = true
      await flushPromises()
      stale.resolve({ ...createDashboardStats(), rpm: 0 })
      await flushPromises()
      expect(readings()).toEqual(['100', '1'])
      const compliance = useAdminComplianceStore()
      compliance.requireAcknowledgement()
      await vi.advanceTimersByTimeAsync(120_000)
      expect(readings()).toEqual(['—', '—'])
      expect(getSnapshotV2).toHaveBeenCalledOnce()
      compliance.reset()
      await flushPromises()
      expect(getSnapshotV2).toHaveBeenCalledTimes(2)
      dashboard.value = false
      await flushPromises()
      expect(getStats).toHaveBeenCalledOnce()
      expect(readings()).toEqual(['100', '1'])
    } finally {
      view.unmount()
    }
  })

  it('leaves a failed first load to the dashboard and dates the retry from receipt with the drawer closed', async () => {
    const getStats = vi.spyOn(dashboardAPI, 'getStats').mockResolvedValue(createDashboardStats())
    getSnapshotV2.mockRejectedValueOnce(new Error('offline'))
    const { view, expanded, readings } = mountConsole()
    try {
      await flushPromises()
      await vi.advanceTimersByTimeAsync(120_000)
      expect(readings()).toEqual(['—', '—'])
      expect(getSnapshotV2).toHaveBeenCalledOnce()
      expanded.value = false
      await view.get(`${errorSelector('overview')} button`).trigger('click')
      await flushPromises()
      await vi.advanceTimersByTimeAsync(45_000)
      expanded.value = true
      await flushPromises()
      expect(readings()).toEqual(['100', '1'])
      expect(getSnapshotV2).toHaveBeenCalledTimes(2)
      await vi.advanceTimersByTimeAsync(15_000)
      expect(getSnapshotV2).toHaveBeenCalledTimes(3)
      expect(getUsageTrend).toHaveBeenCalledOnce()
      expect(getStats).not.toHaveBeenCalled()
    } finally {
      view.unmount()
    }
  })
})

describe('admin DashboardView', () => {
  it('keeps site activity independent of chart filters and shares one model query between spending and tokens', async () => {
    let enterViewport!: () => void
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private callback: (entries: { isIntersecting: boolean }[]) => void) {}
      observe() { enterViewport = () => this.callback([{ isIntersecting: true }]) }
      disconnect() {}
    })
    getSiteActivity.mockResolvedValueOnce({ end_date: '2026-02-02', trend: [
      { date: '2026-02-02', requests: 2, total_tokens: 103, actual_cost: 0.12 },
    ] })
    wrapper = mountView()
    await flushPromises()
    expect(getSiteActivity).not.toHaveBeenCalled()
    enterViewport()
    await flushPromises()
    expect(wrapper.getComponent({ name: 'ModelDistributionChart' }).props('spendingViews')).toBe(true)
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props('series')).toBeUndefined()
    expect(getSiteActivity).toHaveBeenCalledOnce()
    expect(getSiteActivity).toHaveBeenCalledWith(expect.any(AbortSignal))
    const controls = wrapper.findAll('.activity-controls button')
    await controls[2].trigger('click')
    expect(controls[2].attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('.activity-stats').text()).toContain('$0.12')
    selectDistributionView(wrapper, 'model_distribution')
    await flushPromises()
    expect(getModelStats).toHaveBeenCalledOnce()
    selectDates(wrapper, '2026-01-02', '2026-01-05')
    await flushPromises()
    expect(getSiteActivity).toHaveBeenCalledOnce()
    expect(getUserSpendingRanking).not.toHaveBeenCalled()
    await wrapper.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
    await flushPromises()
    expect(getSiteActivity).toHaveBeenCalledTimes(2)
  })

  it('reserves the eight overview slots on first load and keeps their values while refreshing', async () => {
    const initial = deferred<{ stats: DashboardStats }>()
    const refresh = deferred<{ stats: DashboardStats }>()
    getSnapshotV2.mockReturnValueOnce(initial.promise).mockReturnValueOnce(refresh.promise)
    wrapper = mountView()
    const grid = wrapper.get('.metric-grid')
    expect(grid.findAll('.metric-cell')).toHaveLength(8)
    expect(grid.attributes('aria-busy')).toBe('true')
    expect(wrapper.get('[role="status"]').text()).toBe('common.loading')
    const actions = wrapper.get('[data-testid=dashboard-quick-actions]').element
    initial.resolve({ stats: createDashboardStats() })
    await flushPromises()
    expect(wrapper.get('.metric-grid').element).toBe(grid.element)
    expect(grid.findAll('.metric-cell')).toHaveLength(8)
    expect(grid.attributes('aria-busy')).toBe('false')
    const firstCell = grid.get('.metric-cell').element
    expect(wrapper.get('[data-testid=dashboard-quick-actions]').element).toBe(actions)
    await wrapper.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
    expect(wrapper.get('.metric-grid .metric-cell').element).toBe(firstCell)
    expect(grid.text()).toContain('$0.679')
    refresh.resolve({ stats: { ...createDashboardStats(), error_accounts: 0, today_account_cost: 0.0012 } })
    await flushPromises()
    expect(getSnapshotV2).toHaveBeenCalledTimes(2)
    expect(grid.text()).toContain('$0.0012')
    expect(grid.text()).not.toContain('common.error')
    expect(grid.text()).not.toContain('admin.accounts.status.rateLimited')
    expect(grid.text()).not.toContain('admin.accounts.status.overloaded')
  })

  it('keeps the overview order, account states, cost hints and performance units', async () => {
    getSnapshotV2.mockResolvedValueOnce({ stats: {
      ...createDashboardStats(), total_accounts: 10, normal_accounts: 4, ratelimit_accounts: 2,
      overload_accounts: 3, total_tokens: 1234567, rpm: 1234, tpm: 5678, average_duration_ms: 1234
    } })
    wrapper = mountView()
    await flushPromises()

    const cells = wrapper.get('.metric-grid').findAll('.metric-cell')
    expect(cells.map(cell => cell.get('.metric-label').text())).toEqual([
      'apiKeys', 'accounts', 'todayRequests', 'users', 'todayTokens', 'totalTokens', 'performance', 'avgResponse'
    ].map(key => `admin.dashboard.${key}`))
    expect(cells.map(cell => cell.get('.metric-value').text())).toEqual([
      '76', '10', '7', '+2', '100', '1.23M', '1.23K RPM', '1.23s'
    ])
    expect(cells[0].text()).toContain('10 common.active')
    expect(cells[1].text()).toContain('4 common.active')
    expect(cells[1].text()).toContain('1 common.error')
    expect(cells[1].text()).toContain('2 admin.accounts.status.rateLimited')
    expect(cells[1].text()).toContain('3 admin.accounts.status.overloaded')
    expect(cells[2].text()).toContain('common.total: 12')
    expect(cells[3].text()).toContain('common.total: 13')
    expect(cells.slice(4, 6).map(cell => cell.findAll('[title]').map(cost => [cost.attributes('title'), cost.text()]))).toEqual([
      [['admin.dashboard.actual', '$1.16'], ['admin.dashboard.accountCost', '$0.679'], ['admin.dashboard.standard', '$1.35']],
      [['admin.dashboard.actual', '$3.00'], ['admin.dashboard.accountCost', '$2.35'], ['admin.dashboard.standard', '$4.00']]
    ])
    expect(cells[6].text()).toContain('5.68K TPM')
    expect(cells[7].text()).toContain('3 admin.dashboard.activeUsers')
  })

  it('reserves the same timestamp lines before and after the chart reads', async () => {
    const generated_at = '2026-02-01T00:00:00Z'
    getModelStats.mockResolvedValueOnce({ models: [], generated_at })
    getUserUsageTrend.mockResolvedValueOnce({ trend: [], generated_at })
    wrapper = mountView()
    const reserved = wrapper.findAll('.mb-3.min-h-4').map(line => line.element)
    expect(reserved).toHaveLength(2)
    expect(wrapper.find('time').exists()).toBe(false)
    await flushPromises()
    for (const [index, key] of ['distribution', 'users'].entries()) {
      const time = wrapper.get(generatedAtSelector(key))
      expect(time.element.parentElement).toBe(reserved[index])
      expect(time.attributes('datetime')).toBe(generated_at)
    }
  })

  it('renders the real overview while processing the default chart requests one at a time', async () => {
    const trend = deferred<{ trend: [] }>()
    const models = deferred<{ models: [] }>()
    const users = deferred<{ trend: [] }>()
    getUsageTrend.mockReturnValueOnce(trend.promise)
    getModelStats.mockReturnValueOnce(models.promise)
    getUserUsageTrend.mockReturnValueOnce(users.promise)

    wrapper = mountView()
    await flushPromises()

    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    expect(getSnapshotV2).toHaveBeenCalledWith({
      include_stats: true,
      include_trend: false,
      include_model_stats: false,
      include_group_stats: false,
      include_users_trend: false
    }, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('76')
    expect(wrapper.text()).toContain('$0.679')
    expect(wrapper.text()).toContain('admin.dashboard.quickActions')
    expect(wrapper.findComponent({ name: 'DateRangePicker' }).exists()).toBe(true)
    const now = new Date()
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)
    expect(getUsageTrend).toHaveBeenCalledWith({
      start_date: formatLocalDate(yesterday),
      end_date: formatLocalDate(now),
      granularity: 'hour'
    }, expect.any(AbortSignal))
    expect(getModelStats).not.toHaveBeenCalled()
    expect(getUserUsageTrend).not.toHaveBeenCalled()
    expect(getUserSpendingRanking).not.toHaveBeenCalled()

    trend.resolve({ trend: [] })
    await flushPromises()
    expect(getModelStats).toHaveBeenCalledTimes(1)
    expect(getUserUsageTrend).not.toHaveBeenCalled()
    models.resolve({ models: [] })
    await flushPromises()
    expect(getUserUsageTrend).toHaveBeenCalledTimes(1)
    expect(getUserSpendingRanking).not.toHaveBeenCalled()
    users.resolve({ trend: [] })
    await flushPromises()
    expect(getUserSpendingRanking).not.toHaveBeenCalled()
  })

  it('keeps the rest of the page accessible if the overview fails, and retries only the overview', async () => {
    getSnapshotV2.mockRejectedValueOnce(new Error('Synthetic timeout'))
    wrapper = mountView()
    await flushPromises()

    const grid = wrapper.get('.metric-grid')
    expect(grid.findAll('.metric-cell')).toHaveLength(8)
    expect(grid.attributes('aria-hidden')).toBe('true')
    expect(grid.attributes('aria-busy')).toBe('false')
    expect(grid.find(errorSelector('overview')).exists()).toBe(false)
    expect(wrapper.get(errorSelector('overview')).text()).toContain('admin.dashboard.failedToLoad')
    expect(wrapper.findComponent({ name: 'DateRangePicker' }).exists()).toBe(true)
    expect(wrapper.text()).not.toContain('admin.dashboard.apiKeys')
    expect(wrapper.text()).toContain('admin.dashboard.quickActions')
    expect(getUsageTrend).toHaveBeenCalledTimes(1)

    await wrapper.get(`${errorSelector('overview')} button`).trigger('click')
    await flushPromises()
    expect(getSnapshotV2).toHaveBeenCalledTimes(2)
    expect(getUsageTrend).toHaveBeenCalledTimes(1)
    expect(wrapper.find(errorSelector('overview')).exists()).toBe(false)
    expect(grid.attributes('aria-hidden')).toBeUndefined()
    expect(grid.text()).toContain('admin.dashboard.apiKeys')
  })

  it('preserves the last successful values on same-filter refresh and retries just the failed charts', async () => {
    const point = { date: '2026-01-01 12:00', total_tokens: 58 }
    const generatedAt = '2026-01-01T12:01:00Z'
    getUsageTrend.mockResolvedValueOnce({ trend: [point] }).mockRejectedValueOnce(new Error('Synthetic trend failure'))
    getUserSpendingRanking.mockRejectedValueOnce(new Error('Synthetic ranking failure'))
      .mockResolvedValueOnce({ ...emptyRanking(), total_tokens: 58, generated_at: generatedAt })
      .mockRejectedValueOnce(new Error('Synthetic ranking refresh failure'))
    wrapper = mountView()
    await flushPromises()

    expect(getUserSpendingRanking).not.toHaveBeenCalled()
    selectDistributionView(wrapper, 'spending_ranking')
    await flushPromises()
    expect(wrapper.get(errorSelector('ranking')).text()).toContain('admin.dashboard.sectionLoadFailed')
    await wrapper.get(`${errorSelector('ranking')} button`).trigger('click')
    await flushPromises()
    expect(getUserSpendingRanking).toHaveBeenCalledTimes(2)
    expect(getUsageTrend).toHaveBeenCalledTimes(1)
    expect(wrapper.get(generatedAtSelector('distribution')).attributes('datetime')).toBe(generatedAt)

    getSnapshotV2.mockRejectedValueOnce(new Error('Synthetic overview refresh failure'))
    await wrapper.findAll('button').find(button => button.text() === 'common.refresh')!.trigger('click')
    await flushPromises()
    expect(wrapper.get(errorSelector('overview')).text()).toContain('admin.dashboard.refreshFailed')
    expect(wrapper.get('.metric-grid').attributes('aria-hidden')).toBeUndefined()
    expect(wrapper.get(errorSelector('trend')).text()).toContain('admin.dashboard.sectionRefreshFailed')
    expect(wrapper.get(errorSelector('ranking')).text()).toContain('admin.dashboard.sectionRefreshFailed')
    expect(wrapper.get(generatedAtSelector('distribution')).attributes('datetime')).toBe(generatedAt)
    expect(wrapper.getComponent({ name: 'ModelDistributionChart' }).props('rankingTotalTokens')).toBe(58)
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props('trendData')).toEqual([point])
    expect(wrapper.text()).toContain('$0.679')

    await wrapper.get(`${errorSelector('trend')} button`).trigger('click')
    await flushPromises()
    expect(getUsageTrend).toHaveBeenCalledTimes(3)
    expect(getModelStats).toHaveBeenCalledTimes(1)
    expect(getSnapshotV2).toHaveBeenCalledTimes(2)
    expect(wrapper.find(errorSelector('trend')).exists()).toBe(false)
  })

  it('cancels old range reads, coalesces superseded jobs, and never displays the old response under new dates', async () => {
    const old = deferred<{ trend: { date: string }[] }>()
    const current = deferred<{ trend: { date: string }[] }>()
    getUsageTrend.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    wrapper = mountView()
    await flushPromises()

    selectDates(wrapper, '2026-01-01', '2026-01-01')
    selectDates(wrapper, '2026-02-01', '2026-02-04')
    expect(getUsageTrend.mock.calls[0][1].aborted).toBe(true)
    expect(getSnapshotV2.mock.calls[0][1].aborted).toBe(false)

    old.resolve({ trend: [{ date: 'old-date' }] })
    await flushPromises()
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props('trendData')).toEqual([])
    expect(getUsageTrend).toHaveBeenCalledTimes(2)
    expect(getUsageTrend).toHaveBeenLastCalledWith({ start_date: '2026-02-01', end_date: '2026-02-04', granularity: 'day' }, expect.any(AbortSignal))
    expect(getModelStats).not.toHaveBeenCalled()

    current.resolve({ trend: [{ date: 'current-date' }] })
    await flushPromises()
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props('trendData')).toEqual([{ date: 'current-date' }])
    expect(getModelStats).toHaveBeenCalledWith({ start_date: '2026-02-01', end_date: '2026-02-04', model_source: 'requested' }, expect.any(AbortSignal))
    expect(getUserSpendingRanking).not.toHaveBeenCalled()
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
  })

  it('discards queued and in-flight ranking requests when hidden and loads only the selected date range', async () => {
    const trend = deferred<{ trend: [] }>()
    const oldRanking = deferred<ReturnType<typeof emptyRanking> & { generated_at: string }>()
    const modelTime = '2026-01-01T12:00:00Z'
    const rankingTime = '2026-02-02T12:00:00Z'
    getUsageTrend.mockReturnValueOnce(trend.promise)
    getModelStats.mockResolvedValue({ models: [], generated_at: modelTime })
    getUserSpendingRanking.mockReturnValueOnce(oldRanking.promise)
      .mockResolvedValueOnce({ ...emptyRanking(), generated_at: rankingTime })
    wrapper = mountView()
    await flushPromises()

    selectDistributionView(wrapper, 'spending_ranking')
    selectDistributionView(wrapper, 'model_distribution')
    trend.resolve({ trend: [] })
    await flushPromises()
    expect(getUserSpendingRanking).not.toHaveBeenCalled()
    expect(wrapper.get(generatedAtSelector('distribution')).attributes('datetime')).toBe(modelTime)

    selectDistributionView(wrapper, 'spending_ranking')
    await flushPromises()
    expect(getUserSpendingRanking).toHaveBeenCalledTimes(1)
    expect(wrapper.find(generatedAtSelector('distribution')).exists()).toBe(false)
    selectDistributionView(wrapper, 'model_distribution')
    expect(getUserSpendingRanking.mock.calls[0][1].aborted).toBe(true)
    selectDates(wrapper, '2026-02-01', '2026-02-04')
    selectDistributionView(wrapper, 'spending_ranking')
    await flushPromises()
    expect(wrapper.find(generatedAtSelector('distribution')).exists()).toBe(false)

    oldRanking.resolve({ ...emptyRanking(), generated_at: '2026-01-01T12:02:00Z' })
    await flushPromises()
    expect(getUserSpendingRanking).toHaveBeenCalledTimes(2)
    expect(getUserSpendingRanking).toHaveBeenLastCalledWith({ start_date: '2026-02-01', end_date: '2026-02-04', limit: 12 }, expect.any(AbortSignal))
    expect(wrapper.get(generatedAtSelector('distribution')).attributes('datetime')).toBe(rankingTime)
    expect(getModelStats).toHaveBeenCalledTimes(1)
  })

  it('switches user trend metrics without reloading unrelated sections or publishing an aborted response', async () => {
    const old = deferred<{ generated_at: string; trend: { date: string; user_id: number; tokens: number; actual_cost: number }[] }>()
    const generatedAt = '2026-01-01T12:02:00Z'
    getUserUsageTrend.mockReturnValueOnce(old.promise)
    getUserUsageTrend.mockResolvedValueOnce({ generated_at: generatedAt, trend: [{ date: '2026-01-01', user_id: 2, username: 'member', email: '', requests: 1, tokens: 10, cost: 5, actual_cost: 5 }] })
    wrapper = mountView()
    await flushPromises()

    expect(getUserUsageTrend).toHaveBeenCalledWith(expect.objectContaining({ metric: 'tokens', limit: 12 }), expect.any(AbortSignal))
    await wrapper.findAll('button').find(button => button.text() === 'admin.dashboard.actualSpending')!.trigger('click')
    expect(getUserUsageTrend.mock.calls[0][1].aborted).toBe(true)
    old.resolve({ generated_at: '2026-01-01T12:01:00Z', trend: [{ date: '2026-01-01', user_id: 1, tokens: 100, actual_cost: 1 }] })
    await flushPromises()

    expect(getUserUsageTrend).toHaveBeenLastCalledWith(expect.objectContaining({ metric: 'actual_cost', limit: 12 }), expect.any(AbortSignal))
    expect(getUsageTrend).toHaveBeenCalledTimes(1)
    expect(getModelStats).toHaveBeenCalledTimes(1)
    expect(getUserSpendingRanking).not.toHaveBeenCalled()
    expect(wrapper.get(generatedAtSelector('users')).attributes('datetime')).toBe(generatedAt)
    const chart = wrapper.getComponent({ name: 'Line' })
    expect(chart.props('data').datasets[0].data).toEqual([5])
    expect(chart.props('options').scales.y.ticks.callback(5)).toBe('$5.00')
  })

  it('aborts the in-flight requests and discards queued chart reads on leaving the page', async () => {
    const stats = deferred<{ stats: DashboardStats }>()
    const trend = deferred<{ trend: [] }>()
    getSnapshotV2.mockReturnValueOnce(stats.promise)
    getUsageTrend.mockReturnValueOnce(trend.promise)
    wrapper = mountView()
    await flushPromises()
    wrapper.unmount()
    wrapper = undefined

    expect(getSnapshotV2.mock.calls[0][1].aborted).toBe(true)
    expect(getUsageTrend.mock.calls[0][1].aborted).toBe(true)
    stats.resolve({ stats: createDashboardStats() })
    trend.resolve({ trend: [] })
    await flushPromises()
    expect(getModelStats).not.toHaveBeenCalled()
    expect(getUserUsageTrend).not.toHaveBeenCalled()
    expect(getUserSpendingRanking).not.toHaveBeenCalled()
  })
})
