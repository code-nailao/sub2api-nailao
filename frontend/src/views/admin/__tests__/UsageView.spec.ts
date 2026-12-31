import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, reactive, ref } from 'vue'

import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import UsageView from '../UsageView.vue'

const { list, exportList, getStats, getSnapshotV2, getById, getModelStats, listErrorLogs, routeQuery, aoaToSheet, sheetAddAoa, saveAs, xlsxWrite } = vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: vi.fn(() => null),
    setItem: vi.fn(),
    removeItem: vi.fn(),
  })

  return {
    list: vi.fn(),
		exportList: vi.fn(),
    getStats: vi.fn(),
    getSnapshotV2: vi.fn(),
    getById: vi.fn(),
    getModelStats: vi.fn(),
    listErrorLogs: vi.fn(),
    routeQuery: {} as Record<string, string>,
		aoaToSheet: vi.fn(() => ({})),
		sheetAddAoa: vi.fn(),
		saveAs: vi.fn(),
		xlsxWrite: vi.fn(() => new Uint8Array([1, 2, 3])),
  }
})

const messages: Record<string, string> = {
  'admin.dashboard.timeRange': 'Time Range',
  'admin.dashboard.day': 'Day',
  'admin.dashboard.hour': 'Hour',
  'admin.usage.failedToLoadUser': 'Failed to load user',
  'admin.usage.user': 'User',
  'admin.usage.username': 'Username',
	'admin.usage.requestId': 'Request ID',
	'admin.usage.upstreamRequestId': 'Upstream ID',
	'usage.requestedModel': 'Requested model',
	'usage.sentUpstreamModel': 'Sent upstream model',
	'usage.upstreamResponseModel': 'Upstream response model',
	'usage.upstreamModelMismatch': 'Upstream model mismatch',
	'common.yes': 'Yes',
	'common.no': 'No',
}

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

vi.mock('@/api/admin', () => ({
  adminAPI: {
    usage: {
      list,
      getStats,
    },
    dashboard: {
      getSnapshotV2,
      getModelStats,
    },
    users: {
      getById,
    },
  },
}))

vi.mock('@/api/admin/usage', () => ({
  adminUsageAPI: {
		list: exportList,
  },
}))

vi.mock('file-saver', () => ({ saveAs }))

vi.mock('xlsx', () => ({
	utils: {
		aoa_to_sheet: aoaToSheet,
		sheet_add_aoa: sheetAddAoa,
		book_new: vi.fn(() => ({})),
		book_append_sheet: vi.fn(),
	},
	write: xlsxWrite,
}))

vi.mock('@/api/admin/ops', () => ({
  listErrorLogs,
}))

const auth = reactive({ user: { id: 4, role: 'admin', status: 'active' }, token: 'fixture-session', isAuthenticated: true, isAdmin: true })
const showExportError = vi.fn()
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: showExportError,
    showWarning: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn(),
  }),
}))

vi.mock('@/utils/format', () => ({
  getBrowserTimeZone: () => 'UTC',
  formatReasoningEffort: (value: string | null | undefined) => value ?? '-',
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const replaceRoute = vi.fn()
let currentRoute = reactive({ path: '/admin/usage', query: routeQuery, hash: '' })
vi.mock('vue-router', async importOriginal => ({
  ...await importOriginal<typeof import('vue-router')>(),
  useRoute: () => currentRoute,
  useRouter: () => ({ replace: replaceRoute })
}))

const AppLayoutStub = { template: '<div><slot /></div>' }
const UsageFiltersStub = defineComponent({
  setup(_, { expose }) {
    const userKeyword = ref('')
    let userSearchRevision = 0
    const setUserKeyword = (email: string) => {
      userSearchRevision += 1
      userKeyword.value = email
    }
    expose({
      getUserSearchRevision: () => userSearchRevision,
      setUserKeyword,
      simulateUserInput: setUserKeyword,
    })
    return { userKeyword }
  },
  template: '<div><span data-test="user-filter-label">{{ userKeyword }}</span><slot name="after-reset" /></div>',
})
const UsageTableStub = {
  props: ['columns'],
  emits: ['userClick'],
  template: '<div data-test="usage-table"><button class="user-click" @click="$emit(\'userClick\', 2)">user</button></div>',
}
const UserTokenRankingStub = {
  emits: ['select-user'],
  template: '<div data-test="ranking"><button class="pick-user" @click="$emit(\'select-user\', 5, \'rank@test.com\')">pick</button></div>',
}
const ModelDistributionChartStub = {
  props: ['metric'],
  emits: ['update:metric'],
  template: `
    <div data-test="model-chart">
      <span class="metric">{{ metric }}</span>
      <button class="switch-metric" @click="$emit('update:metric', 'actual_cost')">switch</button>
    </div>
  `,
}
const GroupDistributionChartStub = {
  props: ['metric'],
  emits: ['update:metric'],
  template: `
    <div data-test="group-chart">
      <span class="metric">{{ metric }}</span>
      <button class="switch-metric" @click="$emit('update:metric', 'actual_cost')">switch</button>
    </div>
  `,
}

const mountRouteFilteredUsageView = () => mount(UsageView, {
  global: { stubs: {
    AppLayout: AppLayoutStub, RouterLink: true, UsageStatsCards: true, UsageFilters: UsageFiltersStub,
    UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
    UserBalanceHistoryModal: true, Pagination: true, Select: true,
    DateRangePicker: true, Icon: true, TokenUsageTrend: true,
    ModelDistributionChart: true, GroupDistributionChart: true,
    EndpointDistributionChart: true, UserTokenRanking: true,
  } },
})

describe('admin UsageView route filters', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    currentRoute = reactive({ path: '/admin/usage', query: routeQuery, hash: '' })
    replaceRoute.mockReset().mockImplementation(async ({ query }) => { currentRoute.query = query })
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
    getById.mockReset()
  })

  afterEach(() => {
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    vi.useRealTimers()
  })

  it('marks the fast list total as a lower bound and clears it on the last page', async () => {
    list.mockResolvedValueOnce({ items: [], total: 21, pages: 2, total_is_lower_bound: true })
      .mockResolvedValueOnce({ items: [], total: 37, pages: 2 })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const pagination = wrapper.getComponent({ name: 'Pagination' })
    expect(pagination.props('totalIsLowerBound')).toBe(true)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ exact_total: false }), expect.anything())
    expect(list.mock.lastCall?.[1]).toEqual({ signal: expect.any(AbortSignal), view: 'summary' })

    pagination.vm.$emit('update:page', 2)
    await flushPromises()
    expect(pagination.props('total')).toBe(37)
    expect(pagination.props('totalIsLowerBound')).toBe(false)
  })

  it('uses compact exact pages on refresh and checks their candidate revision', async () => {
    routeQuery.request_lookup = 'fixture'
    const row = { id: 1, request_id: 'fixture', request_match: 'client', account: { id: 2, name: 'label' } }
    const page = { items: [row], page: 1, total: 1, request_match_revision: 'initial' }
    list.mockResolvedValueOnce(page).mockResolvedValueOnce({ ...page, request_match_revision: 'changed' })
    const wrapper = mountRouteFilteredUsageView()
    try {
      await flushPromises()
      const panel = wrapper.getComponent({ name: 'UsageLivePanel' })
      expect(panel.props('history')).toEqual([row])
      expect(panel.props('params')).not.toHaveProperty('view')
      expect(list.mock.lastCall?.[1].view).toBe('summary')
      const { signal } = new AbortController()
      const refreshed = await panel.props('readPage')(signal)
      expect(list.mock.lastCall?.[0]).toEqual(panel.props('params'))
      expect(list.mock.lastCall?.[0]).toMatchObject({ request_lookup: 'fixture', page: 1 })
      expect(list.mock.lastCall?.[1]).toEqual({ signal, view: 'summary' })
      expect(list.mock.lastCall?.[1].signal).toBe(signal)
      panel.vm.$emit('refresh', refreshed)
      await flushPromises()
      expect(wrapper.get('[role="alert"]').text()).toContain('matchChanged')
      expect(panel.props('history')).toEqual([])
    } finally {
      wrapper.unmount()
    }
  })

  it('keeps linked record details full even with an exact request filter', async () => {
    Object.assign(routeQuery, { usage_log_id: '42', request_lookup: 'fixture' })
    const wrapper = mountRouteFilteredUsageView()
    try {
      await flushPromises()
      expect(list).toHaveBeenCalledTimes(1)
      expect(list.mock.lastCall?.[0]).toMatchObject({ usage_log_id: '42', request_lookup: 'fixture' })
      expect(list.mock.lastCall?.[0]).not.toHaveProperty('view')
      expect(list.mock.lastCall?.[1]).toEqual({ signal: expect.any(AbortSignal) })
      expect(wrapper.find('[data-testid="usage-live"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('shows the routed user while applying user_id to usage requests', async () => {
    routeQuery.user_id = '42'
    getById.mockResolvedValue({ id: 42, email: 'route-user@test.com' })

    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    expect(getById).toHaveBeenCalledWith(42, true)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 42 }), expect.anything())
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('route-user@test.com')
  })

  it('replaces route filters, page and labels together, then clears them when returning to the bare URL', async () => {
    Object.assign(routeQuery, {
      user_id: '42', account_id: '7', group_id: '6', api_key_id: '8',
      start_date: '2025-01-01', end_date: '2025-01-05'
    })
    let resolveOld!: (user: { email: string }) => void
    getById.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
      .mockResolvedValueOnce({ email: 'current' })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const initial = { user_id: 42, account_id: 7, group_id: 6, api_key_id: 8, start_date: '2025-01-01', end_date: '2025-01-05' }
    for (const api of [list, getStats, getModelStats, getSnapshotV2]) {
      expect(api.mock.calls[0][0]).toMatchObject(initial)
    }
    expect(getSnapshotV2.mock.calls[0][0].granularity).toBe('day')
    const vm = wrapper.vm as any
    vm.pagination.page = 3
    vm.filters.model = 'previous'
    vm.filters.billing_mode = 'image'
    currentRoute.query = { user_id: '84' }
    await flushPromises()
    resolveOld({ email: 'outdated' })
    await flushPromises()
    expect(wrapper.get('[data-test="user-filter-label"]').text()).toBe('current')
    expect(list.mock.calls[1][0].page).toBe(1)
    for (const api of [list, getStats, getModelStats, getSnapshotV2]) {
      const params = api.mock.calls[1][0]
      expect(params.user_id).toBe(84)
      for (const field of ['account_id', 'api_key_id', 'group_id', 'model', 'billing_mode']) {
        expect(params[field]).toBeUndefined()
      }
      expect(params.start_date).toBe(formatLocalDate(new Date(Date.now() - 86400000)))
      expect(params.end_date).toBe(formatLocalDate(new Date()))
    }
    currentRoute.query = {}
    await flushPromises()
    expect(wrapper.get('[data-test="user-filter-label"]').text()).toBe('')
    expect(vm.breakdownFilters).toEqual({})
    for (const api of [list, getStats, getModelStats, getSnapshotV2]) {
      expect(api).toHaveBeenCalledTimes(3)
      expect(api.mock.calls[2][0].user_id).toBeUndefined()
    }
    expect(replaceRoute).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('clears displayed amounts immediately and rejects old responses after a second switch', async () => {
    routeQuery.user_id = '1'
    list.mockResolvedValueOnce({ items: [{ id: 1 }], total: 1 })
    getStats.mockResolvedValueOnce({ total_actual_cost: 1 })
    getSnapshotV2.mockResolvedValueOnce({ trend: [{ date: 'previous' }] })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const vm = wrapper.vm as any
    expect(vm.usageStats.total_actual_cost).toBe(1)
    let finish!: () => void
    const pending = new Promise<void>(resolve => { finish = resolve })
    list.mockReturnValueOnce(pending.then(() => ({ items: [{ id: 2 }], total: 1 })))
    getStats.mockReturnValueOnce(pending.then(() => ({ total_actual_cost: 2 })))
    getSnapshotV2.mockReturnValueOnce(pending.then(() => ({ trend: [{ date: 'stale' }] })))
    currentRoute.query = { user_id: '2' }
    await flushPromises()
    expect(vm.usageStats).toBeNull()
    expect(vm.usageLogs).toEqual([])
    expect(vm.trendData).toEqual([])
    currentRoute.query = {}
    await flushPromises()
    finish()
    await flushPromises()
    expect(list.mock.calls[1][1].signal.aborted).toBe(true)
    expect(vm.usageStats.total_actual_cost).toBe(0)
    expect(vm.usageLogs).toEqual([])
    expect(vm.trendData).toEqual([])
    wrapper.unmount()
  })

  it('clears superseded link fields without dropping local filters or repeating requests', async () => {
    Object.assign(routeQuery, { user_id: '42', api_key_id: '10', start_date: '2025-01-01', other: 'keep' })
    currentRoute.hash = '#details'
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const vm = wrapper.vm as any
    vm.filters.user_id = undefined
    vm.filters.api_key_id = undefined
    vm.filters.model = 'chosen'
    wrapper.getComponent(UsageFiltersStub).vm.$emit('change')
    await flushPromises()
    expect(currentRoute.query).toEqual({ start_date: '2025-01-01', other: 'keep' })
    expect(vm.filters.model).toBe('chosen')
    expect(list).toHaveBeenCalledTimes(2)
    wrapper.getComponent(UsageFiltersStub).vm.$emit('reset')
    await flushPromises()
    expect(replaceRoute).toHaveBeenLastCalledWith({ query: { other: 'keep' }, hash: '#details' })
    expect(list).toHaveBeenCalledTimes(3)
    expect(list.mock.calls[2][0].model).toBeUndefined()
    expect(wrapper.get('[data-test="user-filter-label"]').text()).toBe('')
    wrapper.unmount()
  })

  it('ignores invalid IDs and dates and does not refetch on navigation away', async () => {
    Object.assign(routeQuery, {
      user_id: '1e2', account_id: '0', group_id: '-2', api_key_id: '9007199254740993',
      start_date: '2025-02-29', end_date: 'invalid'
    })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    expect(getById).not.toHaveBeenCalled()
    expect((wrapper.vm as any).breakdownFilters).toEqual({})
    expect(wrapper.find('[data-testid="usage-live"]').exists()).toBe(false)
    expect(list.mock.calls[0][0].start_date).toBe(formatLocalDate(new Date(Date.now() - 86400000)))
    currentRoute.path = '/admin/users'
    currentRoute.query = {}
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('does not apply a stale routed user label after user_id changes', async () => {
    routeQuery.user_id = '42'
    let resolveLookup!: (user: { id: number; email: string }) => void
    getById.mockReturnValue(new Promise((resolve) => { resolveLookup = resolve }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.vm as any).filters.user_id = 84
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).setUserKeyword('current-user@test.com')

    resolveLookup({ id: 42, email: 'stale-user@test.com' })
    await flushPromises()

    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('current-user@test.com')
  })

  it('does not overwrite newer user input when the routed user lookup succeeds', async () => {
    routeQuery.user_id = '42'
    let resolveLookup!: (user: { id: number; email: string }) => void
    getById.mockReturnValue(new Promise((resolve) => { resolveLookup = resolve }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).simulateUserInput('new-search@test.com')

    resolveLookup({ id: 42, email: 'route-user@test.com' })
    await flushPromises()

    expect((wrapper.vm as any).filters.user_id).toBe(42)
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('new-search@test.com')
  })

  it('does not overwrite newer user input when the routed user lookup fails', async () => {
    routeQuery.user_id = '42'
    let rejectLookup!: (error: Error) => void
    getById.mockReturnValue(new Promise((_, reject) => { rejectLookup = reject }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).simulateUserInput('new-search@test.com')

    rejectLookup(new Error('lookup failed'))
    await flushPromises()

    expect((wrapper.vm as any).filters.user_id).toBe(42)
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('new-search@test.com')
  })

  it('shows the routed user ID when its label lookup fails', async () => {
    routeQuery.user_id = '42'
    getById.mockRejectedValue(new Error('lookup failed'))

    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 42 }), expect.anything())
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('42')
  })
})

describe('admin UsageView native compaction filter', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('propagates the filter to list/stats/model/snapshot requests and clears it on reset', async () => {
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()

    list.mockClear()
    getStats.mockClear()
    getModelStats.mockClear()
    getSnapshotV2.mockClear()

    ;(wrapper.vm as any).filters.native_compaction_v2 = true
    ;(wrapper.vm as any).applyFilters()
    await flushPromises()

    expect((wrapper.vm as any).breakdownFilters.native_compaction_v2).toBe(true)
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: true }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getModelStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))

    list.mockClear()
    getStats.mockClear()
    getModelStats.mockClear()
    getSnapshotV2.mockClear()

    ;(wrapper.vm as any).resetFilters()
    await flushPromises()

    expect((wrapper.vm as any).filters.native_compaction_v2).toBeNull()
    expect((wrapper.vm as any).breakdownFilters).not.toHaveProperty('native_compaction_v2')
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: null }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getModelStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
  })
})

describe('admin UsageView charts', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getById.mockReset()
    getModelStats.mockReset()

    list.mockResolvedValue({
      items: [],
      total: 0,
      pages: 0,
    })
    getStats.mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({
      trend: [],
      models: [],
      groups: [],
    })
    getModelStats.mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps existing stats on a refresh failure and retries only the failed summary', async () => {
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const summary = wrapper.getComponent({ name: 'UsageStatsCards' })
    const previous = summary.props('stats')
    getStats.mockRejectedValueOnce(new Error('summary unavailable'))
    wrapper.vm.refreshData()
    await flushPromises()
    expect(summary.props('stats')).toBe(previous)
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.dashboard.sectionRefreshFailed')
    await wrapper.getComponent(SourcesAdminLoadError).get('button').trigger('click')
    await flushPromises()
    expect(getStats).toHaveBeenCalledTimes(3)
    expect(getStats).toHaveBeenLastCalledWith(expect.objectContaining({ nocache: 1 }))
    expect(list).toHaveBeenCalledTimes(2)
    expect(getSnapshotV2).toHaveBeenCalledTimes(2)
    expect(getModelStats).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows loading throughout the initial delay and only shows empty charts after the snapshot arrives', async () => {
    const wrapper = mountRouteFilteredUsageView()
    const groups = wrapper.getComponent({ name: 'GroupDistributionChart' })
    const trend = wrapper.getComponent({ name: 'TokenUsageTrend' })
    expect(groups.props('loading')).toBe(true)
    expect(trend.props('loading')).toBe(true)
    vi.advanceTimersByTime(119)
    await flushPromises()
    expect(getSnapshotV2).not.toHaveBeenCalled()
    expect(groups.props('loading')).toBe(true)
    expect(trend.props('loading')).toBe(true)
    vi.advanceTimersByTime(1)
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    await flushPromises()
    expect(groups.props()).toMatchObject({ loading: false, groupStats: [] })
    expect(trend.props()).toMatchObject({ loading: false, trendData: [] })
    wrapper.unmount()
  })

  it('cancels the delayed snapshot when leaving or refreshing before it fires', async () => {
    const leaving = mountRouteFilteredUsageView()
    leaving.unmount()
    const wrapper = mountRouteFilteredUsageView()
    wrapper.vm.refreshData()
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props('loading')).toBe(true)
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(120)
    await flushPromises()
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('shows loading when changing granularity even if the previous snapshot had data', async () => {
    getSnapshotV2.mockResolvedValueOnce({ groups: [{ group_name: 'A' }], trend: [{ date: 'today' }] })
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const granularity = wrapper.getComponent({ name: 'Select' })
    const next = granularity.props('modelValue') === 'hour' ? 'day' : 'hour'
    let finish!: () => void
    const pending = new Promise<void>(resolve => { finish = resolve })
    getSnapshotV2.mockReturnValueOnce(pending.then(() => ({ groups: [], trend: [] })))
    granularity.vm.$emit('update:modelValue', next)
    granularity.vm.$emit('change', next)
    await flushPromises()
    expect(getSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ granularity: next }))
    expect(wrapper.getComponent({ name: 'GroupDistributionChart' }).props('loading')).toBe(true)
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props('loading')).toBe(true)
    finish()
    await flushPromises()
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props()).toMatchObject({ loading: false, trendData: [] })
    wrapper.unmount()
  })

  it('keeps rendered chart data visible during refresh and accepts new or empty results', async () => {
    const models = [{ model: 'A', total_tokens: 10 }]
    const endpoints = [{ endpoint: 'test', total_tokens: 0 }]
    const snapshot = { groups: [{ group_name: 'A', total_tokens: 0 }], trend: [{ date: 'today', total_tokens: 0 }] }
    getModelStats.mockResolvedValueOnce({ models })
    getStats.mockResolvedValueOnce({ endpoints })
    getSnapshotV2.mockResolvedValueOnce(snapshot)
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const model = wrapper.getComponent({ name: 'ModelDistributionChart' })
    const endpoint = wrapper.getComponent({ name: 'EndpointDistributionChart' })
    const groups = wrapper.getComponent({ name: 'GroupDistributionChart' })
    const trend = wrapper.getComponent({ name: 'TokenUsageTrend' })
    const nextModels = [{ model: 'B', total_tokens: 20 }]
    let finishRefresh!: () => void
    const pending = new Promise<void>(resolve => { finishRefresh = resolve })
    getModelStats.mockReturnValueOnce(pending.then(() => ({ models: nextModels })))
    getStats.mockReturnValueOnce(pending.then(() => ({ endpoints: [] })))
    getSnapshotV2.mockReturnValueOnce(pending.then(() => ({ groups: [], trend: [] })))
    wrapper.vm.refreshData()
    await flushPromises()
    expect(model.props()).toMatchObject({ loading: false, modelStats: models })
    expect(endpoint.props()).toMatchObject({ loading: false, endpointStats: endpoints })
    expect(groups.props()).toMatchObject({ loading: false, groupStats: snapshot.groups })
    expect(trend.props()).toMatchObject({ loading: false, trendData: snapshot.trend })

    finishRefresh()
    await flushPromises()
    expect(model.props('modelStats')).toEqual(nextModels)
    expect(endpoint.props('endpointStats')).toEqual([])
    expect(groups.props('groupStats')).toEqual([])
    expect(trend.props('trendData')).toEqual([])
    wrapper.unmount()
  })

  it('keeps model and group metric toggles independent without refetching chart data', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub, RouterLink: true,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: true,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: ModelDistributionChartStub,
          GroupDistributionChart: GroupDistributionChartStub,
          UserTokenRanking: true,
        },
      },
    })

    vi.advanceTimersByTime(120)
    await flushPromises()

    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    const now = new Date()
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({
      start_date: formatLocalDate(yesterday),
      end_date: formatLocalDate(now),
      granularity: 'hour'
    }))

    const modelChart = wrapper.find('[data-test="model-chart"]')
    const groupChart = wrapper.find('[data-test="group-chart"]')

    expect(modelChart.find('.metric').text()).toBe('tokens')
    expect(groupChart.find('.metric').text()).toBe('tokens')

    await modelChart.find('.switch-metric').trigger('click')
    await flushPromises()

    expect(modelChart.find('.metric').text()).toBe('actual_cost')
    expect(groupChart.find('.metric').text()).toBe('tokens')
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)

    await groupChart.find('.switch-metric').trigger('click')
    await flushPromises()

    expect(modelChart.find('.metric').text()).toBe('actual_cost')
    expect(groupChart.find('.metric').text()).toBe('actual_cost')
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
  })
})

describe('admin UsageView request ID column visibility', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.mocked(localStorage.getItem).mockReset().mockReturnValue(null)
    vi.mocked(localStorage.setItem).mockReset()
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps request ID hidden by default and allows enabling it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub, RouterLink: true,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'request_id' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const requestIdToggle = wrapper.findAll('button').find((button) => button.text() === 'Request ID')
    expect(requestIdToggle).toBeDefined()
    await requestIdToggle!.trigger('click')

    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'request_id', label: 'Request ID' })]),
    )
    expect(localStorage.setItem).toHaveBeenCalledWith(
      'usage-hidden-columns-version',
      'upstream-request-id-hidden-by-default',
    )
  })

  it('keeps upstream ID hidden by default and allows enabling it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub, RouterLink: true,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'upstream_request_id' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const upstreamToggle = wrapper.findAll('button').find((button) => button.text() === 'Upstream ID')
    expect(upstreamToggle).toBeDefined()
    await upstreamToggle!.trigger('click')

    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'upstream_request_id', label: 'Upstream ID' })]),
    )
  })

  it('shows username column by default and allows hiding it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub, RouterLink: true,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'username', label: 'Username' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const usernameToggle = wrapper.get('[data-testid="usage-column-toggle-username"]')
    await usernameToggle.trigger('click')

    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'username' })]),
    )
  })
})

describe('admin UsageView handleUserClick', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getById.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('opens user via include_deleted when clicking a usage row user', async () => {
    getById.mockResolvedValue({ id: 2, email: 'd@test.com', deleted_at: '2026-05-28T00:00:00Z' })

    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub, RouterLink: true,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })

    vi.advanceTimersByTime(120)
    await flushPromises()

    await wrapper.find('[data-test="usage-table"] .user-click').trigger('click')
    await flushPromises()

    expect(getById).toHaveBeenCalledWith(2, true)
  })
})

describe('admin UsageView errors tab filter forwarding', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getModelStats.mockReset()
    listErrorLogs.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockResolvedValue({ models: [] })
    listErrorLogs.mockResolvedValue({ items: [], total: 0, pages: 0 })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('retries only the visible failed list and ignores stale errors after a filter change', async () => {
    list.mockRejectedValueOnce(new Error('temporarily unavailable'))
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.usage.failedToLoad')
    await wrapper.getComponent(SourcesAdminLoadError).get('button').trigger('click')
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(2)
    expect(getStats).toHaveBeenCalledTimes(1)
    expect(listErrorLogs).not.toHaveBeenCalled()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)

    let reject!: (reason: Error) => void
    listErrorLogs.mockReturnValueOnce(new Promise((_, fail) => { reject = fail }))
    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    await tabs[1].trigger('click')
    await tabs[0].trigger('click')
    wrapper.getComponent(UsageFiltersStub).vm.$emit('change')
    await flushPromises()
    reject(new Error('obsolete'))
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)

    listErrorLogs.mockRejectedValueOnce(new Error('unavailable'))
    await tabs[1].trigger('click')
    await flushPromises()
    expect(tabs[1].attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[role="alert"]').text()).toBe('usage.errors.failedToLoad')
    await wrapper.getComponent(SourcesAdminLoadError).get('button').trigger('click')
    await flushPromises()
    expect(listErrorLogs).toHaveBeenCalledTimes(3)
    expect(list).toHaveBeenCalledTimes(3)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('forwards model/account_id/group_id to listErrorLogs on the errors tab', async () => {
    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, RouterLink: true, UsageStatsCards: true, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, AuditLogModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: true, GroupDistributionChart: true, EndpointDistributionChart: true,
        UserTokenRanking: true, OpsErrorLogTable: true, OpsErrorDetailModal: true,
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()

    // 模拟用户在过滤器里选择了模型/账户/分组
    const vm = wrapper.vm as any
    vm.filters.model = 'gpt-5.3-codex'
    vm.filters.account_id = 7
    vm.filters.group_id = 3
    await flushPromises()

    // 切换到「错误请求」标签（第二个 tab 按钮）触发 loadAdminErrors
    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    await tabs[1].trigger('click')
    await flushPromises()

    expect(listErrorLogs).toHaveBeenCalledWith(expect.objectContaining({
      view: 'all',
      model: 'gpt-5.3-codex',
      account_id: 7,
      group_id: 3,
    }))
  })
})

describe('admin UsageView ranking tab', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getModelStats.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('mounts ranking lazily and drill-down sets user filter then jumps back to usage tab', async () => {
    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, RouterLink: true, UsageStatsCards: true, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: true, GroupDistributionChart: true, EndpointDistributionChart: true,
        UserTokenRanking: UserTokenRankingStub, OpsErrorLogTable: true, OpsErrorDetailModal: true,
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()

    // 懒挂载:切到排行 tab 前不渲染
    expect(wrapper.find('[data-test="ranking"]').exists()).toBe(false)

    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    expect(tabs).toHaveLength(3)
    await tabs[2].trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="ranking"]').exists()).toBe(true)

    // 下钻:设置 user_id、切回用量明细 tab 并按新筛选重新拉取列表
    list.mockClear()
    await wrapper.find('[data-test="ranking"] .pick-user').trigger('click')
    await flushPromises()

    expect((wrapper.vm as any).activeTab).toBe('usage')
    expect((wrapper.vm as any).filters.user_id).toBe(5)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 5 }), expect.anything())
  })
})

describe('admin UsageView Excel export', () => {
	beforeEach(() => {
		vi.useFakeTimers()
		auth.user = { id: 4, role: 'admin', status: 'active' }
		auth.isAdmin = true
		auth.isAuthenticated = true
		auth.token = 'fixture-session'
		showExportError.mockClear()
		const stored = JSON.stringify(auth.user)
		vi.mocked(localStorage.getItem).mockImplementation(key =>
			key === 'auth_user' ? stored : key === 'auth_token' ? 'fixture-session' : null)
		list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
		exportList.mockReset().mockResolvedValue({
			items: [{
				id: 1,
				created_at: '2026-08-04T00:00:00Z',
				user: { id: 7, email: 'alice@test.com', username: 'Alice' },
				model: 'gpt-5.6-sol',
				upstream_model: 'gpt-5.5',
				upstream_response_model: 'gpt-5.4',
				upstream_model_mismatch: true,
				request_type: 'sync',
				input_tokens: 1,
				output_tokens: 1,
				cache_read_tokens: 0,
				cache_creation_tokens: 0,
				duration_ms: 10,
			}],
			total: 1,
			pages: 1,
		})
		getStats.mockReset().mockResolvedValue({
			total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
			total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
		})
		getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
		getModelStats.mockReset().mockResolvedValue({ models: [] })
		aoaToSheet.mockClear()
		sheetAddAoa.mockClear()
		saveAs.mockClear()
		xlsxWrite.mockClear()
	})

	afterEach(() => {
		vi.useRealTimers()
	})

	it.each([
		['complete', 2, 102, 2, true],
		['missing row despite exact count', 1, 102, 2, false],
		['early end after a weaker lower bound', 1, 101, 2, false],
		['skipped page', 2, 102, 3, false],
		['contradictory larger exact count', 3, 103, 2, false],
	] as const)('checks a sixth-page total against the whole exact workbook: %s', async (_name, length, total, number, valid) => {
		const previous = currentRoute
		currentRoute = reactive({ path: '/admin/usage', query: { request_lookup: 'fixture' }, hash: '' })
		const revision = { request_match_revision: 'stable' }
		const rows = Array.from({ length: 103 }, (_, id) => ({ id: id + 1, model: 'fixture' }))
		list.mockImplementation(async ({ page, page_size }) => {
			const end = Math.min(102, page * page_size)
			const more = end < 102
			return { ...revision, page, page_size, items: rows.slice((page - 1) * page_size, end),
				total: more ? end + 1 : end, total_is_lower_bound: more }
		})
		exportList.mockResolvedValueOnce({ ...revision, items: rows.slice(0, 100), page: 1, total: 101, total_is_lower_bound: true })
			.mockResolvedValueOnce({ ...revision, items: rows.slice(100, 100 + length), page: number, total })
		const wrapper = mountRouteFilteredUsageView()
		try {
			await flushPromises()
			const vm = wrapper.vm as any
			for (let page = 2; page <= 6; page++) {
				vm.handlePageChange(page)
				await flushPromises()
			}
			expect(list.mock.lastCall?.[0]).toMatchObject({ page: 6, page_size: 20 })
			expect(vm.pagination.total).toBe(102)
			// Returning to an earlier lookahead page must not forget the exact total.
			if (total === 101) {
				vm.handlePageChange(1)
				await flushPromises()
				expect(vm.pagination.totalIsLowerBound).toBe(true)
			}
			await vm.exportToExcel()
			expect(exportList.mock.calls.map(([params]) => [params.page, params.page_size])).toEqual([[1, 100], [2, 100]])
			expect(saveAs).toHaveBeenCalledTimes(valid ? 1 : 0)
			if (valid) {
				expect(sheetAddAoa.mock.calls.flatMap(call => call[1])).toHaveLength(102)
				expect(vm.exportProgress.total).toBe(102)
				expect(showExportError).not.toHaveBeenCalled()
			} else {
				expect(showExportError).toHaveBeenCalledWith('exportIncomplete')
			}
		} finally {
			wrapper.unmount()
			currentRoute = previous
		}
	})

	it('exports every exact match when fast pagination reports only one extra row', async () => {
		const previous = currentRoute
		currentRoute = reactive({ path: '/admin/usage', query: { request_lookup: 'msg_fixture', user_id: '7' }, hash: '' })
		const revision = { request_match_revision: 'fixture-stable', request_match_coverage: 'usage' }
		list.mockResolvedValueOnce({ ...revision, items: [], total: 21, total_is_lower_bound: true })
		const wrapper = mountRouteFilteredUsageView()
		try {
			await flushPromises()
			const full = Array.from({ length: 100 }, () => ({ request_id: 'msg_fixture', model: 'demo' }))
			exportList.mockResolvedValueOnce({ ...revision, items: full, total: 101, total_is_lower_bound: true })
				.mockResolvedValueOnce({ ...revision, items: full, total: 201, total_is_lower_bound: true })
				.mockResolvedValueOnce({ ...revision, items: full.slice(0, 1), total: 201 })
			await (wrapper.vm as any).exportToExcel()
			expect(exportList.mock.calls.map(([params]) => params.page)).toEqual([1, 2, 3])
			for (const [params, options] of exportList.mock.calls) {
				expect(options).not.toHaveProperty('view')
				expect(options.signal).toBeInstanceOf(AbortSignal)
				expect(params).not.toHaveProperty('view')
				expect(params.request_lookup).toBe('msg_fixture')
				expect(params).not.toHaveProperty('user_id')
				expect(params).not.toHaveProperty('start_date')
			}
			expect(saveAs).toHaveBeenCalledWith(expect.any(Blob), 'usage_lookup.xlsx')
		} finally {
			wrapper.unmount()
			currentRoute = previous
		}
	})

	it.each([
		[{ request_match_revision: 'fixture-changed' }, 'matchChanged'],
		[{ request_match_revision: 'fixture-stable', request_match_coverage: 'usage_and_recent_diagnostics' }, 'matchChanged'],
		[{ request_match_revision: 'fixture-stable', request_match_incomplete: true }, 'matchIncomplete'],
		[{ request_match_revision: 'fixture-stable', items: [], total: 100 }, 'matchIncomplete'],
		[{}, 'matchUnverified'],
	])('aborts an unverified exact export on a later page %j', async (meta, expected) => {
		const previous = currentRoute
		currentRoute = reactive({ path: '/admin/usage', query: { request_lookup: 'fixture' }, hash: '' })
		const stable = { request_match_revision: 'fixture-stable' }
		const full = Array.from({ length: 100 }, () => ({ model: 'demo' }))
		list.mockResolvedValueOnce({ ...stable, items: full.slice(0, 20), total: 21, total_is_lower_bound: true })
		exportList.mockResolvedValueOnce({ ...stable, items: full, total: 101, total_is_lower_bound: true })
			.mockResolvedValueOnce({ items: [full[0]], total: 101, ...meta })
		const wrapper = mountRouteFilteredUsageView()
		try {
			await flushPromises()
			await (wrapper.vm as any).exportToExcel()
			expect(exportList).toHaveBeenCalledTimes(2)
			expect(sheetAddAoa).toHaveBeenCalledTimes(1)
			expect(xlsxWrite).not.toHaveBeenCalled()
			expect(saveAs).not.toHaveBeenCalled()
			expect(showExportError).toHaveBeenCalledWith('exportIncomplete')
			expect(wrapper.get('[role="alert"]').text()).toContain(expected)
			expect(wrapper.html()).not.toContain('fixture-changed')
		} finally {
			wrapper.unmount()
			currentRoute = previous
		}
	})

	it.each(['role', 'storage', 'logout'])('invalidates an admin export immediately on %s change', async change => {
		const wrapper = mountRouteFilteredUsageView()
		try {
			await flushPromises()
			let finish!: (page: unknown) => void
			exportList.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
			const downloading = (wrapper.vm as any).exportToExcel()
			await flushPromises()
			const signal = exportList.mock.calls[0][1].signal
			expect(signal.aborted).toBe(false)
			if (change === 'role') auth.isAdmin = false
			else if (change === 'logout') auth.isAuthenticated = false
			else window.dispatchEvent(new StorageEvent('storage', {
				key: 'auth_user', newValue: JSON.stringify({ ...auth.user, role: 'user' }),
			}))
			expect(signal.aborted).toBe(true)
			auth.isAdmin = true
			auth.isAuthenticated = true
			finish({ items: [{ model: 'fixture' }], total: 1 })
			await downloading
			expect(showExportError).toHaveBeenCalledWith('exportIdentityChanged')
			expect(sheetAddAoa).not.toHaveBeenCalled()
			expect(saveAs).not.toHaveBeenCalled()
			expect((wrapper.vm as any).exporting).toBe(false)
		} finally {
			wrapper.unmount()
		}
	})

	it('rechecks permissions immediately before saving the generated workbook', async () => {
		const wrapper = mountRouteFilteredUsageView()
		try {
			await flushPromises()
			xlsxWrite.mockImplementationOnce(() => {
				auth.user.role = 'user'
				return new Uint8Array([1])
			})
			await (wrapper.vm as any).exportToExcel()
			expect(xlsxWrite).toHaveBeenCalledOnce()
			expect(showExportError).toHaveBeenCalledWith('exportIdentityChanged')
			expect(saveAs).not.toHaveBeenCalled()
		} finally {
			wrapper.unmount()
		}
	})

	it('freezes the export sort across pages and drops unsafe historic IDs', async () => {
		const wrapper = mountRouteFilteredUsageView()
		try {
			await flushPromises()
			const vm = wrapper.vm as any
			const row = { model: 'fixture', request_id: 'client:sk-fixture', upstream_request_id: 'invalid/header' }
			exportList.mockImplementationOnce(async () => {
				vm.handleSort('model', 'asc')
				return { items: Array.from({ length: 100 }, () => row), total: 101 }
			}).mockResolvedValueOnce({ items: [row], total: 101 })
			await vm.exportToExcel()
			expect(exportList).toHaveBeenCalledTimes(2)
			for (const [params] of exportList.mock.calls) {
				expect(params).toMatchObject({ sort_by: 'created_at', sort_order: 'desc' })
			}
			expect(JSON.stringify(sheetAddAoa.mock.calls)).not.toContain('sk-fixture')
			expect(JSON.stringify(sheetAddAoa.mock.calls)).not.toContain('invalid/header')
			expect(saveAs).toHaveBeenCalledOnce()
		} finally {
			wrapper.unmount()
		}
	})

	it('exports requested, sent, response, and mismatch as separate admin columns', async () => {
		const wrapper = mountRouteFilteredUsageView()
		vi.advanceTimersByTime(120)
		await flushPromises()
		;(wrapper.vm as any).filters.native_compaction_v2 = true

		await (wrapper.vm as any).exportToExcel()
		await flushPromises()

		expect(exportList).toHaveBeenCalledWith(
			expect.objectContaining({ native_compaction_v2: true }),
			expect.anything()
		)

		const headers = aoaToSheet.mock.calls[0][0][0]
		expect(headers.slice(1, 3)).toEqual(['User', 'Username'])
		expect(headers.slice(5, 9)).toEqual([
			'Requested model',
			'Sent upstream model',
			'Upstream response model',
			'Upstream model mismatch',
		])
		const row = sheetAddAoa.mock.calls[0][1][0]
		expect(row.slice(1, 3)).toEqual(['alice@test.com', 'Alice'])
		expect(row.slice(5, 9)).toEqual(['gpt-5.6-sol', 'gpt-5.5', 'gpt-5.4', 'Yes'])
		expect(saveAs).toHaveBeenCalledTimes(1)
	})

	it('exports numeric cost components for image and text-only requests', async () => {
		exportList.mockResolvedValueOnce({
			items: [
				{ input_cost: 0.001, image_input_cost: 0.020, image_output_cost: 0.120, total_cost: 0.141 },
				{ output_cost: 0.003, cache_read_cost: 0.002, cache_creation_cost: 0.004, total_cost: 0.009 },
			],
			total: 2,
		})
		const wrapper = mountRouteFilteredUsageView()
		await (wrapper.vm as any).exportToExcel()

		const headers = aoaToSheet.mock.calls[0][0][0]
		const rows = sheetAddAoa.mock.calls[0][1]
		const costColumns = [
			'admin.usage.inputCost', 'admin.usage.outputCost', 'usage.imageInputCost',
			'usage.imageOutputCost', 'admin.usage.cacheReadCost', 'admin.usage.cacheCreationCost',
		].map(header => headers.indexOf(header))
		expect(rows.map(row => costColumns.map(column => row[column]))).toEqual([
			[0.001, 0, 0.020, 0.120, 0, 0],
			[0, 0.003, 0, 0, 0.002, 0.004],
		])
	})
})
