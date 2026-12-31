import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'

import UsageView from '../UsageView.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import UsageTable from '@/components/admin/usage/UsageTable.vue'
import UsageLookupEmpty from '@/features/sources/usage-lookup/UsageLookupEmpty.vue'

const {
  query,
  inflight,
  getStats,
  getDashboardModels,
  getDashboardSnapshotV2,
  listMyErrorRequests,
  list,
  getAvailable,
  showError,
  showWarning,
  showSuccess,
  showInfo,
} = vi.hoisted(() => ({
  query: vi.fn(),
  inflight: vi.fn(),
  getStats: vi.fn(),
  getDashboardModels: vi.fn(),
  getDashboardSnapshotV2: vi.fn(),
  listMyErrorRequests: vi.fn(),
  list: vi.fn(),
  getAvailable: vi.fn(),
  showError: vi.fn(),
  showWarning: vi.fn(),
  showSuccess: vi.fn(),
  showInfo: vi.fn(),
}))

const messages: Record<string, string> = {
  inputLabel: 'Request ID',
  pause: 'Pause updates',
  search: 'Find',
  'admin.dashboard.timeRange': 'Time range',
  'admin.dashboard.granularity': 'Granularity',
  'admin.dashboard.day': 'Day',
  'admin.dashboard.hour': 'Hour',
  'admin.users.columnSettings': 'Columns',
  'admin.usage.group': 'Group',
  'admin.usage.billingType': 'Billing type',
  'admin.usage.billingMode': 'Billing mode',
  'admin.usage.allTypes': 'All types',
  'admin.usage.allBillingTypes': 'All billing types',
  'admin.usage.billingTypeBalance': 'Balance',
  'admin.usage.billingTypeSubscription': 'Subscription',
  'admin.usage.allBillingModes': 'All billing modes',
  'admin.usage.billingModeToken': 'Token',
  'admin.usage.billingModePerRequest': 'Per request',
  'admin.usage.billingModeImage': 'Image',
  'admin.usage.allGroups': 'All groups',
  'admin.usage.allModels': 'All models',
  'usage.allApiKeys': 'All API Keys',
  'usage.errors.allKeys': 'All API Keys',
  'usage.tabs.usage': 'Usage records',
  'usage.tabs.errors': 'Error records',
  'usage.apiKeyFilter': 'API Key',
  'usage.model': 'Model',
  'usage.type': 'Type',
  'usage.ws': 'WS',
  'usage.stream': 'Stream',
  'usage.sync': 'Sync',
  'usage.compactionFilter': 'Request Kind',
  'usage.allCompactionTypes': 'All Requests',
  'usage.compactionOnly': 'Compaction Only',
  'usage.exporting': 'Exporting',
  'usage.exportCsv': 'Export CSV',
  'usage.failedToLoad': 'Failed to load',
  'usage.noDataToExport': 'No data',
  'usage.preparingExport': 'Preparing export',
  'usage.exportSuccess': 'Export success',
  'usage.exportFailed': 'Export failed',
  'usage.exportRateLimited': 'Rate limited',
  'common.refresh': 'Refresh',
  'common.reset': 'Reset',
}

vi.mock('@/api', () => ({
  usageAPI: {
    query,
    inflight,
    getStats,
    getDashboardModels,
    getDashboardSnapshotV2,
    listMyErrorRequests,
  },
  keysAPI: {
    list,
  },
  userGroupsAPI: {
    getAvailable,
  },
}))

const appStoreState = vi.hoisted(() => ({
  cachedPublicSettings: { allow_user_view_error_requests: true } as Record<string, unknown>,
}))

const auth = reactive({ user: { id: 4, role: 'user', status: 'active' }, token: 'fixture-session', isAuthenticated: true, isAdmin: false })
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError, showWarning, showSuccess, showInfo,
    get cachedPublicSettings() {
      return appStoreState.cachedPublicSettings
    },
  }),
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

const simpleStub = { template: '<div><slot /></div>' }

const usageLog = {
  id: 1,
  user_id: 4,
  request_id: 'req-user-export',
  actual_cost: 0.092883,
  total_cost: 0.092883,
  rate_multiplier: 1,
  service_tier: 'priority',
  input_cost: 0.020285,
  output_cost: 0.00303,
  cache_creation_cost: 0.000001,
  cache_read_cost: 0.069568,
  input_tokens: 4057,
  output_tokens: 101,
  cache_creation_tokens: 4,
  cache_read_tokens: 278272,
  cache_creation_5m_tokens: 0,
  cache_creation_1h_tokens: 0,
  image_count: 0,
  image_size: null,
  first_token_ms: 12,
  duration_ms: 345,
  created_at: '2026-03-08T00:00:00Z',
  model: 'gpt-5.4',
  reasoning_effort: null,
  ip_address: '203.0.113.10',
  api_key: { name: 'demo-key' },
  billing_mode: 'token',
  request_type: 'sync',
  stream: false,
  native_compaction_v2: false,
}

function mountUsageView(attachTo?: HTMLElement, billingDate?: string) {
  return mount(UsageView, {
    props: { billingDate },
    attachTo,
    global: {
      stubs: {
        AppLayout: simpleStub,
        RouterLink: true,
        Pagination: true,
        PendingChargesNotice: true,
        Select: true,
        DateRangePicker: true,
        Icon: true,
        UsageStatsCards: { name: 'UsageStatsCards', props: ['stats', 'loading'], template: '<div />' },
        UsageTable: true,
        UserErrorRequestsTable: true,
        ModelDistributionChart: true,
        GroupDistributionChart: true,
        EndpointDistributionChart: true,
        TokenUsageTrend: true,
      },
    },
  })
}

enableAutoUnmount(afterEach)
describe('user UsageView', () => {
  beforeEach(() => {
    auth.user = { id: 4, role: 'user', status: 'active' }
    auth.isAuthenticated = true
    auth.isAdmin = false
    auth.token = 'fixture-session'
    localStorage.setItem('auth_user', JSON.stringify(auth.user))
    localStorage.setItem('auth_token', auth.token)
    query.mockReset()
    inflight.mockReset()
    getStats.mockReset()
    getDashboardModels.mockReset()
    getDashboardSnapshotV2.mockReset()
    listMyErrorRequests.mockReset()
    list.mockReset()
    getAvailable.mockReset()
    showError.mockReset()
    showWarning.mockReset()
    showSuccess.mockReset()
    showInfo.mockReset()

    query.mockResolvedValue({ items: [usageLog], total: 1, pages: 1 })
    getStats.mockResolvedValue({
      total_requests: 1,
      total_input_tokens: 10,
      total_output_tokens: 20,
      total_cache_tokens: 0,
      total_tokens: 30,
      total_cost: 0.1,
      total_actual_cost: 0.08,
      average_duration_ms: 12,
      endpoints: [],
      upstream_endpoints: [],
      endpoint_paths: [],
    })
    getDashboardModels.mockResolvedValue({
      models: [{ model: 'gpt-5.4', requests: 1, input_tokens: 10, output_tokens: 20, cache_creation_tokens: 0, cache_read_tokens: 0, total_tokens: 30, cost: 0.1, actual_cost: 0.08 }],
      start_date: '2026-03-08',
      end_date: '2026-03-08',
    })
    getDashboardSnapshotV2.mockResolvedValue({
      generated_at: '2026-03-08T00:00:00Z',
      start_date: '2026-03-08',
      end_date: '2026-03-08',
      granularity: 'hour',
      trend: [],
      groups: [],
    })
    listMyErrorRequests.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 })
    list.mockResolvedValue({ items: [{ id: 1, name: 'demo-key' }], total: 1, page: 1, page_size: 100, pages: 1 })
    getAvailable.mockResolvedValue([{ id: 1, name: 'default' }])
  })

  it('loads the billing day on the first query and updates it in place', async () => {
    const wrapper = mountUsageView(undefined, '2026-03-08')
    await flushPromises()
    expect(query.mock.calls[0][0]).toMatchObject({ start_date: '2026-03-08', end_date: '2026-03-08' })
    await wrapper.setProps({ billingDate: '2026-03-09' })
    await flushPromises()
    expect(query.mock.calls.at(-1)?.[0]).toMatchObject({ start_date: '2026-03-09', end_date: '2026-03-09' })
    wrapper.unmount()
  })

  it('keeps the current figures on a same-filter refresh until the new values arrive', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    const cards = wrapper.getComponent({ name: 'UsageStatsCards' })
    const first = cards.props('stats')
    let finish!: (value: unknown) => void
    getStats.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await wrapper.findAll('button').find(button => button.text() === 'Refresh')!.trigger('click')
    expect(cards.props('stats')).toBe(first)
    finish({ total_actual_cost: 0 })
    await flushPromises()
    expect(cards.props('stats').total_actual_cost).toBe(0)
    wrapper.unmount()
  })

  it('invalidates the summary when the key changes and recovers on refresh', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    const cards = () => wrapper.findComponent({ name: 'UsageStatsCards' })
    expect(cards().props('stats').total_actual_cost).toBe(0.08)

    let rejectStats!: (error: Error) => void
    getStats.mockReturnValueOnce(new Promise((_, reject) => { rejectStats = reject }))
    const select = wrapper.findAllComponents(Select).find((item) =>
      item.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    select.vm.$emit('update:modelValue', 1)
    select.vm.$emit('change', 1)
    await flushPromises()
    expect(cards().props()).toMatchObject({ stats: null, loading: true })

    rejectStats(new Error('timeout'))
    await flushPromises()
    expect(cards().props()).toMatchObject({ stats: null, loading: false })
    getStats.mockResolvedValueOnce({ total_actual_cost: 0 })
    await wrapper.findAll('button').find((button) => button.text() === 'Refresh')!.trigger('click')
    await flushPromises()
    expect(cards().props('stats').total_actual_cost).toBe(0)
    wrapper.unmount()
  })

  it('only accepts the current error page response and loading state', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    let resolveFirst!: (result: unknown) => void
    let rejectSecond!: (error: Error) => void
    let resolveLatest!: (result: unknown) => void
    listMyErrorRequests
      .mockReturnValueOnce(new Promise((resolve) => { resolveFirst = resolve }))
      .mockReturnValueOnce(new Promise((_, reject) => { rejectSecond = reject }))
      .mockReturnValueOnce(new Promise((resolve) => { resolveLatest = resolve }))
    await wrapper.findAll('button').find((button) => button.text() === 'Error records')!.trigger('click')
    const table = wrapper.getComponent({ name: 'UserErrorRequestsTable' })
    table.vm.$emit('update:page', 2)
    table.vm.$emit('update:page', 3)
    rejectSecond(new Error('obsolete request'))
    await flushPromises()
    expect(table.props('loading')).toBe(true)
    expect(showError).not.toHaveBeenCalled()

    resolveLatest({ items: [{ id: 3 }], total: 55 })
    await flushPromises()
    resolveFirst({ items: [{ id: 1 }], total: 10 })
    await flushPromises()
    expect(table.props()).toMatchObject({ rows: [{ id: 3 }], total: 55, loading: false })
    wrapper.unmount()
  })

  it('shows the original chart rows, expanded filters and actions above the records on first render', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    const sections = wrapper.findAll([
      'date-range-picker-stub', 'model-distribution-chart-stub', 'group-distribution-chart-stub',
      'endpoint-distribution-chart-stub', 'token-usage-trend-stub', 'pending-charges-notice-stub',
      '.input-label', 'button', 'usage-table-stub', 'pagination-stub',
    ].join(', '))
    expect(sections.map(section => section.text() || section.attributes('aria-label') || section.element.localName)).toEqual([
      'date-range-picker-stub', 'model-distribution-chart-stub', 'group-distribution-chart-stub',
      'endpoint-distribution-chart-stub', 'token-usage-trend-stub', 'pending-charges-notice-stub',
      'Request ID', 'Find', 'API Key', 'Model', 'Group', 'Type', 'Request Kind', 'Billing type', 'Billing mode',
      'Refresh', 'Reset', 'Columns', 'Export CSV', 'Usage records', 'Error records',
      'Pause updates', 'usage-table-stub', 'pagination-stub',
    ])
    expect(wrapper.findAll('.grid.lg\\:grid-cols-2')).toHaveLength(2)
    expect(wrapper.findAllComponents(Select).every(control => control.isVisible())).toBe(true)
    const filters = wrapper.findAllComponents(Select).filter(control => control.props('modelValue') === undefined)
    expect(filters.map(control => control.props('placeholder'))).toEqual(['All API Keys', 'All models', 'All groups', 'All types'])
    expect(wrapper.get('.tab-active').text()).toBe('Usage records')
    expect(listMyErrorRequests).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('scopes exact and prefix searches to filtered usage details, drops stale results and clears on reset', async () => {
    const view = mountUsageView()
    await flushPromises()
    const input = view.get<HTMLInputElement>('input[name="request_lookup"]')
    const form = view.get('form[role="search"]')
    expect(form.find('router-link-stub').exists()).toBe(false)
    expect(form.element.parentElement?.firstElementChild).toBe(form.element)
    const model = view.findAllComponents(Select).find(select => select.props('placeholder') === 'All models')!
    model.vm.$emit('update:modelValue', 'demo')
    model.vm.$emit('change')
    await flushPromises()
    query.mockClear()
    getStats.mockClear()
    let finish!: (value: unknown) => void
    query.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await input.setValue('=msg_demo_001')
    await form.trigger('submit')
    expect(query.mock.calls[0][0]).toMatchObject({
      request_id: 'msg_demo_001', page: 1, model: 'demo', start_date: expect.any(String), end_date: expect.any(String),
    })
    expect(query.mock.calls[0][0]).not.toHaveProperty('request_lookup')
    await input.setValue('^msg_demo')
    await form.trigger('submit')
    await flushPromises()
    expect(query.mock.calls[0][1].signal.aborted).toBe(true)
    finish({ items: [{ id: 99 }], total: 1 })
    await flushPromises()
    expect(view.getComponent(UsageTable).props('data')).toEqual([usageLog])
    expect(query.mock.lastCall?.[0]).toMatchObject({ request_prefix: 'msg_demo', model: 'demo' })
    expect(getStats).not.toHaveBeenCalled()
    await input.setValue('unsubmitted')
    ;(view.vm as any).handlePageChange(2)
    await flushPromises()
    expect(query.mock.lastCall?.[0]).toMatchObject({ request_prefix: 'msg_demo', page: 2 })
    await form.get('button[type="button"]').trigger('click')
    expect(query.mock.lastCall?.[0]).toMatchObject({ model: 'demo', page: 1 })
    expect(query.mock.lastCall?.[0]).not.toHaveProperty('request_prefix')
    await input.trigger('paste', { clipboardData: { getData: () => 'msg_demo_002' } })
    expect(query.mock.lastCall?.[0].request_id).toBe('msg_demo_002')
    await view.findAll('button').find(b => b.text() === 'Reset')!.trigger('click')
    expect(input.element.value).toBe('')
    expect(query.mock.lastCall?.[0]).not.toHaveProperty('request_id')
    expect(query.mock.lastCall?.[0]).not.toHaveProperty('model')
    view.unmount()
  })

  it.each([
    ['msg_fixture', 'messageHistory', { request_match_revision: 'verified' }, 'noPersonalMatch'],
    ['resp_fixture', 'responseHistory', { request_match_incomplete: true }, 'matchEmpty'],
  ])('explains personal lookup coverage only for the submitted ID %s', async (id, hint, meta, label) => {
    const view = mountUsageView()
    await flushPromises()
    const input = view.get('input[name="request_lookup"]')
    query.mockResolvedValueOnce({ items: [], total: 0, ...meta })
    await input.trigger('paste', { clipboardData: { getData: () => '=' + id } })
    await flushPromises()
    expect(query.mock.lastCall?.[0]).toMatchObject({ request_id: id, start_date: expect.any(String), end_date: expect.any(String) })
    const empty = view.getComponent(UsageLookupEmpty)
    for (const key of [hint, label, 'billingUnknown', 'billingId']) expect(empty.text()).toContain(key)
    expect(empty.find('router-link-stub').exists()).toBe(false)
    expect(empty.text()).not.toContain('noMatchHint')
    await input.setValue('local:another')
    expect(empty.text()).toContain(hint)
    await input.trigger('keydown.esc')
    await flushPromises()
    expect(view.findComponent(UsageLookupEmpty).exists()).toBe(false)
  })

  it('keeps live rows separate from history, drafts, errors, pending charges and CSV', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(2001, 0, 2, 14))
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private callback: (entries: { target: Element; isIntersecting: boolean }[]) => void) {}
      observe(target: Element) {
        if (target.matches('[data-testid="usage-live"]')) this.callback([{ target, isIntersecting: true }])
      }
      disconnect() {}
    })
    const time = new Date().toISOString()
    inflight.mockResolvedValue({
      available: true, as_of: time, truncated: false, items: [{
        stage: 'settling', live_id: 'live-only', api_key_id: 9, stream: true,
        model: 'inflight-model', request_id: 'req-user-live', started_at: time, updated_at: time,
      }],
    })
    const view = mountUsageView()
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    let content = ''
    vi.stubGlobal('URL', { createObjectURL: () => 'blob:usage-export', revokeObjectURL: vi.fn() })
    vi.stubGlobal('Blob', vi.fn((parts: string[]) => { content = parts.join('') }))
    try {
      await flushPromises()
      expect(inflight.mock.lastCall?.[0]).toEqual({})
      const form = view.get('form[role="search"]')
      await form.get('input[value="prefix"]').setValue()
      const input = form.get('input[name="request_lookup"]')
      await input.setValue('req-user')
      await form.trigger('submit')
      await flushPromises()
      expect(inflight.mock.lastCall?.[0]).toEqual({ request_prefix: 'req-user' })
      expect(view.get('[data-testid="usage-live"]').text()).toContain('inflight-model')
      expect(view.getComponent(UsageTable).props('data')).toEqual([usageLog])
      expect(view.get('pagination-stub').attributes('total')).toBe('1')
      expect(view.findAll('pending-charges-notice-stub')).toHaveLength(1)
      expect(getStats).toHaveBeenCalledTimes(1)
      const beforeRefresh = query.mock.calls.length
      const updated = { ...usageLog, api_key: { id: 9, name: 'updated-label' } }
      query.mockResolvedValueOnce({ items: [updated], page: 1, total: 1, pages: 1 })
      await vi.advanceTimersByTimeAsync(8000)
      expect(query).toHaveBeenCalledTimes(beforeRefresh + 1)
      expect(query.mock.lastCall?.[0]).toMatchObject({ page: 1, request_prefix: 'req-user' })
      expect(query.mock.lastCall?.[1]).toEqual({ signal: expect.any(AbortSignal), view: 'summary' })
      expect(inflight.mock.lastCall?.[0]).toEqual({ request_prefix: 'req-user' })
      expect(view.getComponent(UsageTable).props('data')).toEqual([updated])
      const count = inflight.mock.calls.length
      let finish!: (value: unknown) => void
      query.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      const download = (view.vm as any).exportToCSV()
      await vi.advanceTimersByTimeAsync(35000)
      expect(inflight).toHaveBeenCalledTimes(count)
      await input.setValue('unsubmitted')
      finish({ items: [usageLog], total: 1, pages: 1 })
      await download
      expect(content).toContain(usageLog.request_id)
      expect(content).not.toContain('inflight-model')
      expect(content).not.toContain('req-user-live')
      await vi.advanceTimersByTimeAsync(35000)
      expect(inflight).toHaveBeenCalledTimes(count)
      await view.findAll('.tab')[1].trigger('click')
      expect(view.find('[data-testid="usage-live"]').exists()).toBe(false)
      expect(listMyErrorRequests.mock.lastCall?.[0]).not.toHaveProperty('request_prefix')
      await view.findAll('.tab')[0].trigger('click')
      expect(view.get<HTMLInputElement>('[name="request_lookup"]').element.value).toBe('unsubmitted')
      const group = view.findAllComponents(Select).find(select => select.props('placeholder') === 'All groups')!
      group.vm.$emit('update:modelValue', 6)
      group.vm.$emit('change')
      await flushPromises()
      await view.get('[name="request_lookup"]').trigger('keydown.esc')
      await vi.advanceTimersByTimeAsync(35000)
      expect(inflight).toHaveBeenCalledTimes(count)
      expect(view.get('[data-testid="usage-live"]').text()).toContain('incompatible')
      expect(query.mock.lastCall?.[0].group_id).toBe(6)
    } finally {
      view.unmount()
      click.mockRestore()
      vi.unstubAllGlobals()
      vi.useRealTimers()
    }
  })

  it('does not widen invalid prefix requests and distinguishes no matches from failures', async () => {
    const view = mountUsageView()
    await flushPromises()
    const form = view.get('form[role="search"]')
    const input = form.get('input[name="request_lookup"]')
    query.mockClear()
    await input.setValue('^client:tiny')
    await form.trigger('submit')
    expect(form.get('[role="alert"]').text()).toBe('shortPrefix')
    expect(query).not.toHaveBeenCalled()
    view.getComponent(DateRangePicker).vm.$emit('change', { startDate: '2025-01-01', endDate: '2025-01-08' })
    await flushPromises()
    query.mockClear()
    await input.setValue('^msg_demo')
    await form.trigger('submit')
    expect(form.get('[role="alert"]').text()).toBe('prefixRange')
    expect(query).not.toHaveBeenCalled()
    query.mockResolvedValueOnce({ items: [], total: 0 })
    view.getComponent(DateRangePicker).vm.$emit('change', { startDate: '2025-01-01', endDate: '2025-01-07' })
    await flushPromises()
    expect(view.text()).toContain('noPersonalMatch')
    query.mockRejectedValueOnce({ reason: 'USAGE_REQUEST_TOO_BROAD' })
    await form.trigger('submit')
    await flushPromises()
    expect(view.text()).toContain('tooBroad')
    expect(view.text()).not.toContain('noPersonalMatch')
    expect(view.findComponent(UsageTable).exists()).toBe(false)
    view.unmount()
  })

  it('keeps balance filters across charts and records and ignores late responses after a change', async () => {
    let rejectLogs!: (error: Error) => void
    let finishSnapshot!: (value: unknown) => void
    query.mockReturnValueOnce(new Promise((_, reject) => { rejectLogs = reject }))
    getDashboardSnapshotV2.mockReturnValueOnce(new Promise(resolve => { finishSnapshot = resolve }))
    const wrapper = mountUsageView()
    await flushPromises()
    const selects = wrapper.findAllComponents(Select)
    const billing = selects.find(control => control.props('ariaLabel') === 'Billing type')!
    billing.vm.$emit('update:modelValue', 0)
    billing.vm.$emit('change', 0)
    await flushPromises()
    expect(query.mock.calls[0][1].signal.aborted).toBe(true)
    expect(query).toHaveBeenLastCalledWith(expect.objectContaining({ billing_type: 0 }), expect.anything())
    expect(query.mock.lastCall?.[1]).toEqual({ signal: expect.any(AbortSignal), view: 'summary' })
    expect(getStats).toHaveBeenLastCalledWith(expect.objectContaining({ billing_type: 0 }))
    expect(getDashboardModels).toHaveBeenLastCalledWith(expect.objectContaining({ billing_type: 0 }))

    const granularity = selects.find(control => control.props('ariaLabel') === 'Granularity')!
    getDashboardSnapshotV2.mockResolvedValueOnce({ trend: [{ date: 'current' }], groups: [] })
    granularity.vm.$emit('update:modelValue', 'day')
    granularity.vm.$emit('change', 'day')
    await flushPromises()
    expect(getDashboardSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ billing_type: 0, granularity: 'day' }))
    expect(query).toHaveBeenCalledTimes(2)
    rejectLogs(new Error('obsolete request'))
    finishSnapshot({ trend: [{ date: 'obsolete' }], groups: [] })
    await flushPromises()
    expect(showError).not.toHaveBeenCalled()
    expect(wrapper.getComponent({ name: 'TokenUsageTrend' }).props('trendData')).toEqual([{ date: 'current' }])
    wrapper.unmount()
  })

  it('resets error filters in one request and preserves the usage selection and sort', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    const views = wrapper.findAll('.tab')
    const key = () => wrapper.findAllComponents(Select).find(select =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys'))!
    key().vm.$emit('update:modelValue', 1)
    key().vm.$emit('change', 1)
    await flushPromises()
    wrapper.getComponent(UsageTable).vm.$emit('sort', 'model', 'asc')
    await views[1].trigger('click')
    expect(wrapper.get('.tab-active').text()).toBe('Error records')
    expect(wrapper.text()).not.toContain('Export CSV')
    expect(wrapper.findAll('.input-label').map(label => label.text())).toEqual([
      'usage.errors.keyName', 'usage.errors.model', 'usage.errors.category', 'usage.errors.status',
    ])
    expect(key().isVisible()).toBe(true)
    expect(wrapper.get('token-usage-trend-stub').isVisible()).toBe(true)
    key().vm.$emit('update:modelValue', 2)
    key().vm.$emit('change', 2)
    await flushPromises()
    listMyErrorRequests.mockClear()
    await wrapper.findAll('button').find(button => button.text() === 'Reset')!.trigger('click')
    await flushPromises()
    expect(listMyErrorRequests).toHaveBeenCalledTimes(1)
    expect(listMyErrorRequests).toHaveBeenCalledWith(expect.objectContaining({ api_key_id: undefined, page: 1 }))
    expect(key().props('modelValue')).toBeNull()
    const before = getDashboardSnapshotV2.mock.calls.length
    await views[0].trigger('click')
    expect(key().props('modelValue')).toBe(1)
    expect(wrapper.getComponent(UsageTable).props()).toMatchObject({ defaultSortKey: 'model', defaultSortOrder: 'asc' })
    expect(getDashboardSnapshotV2).toHaveBeenCalledTimes(before)
    wrapper.unmount()
  })

  it('shows charts and records without the tab bar when error requests are disabled', async () => {
    const settings = appStoreState.cachedPublicSettings
    try {
      appStoreState.cachedPublicSettings = { allow_user_view_error_requests: false }
      const wrapper = mountUsageView()
      await flushPromises()
      expect(wrapper.find('.tab').exists()).toBe(false)
      expect(wrapper.get('token-usage-trend-stub').isVisible()).toBe(true)
      expect(wrapper.getComponent(UsageTable).isVisible()).toBe(true)
      expect(listMyErrorRequests).not.toHaveBeenCalled()
      wrapper.unmount()
    } finally {
      appStoreState.cachedPublicSettings = settings
    }
  })

  it('keeps column choices on screen and returns focus to the trigger on Escape', async () => {
    const wrapper = mountUsageView(document.body)
    try {
      await flushPromises()
      const settings = wrapper.get('[data-testid="usage-column-settings"]')
      vi.spyOn(settings.element.parentElement!, 'getBoundingClientRect')
        .mockReturnValue(new DOMRect(4, window.innerHeight - 60, 42, 42))
      await settings.trigger('click')
      const panel = wrapper.get<HTMLElement>('[role="group"][aria-label="Columns"]')
      expect(panel.element.style.bottom).not.toBe('')
      expect(parseFloat(panel.element.style.left)).toBeGreaterThanOrEqual(0)
      const choice = panel.get<HTMLButtonElement>('[data-testid="usage-column-toggle-model"]')
      expect(choice.attributes('aria-pressed')).toBe('true')
      choice.element.focus()
      await choice.trigger('keydown', { key: 'Escape' })
      expect(settings.attributes('aria-expanded')).toBe('false')
      expect(document.activeElement).toBe(settings.element)
      expect(query).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
    }
  })

  it('honors saved column preferences independently for usage and error records', async () => {
    const usageKey = 'user-usage-hidden-columns'
    const errorKey = 'user-usage-error-hidden-columns'
    localStorage.setItem(usageKey, JSON.stringify(['cache_hit_rate', 'endpoint']))
    localStorage.setItem(errorKey, JSON.stringify(['client_ip']))
    const wrapper = mountUsageView()
    try {
      await flushPromises()
      const columns = () => wrapper.getComponent(UsageTable).props('columns').map(column => column.key)
      expect(columns()).not.toContain('cache_hit_rate')
      expect(columns()).not.toContain('endpoint')
      expect(columns().slice(-2)).toEqual(['created_at', 'user_agent'])
      const settings = wrapper.get('[data-testid="usage-column-settings"]')
      await settings.trigger('click')
      const cacheColumn = wrapper.get('[data-testid="usage-column-toggle-cache_hit_rate"]')
      expect(cacheColumn.attributes('aria-pressed')).toBe('false')
      await cacheColumn.trigger('click')
      expect(cacheColumn.attributes('aria-pressed')).toBe('true')
      expect(columns().slice(-4)).toEqual(['latency', 'cache_hit_rate', 'created_at', 'user_agent'])
      expect(localStorage.getItem(usageKey)).toBe(JSON.stringify(['endpoint']))
      await wrapper.findAll('.tab')[1].trigger('click')
      expect(settings.attributes('aria-expanded')).toBe('false')
      const errors = wrapper.getComponent({ name: 'UserErrorRequestsTable' })
      expect(errors.props('visibleColumnKeys')).not.toContain('client_ip')
      expect(errors.props('visibleColumnKeys')).toContain('endpoint')
      await settings.trigger('click')
      await wrapper.get('[data-testid="usage-column-toggle-client_ip"]').trigger('click')
      expect(localStorage.getItem(errorKey)).toBe('[]')
      expect(localStorage.getItem(usageKey)).toBe(JSON.stringify(['endpoint']))
    } finally {
      wrapper.unmount()
      localStorage.removeItem(usageKey)
      localStorage.removeItem(errorKey)
    }
  })

  it('keeps request ID opt-in for old preferences and restores it after clearing a lookup', async () => {
    const saved = 'user-usage-hidden-columns'
    localStorage.setItem(saved, JSON.stringify(['endpoint']))
    try {
      const first = mountUsageView()
      await flushPromises()
      expect(first.getComponent(UsageTable).props('columns').map(col => col.key)).not.toContain('request_id')
      await first.get('[data-testid="usage-column-settings"]').trigger('click')
      await first.get('[data-testid="usage-column-toggle-request_id"]').trigger('click')
      first.unmount()
      const view = mountUsageView()
      await flushPromises()
      const columns = () => view.getComponent(UsageTable).props('columns').map(col => col.key)
      expect(columns()).toContain('request_id')
      expect(columns()).not.toContain('endpoint')
      const input = view.get('[name="request_lookup"]')
      await input.setValue('fixture')
      await view.get('form[role="search"]').trigger('submit')
      expect(columns()[0]).toBe('request_id')
      expect(columns().filter(key => key === 'request_id')).toHaveLength(1)
      await input.trigger('keydown.esc')
      expect(columns()).toContain('request_id')
      expect(columns()[0]).toBe('api_key')
      expect(localStorage.getItem(saved)).toBe(JSON.stringify(['endpoint']))
    } finally {
      localStorage.removeItem(saved)
      localStorage.removeItem('user-usage-show-request-id')
    }
  })

  it('loads logs, stats, model stats, and snapshot on first render', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    const table = wrapper.findComponent(UsageTable)
    const columnKeys = table.props('columns').map((column: { key: string }) => column.key)
    expect(columnKeys).toEqual([
      'api_key', 'model', 'reasoning_effort', 'endpoint', 'ip_address', 'group', 'stream',
      'billing_mode', 'tokens', 'cost', 'latency', 'cache_hit_rate', 'created_at',
    ])
    expect(table.props()).toMatchObject({ showAccountBilling: false, showUpstreamEndpoint: false })
    expect(query).toHaveBeenCalled()
    expect(getStats).toHaveBeenCalled()
    expect(getDashboardModels).toHaveBeenCalled()
    expect(getDashboardSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({
      include_trend: true,
      include_model_stats: false,
      include_group_stats: true,
    }))
    expect(list).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledWith(1, 100)
    expect(getAvailable).toHaveBeenCalled()
  })

  it('includes API keys after the first page in both record filters and queries by the selected key', async () => {
    const firstPageKeys = Array.from({ length: 100 }, (_, index) => ({
      id: index + 1,
      name: `key-${index + 1}`,
    }))
    const laterKey = { id: 101, name: 'key-from-second-page' }
    list
      .mockResolvedValueOnce({ items: firstPageKeys, total: 101, page: 1, page_size: 100, pages: 2 })
      .mockResolvedValueOnce({ items: [laterKey], total: 101, page: 2, page_size: 100, pages: 2 })

    const wrapper = mountUsageView()
    await flushPromises()

    expect(list.mock.calls).toEqual([[1, 100], [2, 100]])
    const usageKeySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(usageKeySelect.props('options')).toHaveLength(102)
    expect(usageKeySelect.props('options')).toContainEqual({ value: laterKey.id, label: laterKey.name })

    query.mockClear()
    usageKeySelect.vm.$emit('update:modelValue', laterKey.id)
    usageKeySelect.vm.$emit('change', laterKey.id)
    await flushPromises()

    expect(query).toHaveBeenCalledWith(
      expect.objectContaining({ api_key_id: laterKey.id, page: 1 }),
      expect.anything()
    )

    await wrapper.findAll('button').find((button) => button.text() === 'Error records')!.trigger('click')
    await flushPromises()

    const errorKeySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(errorKeySelect.props('options')).toHaveLength(102)
    expect(errorKeySelect.props('options')).toContainEqual({ value: laterKey.id, label: laterKey.name })

    listMyErrorRequests.mockClear()
    errorKeySelect.vm.$emit('update:modelValue', laterKey.id)
    errorKeySelect.vm.$emit('change', laterKey.id)
    await flushPromises()

    expect(listMyErrorRequests).toHaveBeenCalledWith(
      expect.objectContaining({ api_key_id: laterKey.id, page: 1 })
    )
    expect(list).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('does not request another API key page when the user has no keys', async () => {
    list.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100, pages: 0 })

    const wrapper = mountUsageView()
    await flushPromises()

    expect(list.mock.calls).toEqual([[1, 100]])
    const keySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(keySelect.props('options')).toEqual([{ value: null, label: 'All API Keys' }])
    expect(getAvailable).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('stops loading API keys when a later page is empty despite an outdated page count', async () => {
    const firstPageKeys = Array.from({ length: 100 }, (_, index) => ({
      id: index + 1,
      name: `key-${index + 1}`,
    }))
    list
      .mockResolvedValueOnce({ items: firstPageKeys, total: 201, page: 1, page_size: 100, pages: 3 })
      .mockResolvedValueOnce({ items: [], total: 201, page: 2, page_size: 100, pages: 3 })

    const wrapper = mountUsageView()
    await flushPromises()

    expect(list.mock.calls).toEqual([[1, 100], [2, 100]])
    const keySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(keySelect.props('options')).toHaveLength(101)
    expect(keySelect.props('options')).toContainEqual({ value: 100, label: 'key-100' })
    wrapper.unmount()
  })

  it('propagates and resets the native compaction filter across page requests', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    expect((wrapper.vm as any).compactionOptions).toEqual([
      { value: null, label: 'All Requests' },
      { value: true, label: 'Compaction Only' },
    ])

    query.mockClear()
    getStats.mockClear()
    getDashboardModels.mockClear()
    getDashboardSnapshotV2.mockClear()

    ;(wrapper.vm as any).filters.native_compaction_v2 = true
    ;(wrapper.vm as any).applyFilters()
    await flushPromises()

    expect(query).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: true }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getDashboardModels).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getDashboardSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))

    query.mockClear()
    getStats.mockClear()
    getDashboardModels.mockClear()
    getDashboardSnapshotV2.mockClear()

    ;(wrapper.vm as any).resetFilters()
    await flushPromises()

    expect((wrapper.vm as any).filters.native_compaction_v2).toBeNull()
    expect(query).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: null }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getDashboardModels).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getDashboardSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
  })

  it('exports csv with current filters and without admin-only fields', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    ;(wrapper.vm as any).filters.native_compaction_v2 = true

    let exportedBlob: Blob | null = null
    let csvContent = ''
    const OriginalBlob = globalThis.Blob
    vi.stubGlobal('Blob', vi.fn((parts: BlobPart[], options?: BlobPropertyBag) => {
      csvContent = parts.map((part) => String(part)).join('')
      return new OriginalBlob(parts, options)
    }))
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn((blob: Blob | MediaSource) => {
      exportedBlob = blob as Blob
      return 'blob:usage-export'
    }) as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    await (wrapper.vm as any).exportToCSV()

    expect(exportedBlob).not.toBeNull()
    expect(query.mock.lastCall?.[0]).not.toHaveProperty('view')
    expect(query.mock.lastCall).toHaveLength(2)
    expect(query.mock.lastCall?.[1]).toEqual({ signal: expect.any(AbortSignal) })
    expect(query).toHaveBeenCalledWith(expect.objectContaining({
      page_size: 1000,
      sort_by: 'created_at',
      sort_order: 'desc',
      native_compaction_v2: true,
    }), expect.objectContaining({ signal: expect.any(AbortSignal) }))
    expect(clickSpy).toHaveBeenCalled()
    expect(showSuccess).toHaveBeenCalled()
    expect(csvContent.startsWith('\uFEFF')).toBe(true)
    expect(csvContent.slice(1)).toBe([
      'Time,API Key Name,Model,Reasoning Effort,Inbound Endpoint,IP Address,Type,Billing Mode,Input Tokens,Output Tokens,Cache Read Tokens,Cache Creation Tokens,Rate Multiplier,Billed Cost,Original Cost,First Token (ms),Duration (ms)',
      '2026-03-08T00:00:00Z,demo-key,gpt-5.4,-,,203.0.113.10,Sync,Token,4057,101,278272,4,1,0.09288300,0.09288300,12,345',
    ].join('\n'))
    expect(csvContent).toContain('IP Address')
    expect(csvContent).toContain('203.0.113.10')
    expect(csvContent).toContain('Billed Cost')
    expect(csvContent).toContain('Original Cost')
    expect(csvContent).not.toContain('Upstream Endpoint')
    expect(csvContent).not.toContain('account_cost')
    expect(csvContent).not.toContain('account_rate_multiplier')

    window.URL.createObjectURL = originalCreateObjectURL
    window.URL.revokeObjectURL = originalRevokeObjectURL
    vi.unstubAllGlobals()
    clickSpy.mockRestore()
  })

  it.each([
    [{ request_match_incomplete: true, request_match_revision: 'fixture-private' }, 'matchIncomplete'],
    [{}, 'matchUnverified'],
  ])('shows direct personal matches but blocks an unverified exact CSV %j', async (meta, message) => {
    const wrapper = mountUsageView()
    await flushPromises()
    query.mockResolvedValueOnce({ items: [usageLog], total: 1, ...meta })
    await wrapper.get('[name="request_lookup"]').setValue(usageLog.request_id)
    await wrapper.get('form[role="search"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain(message)
    expect(wrapper.html()).not.toContain('fixture-private')
    expect(wrapper.getComponent(UsageTable).props('data')).toEqual([usageLog])
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
    query.mockClear()
    await (wrapper.vm as any).exportToCSV()
    expect(query).not.toHaveBeenCalled()
    query.mockResolvedValueOnce({ items: [usageLog], total: 1, request_match_revision: 'verified' })
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeUndefined()
  })

  it.each(['usage', 'usage_and_recent_diagnostics'])('keeps verified personal candidates exportable within %s without inferring uniqueness', async coverage => {
    const hint = 'coverage.' + coverage
    const view = mountUsageView()
    await flushPromises()
    const result = {
      items: [{ ...usageLog, request_match: 'message' }], total: 1,
      request_match_revision: 'stable', request_match_coverage: coverage,
    }
    query.mockResolvedValueOnce(result).mockResolvedValueOnce(result)
    await view.get('[name="request_lookup"]').trigger('paste', { clipboardData: { getData: () => 'msg_fixture' } })
    await flushPromises()
    expect(view.text()).toContain(hint)
    expect(view.getComponent(UsageTable).props('data')).toEqual(result.items)
    expect(view.getComponent({ name: 'UsageLivePanel' }).props('history')).toEqual([])
    expect(view.find('[role="alert"]').exists()).toBe(false)
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.stubGlobal('URL', { createObjectURL: () => 'blob:synthetic', revokeObjectURL: vi.fn() })
    try {
      await (view.vm as any).exportToCSV()
      expect(click).toHaveBeenCalledOnce()
      expect(query.mock.lastCall?.[0]).toMatchObject({ request_id: 'msg_fixture' })
      expect(query.mock.lastCall?.[0]).not.toHaveProperty('request_match_coverage')
      query.mockResolvedValueOnce({ ...result, request_match_coverage: undefined })
      await (view.vm as any).exportToCSV()
      expect(click).toHaveBeenCalledOnce()
      expect(showError).toHaveBeenCalledWith('exportIncomplete')
      expect(view.get('[role="alert"]').text()).toContain('matchChanged')
      expect(view.text()).not.toContain(hint)
    } finally {
      vi.unstubAllGlobals()
      click.mockRestore()
    }
  })

  it.each([
    [{ request_match_revision: 'fixture-stable' }, true],
    [{ request_match_revision: 'fixture-stale' }, false],
    [{ request_match_revision: 'fixture-stable', request_match_incomplete: true }, false],
    [{}, false],
  ])('validates each exact CSV page against the displayed revision %j', async (last, valid) => {
    const wrapper = mountUsageView()
    await flushPromises()
    const stable = { request_match_revision: 'fixture-stable' }
    query.mockResolvedValueOnce({ items: [usageLog], total: 1001, ...stable })
    await wrapper.get('[name="request_lookup"]').setValue(usageLog.request_id)
    await wrapper.get('form[role="search"]').trigger('submit')
    await flushPromises()
    query.mockClear()
    query.mockResolvedValueOnce({ ...stable, items: Array.from({ length: 1000 }, () => usageLog), total: 1001 })
      .mockResolvedValueOnce({ ...last, items: [usageLog], total: 1001 })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const generate = vi.fn(() => 'blob:synthetic')
    vi.stubGlobal('URL', { createObjectURL: generate, revokeObjectURL: vi.fn() })
    try {
      await (wrapper.vm as any).exportToCSV()
      expect(query.mock.calls.map(([params]) => params.page)).toEqual([1, 2])
      expect(click).toHaveBeenCalledTimes(valid ? 1 : 0)
      expect(generate).toHaveBeenCalledTimes(valid ? 1 : 0)
      expect(showSuccess).toHaveBeenCalledTimes(valid ? 1 : 0)
      if (!valid) expect(showError).toHaveBeenCalledWith('exportIncomplete')
      expect(wrapper.html()).not.toContain('fixture-stale')
    } finally {
      vi.unstubAllGlobals()
      click.mockRestore()
    }
  })

  it.each([
    ['complete', 2, 1002, 2, true],
    ['short last page', 1, 1002, 2, false],
    ['weaker bound cannot erase the exact count', 1, 1001, 2, false],
    ['duplicate page', 2, 1002, 1, false],
  ] as const)('checks the known personal total across CSV page sizes: %s', async (_name, length, total, page, valid) => {
    const wrapper = mountUsageView()
    await flushPromises()
    const revision = { request_match_revision: 'stable' }
    query.mockResolvedValueOnce({ ...revision, items: [usageLog], total: 1002 })
    await wrapper.get('[name="request_lookup"]').setValue(usageLog.request_id)
    await wrapper.get('form[role="search"]').trigger('submit')
    await flushPromises()
    query.mockClear()
    query.mockResolvedValueOnce({ ...revision, items: Array.from({ length: 1000 }, () => usageLog), total: 1001, total_is_lower_bound: true })
      .mockResolvedValueOnce({ ...revision, items: Array.from({ length }, () => usageLog), total, page })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.stubGlobal('URL', { createObjectURL: () => 'blob:synthetic', revokeObjectURL: vi.fn() })
    try {
      await (wrapper.vm as any).exportToCSV()
      expect(query.mock.calls.map(([params]) => params.page)).toEqual([1, 2])
      expect(click).toHaveBeenCalledTimes(valid ? 1 : 0)
      if (valid) expect(showSuccess).toHaveBeenCalledOnce()
      else expect(showError).toHaveBeenCalledWith('exportIncomplete')
    } finally {
      click.mockRestore()
      vi.unstubAllGlobals()
    }
  })

  it('starts a new exact revision only on an active sort or filter change after paging', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    const result = (revision: string) => ({ items: [usageLog], total: 41, request_match_revision: revision })
    query.mockResolvedValue(result('initial'))
    await wrapper.get('[name="request_lookup"]').setValue(usageLog.request_id)
    await wrapper.get('form[role="search"]').trigger('submit')
    await flushPromises()
    const vm = wrapper.vm as any
    vm.handlePageChange(2)
    await flushPromises()
    query.mockResolvedValue(result('sorted'))
    wrapper.getComponent(UsageTable).vm.$emit('sort', 'model', 'asc')
    await flushPromises()
    expect(query.mock.lastCall?.[0]).toMatchObject({ page: 1, sort_by: 'model', sort_order: 'asc', request_id: usageLog.request_id })
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeUndefined()
    vm.handlePageChange(2)
    await flushPromises()
    query.mockResolvedValue(result('drift'))
    vm.refreshData()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('matchChanged')
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
    wrapper.getComponent(UsageTable).vm.$emit('sort', 'model', 'asc')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('matchChanged')
    query.mockResolvedValue(result('filtered'))
    const key = wrapper.findAllComponents(Select).find(select => select.props('placeholder') === 'All API Keys')!
    key.vm.$emit('update:modelValue', 9)
    key.vm.$emit('change')
    await flushPromises()
    expect(query.mock.lastCall?.[0]).toMatchObject({ page: 1, api_key_id: 9, request_id: usageLog.request_id })
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('blocks a first export page from a different candidate set and a subsequent unverified snapshot', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    const page = { items: [usageLog], total: 1, request_match_revision: 'displayed' }
    query.mockResolvedValueOnce(page)
    await wrapper.get('[name="request_lookup"]').setValue(usageLog.request_id)
    await wrapper.get('form[role="search"]').trigger('submit')
    await flushPromises()
    query.mockResolvedValueOnce({ ...page, request_match_revision: 'changed' })
    await (wrapper.vm as any).exportToCSV()
    expect(showError).toHaveBeenCalledWith('exportIncomplete')
    expect(wrapper.get('[role="alert"]').text()).toContain('matchChanged')
    query.mockResolvedValueOnce(page)
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    const panel = wrapper.getComponent({ name: 'UsageLivePanel' })
    const { signal } = new AbortController()
    query.mockResolvedValueOnce({ ...page, request_match_incomplete: true })
    const refreshed = await panel.props('readPage')(signal)
    expect(panel.props('params')).not.toHaveProperty('view')
    expect(query.mock.lastCall?.[0]).toEqual(panel.props('params'))
    expect(query.mock.lastCall?.[0]).toMatchObject({ page: 1, request_id: usageLog.request_id })
    expect(query.mock.lastCall?.[1]).toEqual({ signal, view: 'summary' })
    expect(query.mock.lastCall?.[1].signal).toBe(signal)
    panel.vm.$emit('refresh', refreshed)
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('matchIncomplete')
    expect(panel.props('history')).toEqual([])
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
  })

  it('shows a sanitized exact error on a diagnostic failure without a direct result', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    query.mockRejectedValueOnce({ status: 503, message: 'private-fixture-message' })
    await wrapper.get('[name="request_lookup"]').setValue('fixture')
    await wrapper.get('form[role="search"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('exactUnavailable')
    expect(wrapper.html()).not.toContain('private-fixture-message')
    expect(showError).toHaveBeenCalledWith('exactUnavailable')
    expect(wrapper.text()).not.toContain('noPersonalMatch')
  })

  it('exports only the submitted request filter and its safe billing ID column', async () => {
    const view = mountUsageView()
    await flushPromises()
    const input = view.get('input[name="request_lookup"]')
    await input.setValue('^req-user')
    await view.get('form[role="search"]').trigger('submit')
    await flushPromises()
    await input.setValue('new-draft')
    const originalURL = window.URL
    let content = ''
    vi.stubGlobal('URL', { createObjectURL: () => 'blob:usage-export', revokeObjectURL: vi.fn() })
    vi.stubGlobal('Blob', vi.fn((parts: string[]) => { content = parts.join('') }))
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    try {
      await (view.vm as any).exportToCSV()
      expect(query.mock.lastCall?.[0]).toMatchObject({ request_prefix: 'req-user', page_size: 1000 })
      expect(content).toContain('Request ID,Time,')
      expect(content).toContain('req-user-export,')
      expect(content).not.toContain('Upstream')
      expect(click).toHaveBeenCalledOnce()
    } finally {
      vi.unstubAllGlobals()
      window.URL = originalURL
      click.mockRestore()
      view.unmount()
    }
  })

  it('keeps formula-injection protection for dangerous exported values', async () => {
    query.mockResolvedValue({
      items: [{ ...usageLog, api_key: { name: '-1+1' } }],
      total: 1,
      pages: 1,
    })
    const wrapper = mountUsageView()
    await flushPromises()

    let csvContent = ''
    const OriginalBlob = globalThis.Blob
    vi.stubGlobal('Blob', vi.fn((parts: BlobPart[], options?: BlobPropertyBag) => {
      csvContent = parts.map((part) => String(part)).join('')
      return new OriginalBlob(parts, options)
    }))
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export') as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    await (wrapper.vm as any).exportToCSV()

    expect(csvContent).toContain(',"\'-1+1",gpt-5.4,-,')
    expect(showSuccess).toHaveBeenCalled()

    window.URL.createObjectURL = originalCreateObjectURL
    window.URL.revokeObjectURL = originalRevokeObjectURL
    vi.unstubAllGlobals()
    clickSpy.mockRestore()
    wrapper.unmount()
  })

  it('keeps the initial filters, sort, and filename while exporting multiple pages', async () => {
    const pageResponse = { items: [usageLog], total: 1001, pages: 2 }
    query.mockResolvedValue(pageResponse)
    const wrapper = mountUsageView()
    await flushPromises()

    const datePicker = wrapper.findComponent(DateRangePicker)
    datePicker.vm.$emit('change', { startDate: '2026-03-01', endDate: '2026-03-08', preset: null })
    await flushPromises()

    let resolveFirstPage!: (value: typeof pageResponse) => void
    const firstPage = new Promise<typeof pageResponse>((resolve) => { resolveFirstPage = resolve })
    query.mockClear()
    query.mockImplementation(params =>
      params.page_size === 1000 && params.page === 1 ? firstPage : Promise.resolve(pageResponse)
    )
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export')
    window.URL.revokeObjectURL = vi.fn()
    let filename = ''
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function () {
      filename = this.download
    })

    try {
      await wrapper.findAll('button').find((button) => button.text() === 'Export CSV')!.trigger('click')
      const initialParams = { ...query.mock.calls[0][0] }
      expect(initialParams).toMatchObject({
        page: 1, page_size: 1000, start_date: '2026-03-01', end_date: '2026-03-08',
        sort_by: 'created_at', sort_order: 'desc',
      })

      const keySelect = wrapper.findAllComponents(Select).find((select) =>
        select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
      )!
      keySelect.vm.$emit('update:modelValue', 1)
      keySelect.vm.$emit('change', 1)
      datePicker.vm.$emit('change', { startDate: '2026-04-01', endDate: '2026-04-08', preset: null })
      wrapper.findComponent(UsageTable).vm.$emit('sort', 'actual_cost', 'asc')
      await flushPromises()
      expect(query).toHaveBeenCalledWith(expect.objectContaining({
        api_key_id: 1, start_date: '2026-04-01', end_date: '2026-04-08',
        sort_by: 'actual_cost', sort_order: 'asc',
      }), expect.anything())

      resolveFirstPage(pageResponse)
      await flushPromises()

      const exportCalls = query.mock.calls.filter(([params]) => params.page_size === 1000)
      expect.soft(exportCalls.map(([params]) => params)).toEqual([initialParams, { ...initialParams, page: 2 }])
      expect(exportCalls[1][1].signal).toBe(exportCalls[0][1].signal)
      for (const [params, options] of exportCalls) {
        expect(params).not.toHaveProperty('view')
        expect(options).not.toHaveProperty('view')
      }
      expect.soft(filename).toBe('usage_2026-03-01_to_2026-03-08.csv')
      expect(showSuccess).toHaveBeenCalledWith('Export success')
      expect(showError).not.toHaveBeenCalled()
    } finally {
      window.URL.createObjectURL = originalCreateObjectURL
      window.URL.revokeObjectURL = originalRevokeObjectURL
      clickSpy.mockRestore()
      wrapper.unmount()
    }
  })

  it('discards an earlier CSV page if the owner changes while waiting to retry a 429', async () => {
    vi.useFakeTimers()
    const original = { items: [usageLog], total: 1001, pages: 2 }
    query.mockResolvedValueOnce(original)
    const wrapper = mountUsageView()
    await flushPromises()
    query.mockClear()
    query.mockResolvedValueOnce(original)
      .mockRejectedValueOnce({ status: 429, retry_after_seconds: 2 })
      .mockResolvedValueOnce({ ...original, items: [{ ...usageLog, user_id: 5 }] })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const createObjectURL = vi.fn(() => 'blob:synthetic')
    vi.stubGlobal('URL', { createObjectURL, revokeObjectURL: vi.fn() })
    try {
      const downloading = (wrapper.vm as any).exportToCSV()
      await vi.advanceTimersByTimeAsync(1000)
      expect(query.mock.calls.map(([params]) => params.page)).toEqual([1, 2])
      expect(showInfo).toHaveBeenCalledWith('Rate limited')
      // An interceptor can see a new session even before a storage event is delivered.
      localStorage.setItem('auth_user', JSON.stringify({ ...auth.user, id: 5 }))
      localStorage.setItem('auth_token', 'fixture-replacement')
      await vi.advanceTimersByTimeAsync(1000)
      await downloading
      expect(query).toHaveBeenCalledTimes(2)
      expect(createObjectURL).not.toHaveBeenCalled()
      expect(click).not.toHaveBeenCalled()
      expect(showSuccess).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('exportIdentityChanged')
      expect((wrapper.vm as any).exporting).toBe(false)
    } finally {
      vi.unstubAllGlobals()
      click.mockRestore()
      vi.useRealTimers()
    }
  })

  it('immediately stops a pending retry on permission loss even if access is later restored', async () => {
    vi.useFakeTimers()
    const wrapper = mountUsageView()
    try {
      await flushPromises()
      query.mockClear()
      query.mockRejectedValueOnce({ status: 429, retry_after_seconds: 60 })
      const downloading = (wrapper.vm as any).exportToCSV()
      await vi.advanceTimersByTimeAsync(10)
      const signal = query.mock.calls[0][1].signal
      auth.user.status = 'disabled'
      expect(signal.aborted).toBe(true)
      auth.user.status = 'active'
      await downloading
      expect((wrapper.vm as any).exporting).toBe(false)
      await vi.advanceTimersByTimeAsync(61000)
      expect(query).toHaveBeenCalledTimes(1)
      expect(showError).toHaveBeenCalledWith('exportIdentityChanged')
      expect(showSuccess).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
    }
  })

  it('rejects a foreign row before generating a file and rechecks session ownership at download', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    const revoke = vi.fn()
    const generate = vi.fn(() => {
      auth.user.id = 5
      return 'blob:synthetic'
    })
    vi.stubGlobal('URL', { createObjectURL: generate, revokeObjectURL: revoke })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    try {
      query.mockResolvedValueOnce({ items: [{ ...usageLog, user_id: 5 }], total: 1 })
      await (wrapper.vm as any).exportToCSV()
      expect(generate).not.toHaveBeenCalled()
      await (wrapper.vm as any).exportToCSV()
      expect(generate).toHaveBeenCalledOnce()
      expect(revoke).toHaveBeenCalledWith('blob:synthetic')
      expect(click).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledTimes(2)
      expect(showSuccess).not.toHaveBeenCalled()
    } finally {
      click.mockRestore()
      vi.unstubAllGlobals()
    }
  })

  it('waits for Retry-After and retries the same page when export is rate limited', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    query.mockClear()
    query.mockRejectedValueOnce({ status: 429, code: 'RATE_LIMITED', retry_after_seconds: 2 })
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export') as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.useFakeTimers()

    try {
      const exporting = (wrapper.vm as any).exportToCSV()
      await vi.advanceTimersByTimeAsync(1999)
      expect(query).toHaveBeenCalledTimes(1)
      expect(showInfo).toHaveBeenCalledWith('Rate limited')

      await vi.advanceTimersByTimeAsync(1)
      await exporting
      expect(query).toHaveBeenCalledTimes(2)
      expect(query.mock.calls[1]).toEqual(query.mock.calls[0])
      expect(clickSpy).toHaveBeenCalled()
      expect(showSuccess).toHaveBeenCalledWith('Export success')
      expect(showError).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
      window.URL.createObjectURL = originalCreateObjectURL
      window.URL.revokeObjectURL = originalRevokeObjectURL
      clickSpy.mockRestore()
      wrapper.unmount()
    }
  })

  it('fails the export after repeated rate limiting', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    query.mockClear()
    query.mockRejectedValue({ status: 429, code: 'RATE_LIMITED', retry_after_seconds: 1 })
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.spyOn(console, 'error').mockImplementation(() => {})
    vi.useFakeTimers()

    try {
      const exporting = (wrapper.vm as any).exportToCSV()
      await vi.advanceTimersByTimeAsync(3000)
      await exporting
      expect(query).toHaveBeenCalledTimes(4)
      expect(clickSpy).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('Export failed')
      expect((wrapper.vm as any).exporting).toBe(false)
    } finally {
      vi.useRealTimers()
      vi.mocked(console.error).mockRestore()
      clickSpy.mockRestore()
      wrapper.unmount()
    }
  })

  it('exports historical image rows with image billing mode derived from image_count', async () => {
    query.mockResolvedValue({
      items: [
        {
          ...usageLog,
          request_id: 'req-user-export-legacy-image',
          actual_cost: 0.2,
          total_cost: 0.2,
          input_cost: 0,
          output_cost: 0,
          cache_creation_cost: 0,
          cache_read_cost: 0,
          input_tokens: 0,
          output_tokens: 0,
          cache_creation_tokens: 0,
          cache_read_tokens: 0,
          image_count: 1,
          model: 'gpt-image-2',
          billing_mode: null,
          ip_address: null,
        },
      ],
      total: 1,
      pages: 1,
    })

    const wrapper = mountUsageView()
    await flushPromises()

    let csvContent = ''
    const OriginalBlob = globalThis.Blob
    vi.stubGlobal('Blob', vi.fn((parts: BlobPart[], options?: BlobPropertyBag) => {
      csvContent = parts.map((part) => String(part)).join('')
      return new OriginalBlob(parts, options)
    }))
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export') as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    await (wrapper.vm as any).exportToCSV()

    expect(csvContent).toContain('Billing Mode')
    expect(csvContent).toContain('Image')
    expect(csvContent).not.toContain(',Token,0,0,0,0,')

    window.URL.createObjectURL = originalCreateObjectURL
    window.URL.revokeObjectURL = originalRevokeObjectURL
    vi.unstubAllGlobals()
    clickSpy.mockRestore()
  })
})

describe('UsageView subscription feature flag', () => {
  afterEach(() => {
    appStoreState.cachedPublicSettings = { allow_user_view_error_requests: true }
  })

  function billingTypeSelect(wrapper: ReturnType<typeof mountUsageView>) {
    return wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'Subscription')
    )
  }

  it('offers the balance / subscription billing-type filter by default', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    expect(billingTypeSelect(wrapper)).toBeDefined()
    expect(wrapper.text()).toContain('Billing type')
    wrapper.unmount()
  })

  it('hides the billing-type filter entirely when subscriptions are disabled', async () => {
    appStoreState.cachedPublicSettings = { allow_user_view_error_requests: true, subscription_enabled: false }

    const wrapper = mountUsageView()
    await flushPromises()

    expect(billingTypeSelect(wrapper)).toBeUndefined()
    expect(wrapper.text()).not.toContain('Billing type')
    wrapper.unmount()
  })
})
