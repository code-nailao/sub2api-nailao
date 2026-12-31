import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import Pagination from '@/components/common/Pagination.vue'
import UsageFilters from '@/components/admin/usage/UsageFilters.vue'
import UsageView from '@/views/admin/UsageView.vue'
import UsageLookupEmpty from '../UsageLookupEmpty.vue'
import enCommon from '@/i18n/locales/en/common'
import zhCommon from '@/i18n/locales/zh/common'

const { list, inflight, getStats, getModelStats, getSnapshotV2, getUserBreakdown, getUser, listGroups, listErrors } = vi.hoisted(() => ({
  list: vi.fn(),
  inflight: vi.fn(),
  getStats: vi.fn(),
  getModelStats: vi.fn(),
  getSnapshotV2: vi.fn(),
  getUserBreakdown: vi.fn(),
  getUser: vi.fn(),
  listGroups: vi.fn(),
  listErrors: vi.fn(),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    usage: { list, inflight, getStats },
    dashboard: { getModelStats, getSnapshotV2 },
    users: { getById: getUser },
    groups: { list: listGroups },
  },
}))
vi.mock('@/api/admin/dashboard', () => ({ getUserBreakdown }))
vi.mock('@/api/admin/ops', () => ({ listErrorLogs: listErrors }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))
vi.mock('@/api/client', () => ({
  apiClient: { get: () => { throw new Error('Unexpected HTTP request in usage lookup test') } },
}))

const endpoint = '/admin/usage'
const record = {
  id: 52,
  request_id: 'usage:Recorded-Test',
  upstream_request_id: 'upstream:Test',
  user_agent: 'SyntheticClient/1.0',
  created_at: '2001-01-02T00:00:00Z',
  model: 'test-model',
  input_tokens: 2,
  output_tokens: 1,
  cache_read_tokens: 0,
  cache_creation_tokens: 0,
  total_cost: 0,
  actual_cost: 0,
  rate_multiplier: 1,
  billing_mode: 'token',
  request_type: 'sync',
}

function page(items: typeof record[] = [], total = items.length) {
  return { items, total, page: 1, page_size: 20, pages: Math.ceil(total / 20) }
}

async function render(query = '', locale = 'en') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: endpoint, component: UsageView },
      { path: '/admin/connections', component: { template: '<div />' } },
    ],
  })
  await router.push(endpoint + query)
  const i18n = createI18n({
    legacy: false,
    locale,
    missingWarn: false,
    fallbackWarn: false,
    messages: { en: enCommon, zh: zhCommon },
  })
  const view = mount(UsageView, {
    attachTo: document.body,
    global: {
      plugins: [router, i18n],
      stubs: {
        DateRangePicker: true,
        Select: true,
        UsageStatsCards: true,
        UsageCleanupDialog: true,
        UsageExportProgress: true,
        UserBalanceHistoryModal: true,
        ModelDistributionChart: true,
        GroupDistributionChart: true,
        EndpointDistributionChart: true,
        TokenUsageTrend: true,
        OpsErrorLogTable: true,
        OpsErrorDetailModal: true,
      },
    },
  })
  await flushPromises()
  return {
    view,
    router,
    i18n,
    form: () => view.get('form[role="search"]'),
    input: () => view.get<HTMLInputElement>('input[name="request_lookup"]'),
  }
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  localStorage.clear()
  list.mockReset().mockImplementation(async params => params.request_lookup
    ? { ...page(), request_match_revision: 'fixture-stable' } : page())
  inflight.mockReset().mockResolvedValue({ available: true, items: [], as_of: new Date().toISOString(), truncated: false })
  getStats.mockReset().mockResolvedValue({})
  getModelStats.mockReset().mockResolvedValue({ models: [{ model: record.model }] })
  getSnapshotV2.mockReset().mockResolvedValue({ trend: [], groups: [] })
  getUserBreakdown.mockReset().mockResolvedValue({ users: [] })
  getUser.mockReset().mockResolvedValue({ email: 'synthetic@example.test' })
  listGroups.mockReset().mockResolvedValue({ items: [] })
  listErrors.mockReset().mockResolvedValue(page())
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('admin usage request lookup', () => {
  it.each([
    ['zh', 'msg_fixture', '消息 ID（msg_…）', '旧记录可能未留存', '不代表未扣费', '完整计费请求 ID'],
    ['en', 'resp_fixture', 'response ID (resp_…)', 'Older records', 'does not rule out a charge', 'full billing request ID'],
  ])('explains verified coverage on focus and on a committed exact miss in %s', async (locale, id, kind, older, caution, billing) => {
    const { view, form, input } = await render('', locale)
    expect(view.findComponent(UsageLookupEmpty).exists()).toBe(false)
    expect(input().attributes('title')).toContain(billing)
    await input().trigger('focus')
    const help = form().get('p')
    expect(help.isVisible()).toBe(true)
    for (const token of ['msg_…', 'resp_…', 'client:', 'local:', older]) expect(help.text()).toContain(token)
    await input().trigger('paste', { clipboardData: { getData: () => id } })
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ request_lookup: id })
    const empty = view.getComponent(UsageLookupEmpty)
    for (const token of [kind, older, caution, billing, 'client:', 'local:']) expect(empty.text()).toContain(token)
    expect(empty.get('a').attributes('href')).toBe('/admin/connections?request_id=' + id)
    await input().setValue('client:another')
    expect(empty.text()).toContain(kind)
    expect(list).toHaveBeenCalledTimes(2)
    await form().trigger('submit')
    await flushPromises()
    expect(view.getComponent(UsageLookupEmpty).text()).not.toContain(older)
  })

  it('places the focused help below the input when the space above is too small', async () => {
    const { form, input } = await render()
    const help = form().get('p')
    const hidden = () => (help.element as HTMLElement).style.display === 'none'
    Object.defineProperty(help.element, 'offsetHeight', { get: () => hidden() ? 0 : 200 })
    vi.spyOn(form().element, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 30, 300, 70))
    await input().trigger('focus')
    await flushPromises()
    expect(help.classes()).toContain('top-full')
  })

  it('fits help into a short viewport and moves it above when the keyboard opens', async () => {
    const viewport = Object.assign(new EventTarget(), { height: 480, offsetTop: 0 })
    vi.stubGlobal('visualViewport', viewport)
    const { form, input } = await render('', 'en')
    const help = form().get('p')
    Object.defineProperty(help.element, 'scrollHeight', { value: 270 })
    vi.spyOn(form().element, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 192, 254, 70))
    await input().trigger('focus')
    await flushPromises()
    expect(help.classes()).toContain('top-full')
    expect(help.element.style.maxHeight).toBe('210px')
    viewport.height = 360
    viewport.dispatchEvent(new Event('resize'))
    await flushPromises()
    expect(help.classes()).toContain('bottom-full')
    expect(help.element.style.maxHeight).toBe('184px')
  })

  it('links a confirmed response through the billing ID and labels retained results while typing', async () => {
    const hit = { ...record, request_id: 'client:fixture', request_match: 'response' }
    list.mockResolvedValueOnce({ ...page([hit]), request_match_revision: 'stable' })
    const { form, input } = await render('?request_lookup=resp_fixture', 'zh')
    expect(form().get('a').attributes('href')).toBe('/admin/connections?request_id=client:fixture')
    await input().setValue('resp_new')
    await input().trigger('blur')
    expect(form().get('[role="status"]').text()).toContain('列表和导出仍按「resp_fixture」查询')
    expect(list).toHaveBeenCalledOnce()
  })

  it('keeps diagnostics on the matching rows for a limited message search', async () => {
    const hit = { ...record, request_id: 'local:fixture', request_match: 'message' }
    list.mockResolvedValueOnce({ ...page([hit]), request_match_revision: 'stable', request_match_coverage: 'usage' })
    const { form, view } = await render('?request_lookup=msg_fixture', 'zh')
    expect(form().find('a').exists()).toBe(false)
    expect(view.get('tbody a').attributes('href')).toBe('/admin/connections?request_id=local:fixture')
    expect(form().text()).toContain('HTTP Responses')
  })

  it('does not fall back to a response alias when the billing ID is missing', async () => {
    const hit = { ...record, request_id: '', request_match: 'response' }
    list.mockResolvedValueOnce({ ...page([hit]), request_match_revision: 'stable' })
    const { form, view } = await render('?request_lookup=resp_fixture', 'zh')
    expect(form().find('a').exists()).toBe(false)
    const cell = view.get('[data-field="request_id"]')
    expect(cell.text()).toContain('命中 · 响应 ID')
    expect(cell.find('a, button').exists()).toBe(false)
  })

  it('keeps prefix-only guidance and linked row misses separate from a message lookup', async () => {
    const { view, form, input, router } = await render('', 'zh')
    await input().setValue('^msg_demo')
    expect(form().text()).toContain('前缀只查计费请求 ID')
    await form().trigger('submit')
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ request_prefix: 'msg_demo' })
    const empty = view.getComponent(UsageLookupEmpty)
    expect(empty.text()).toContain('完整 ID 精确查找')
    expect(empty.text()).not.toContain('旧记录')
    expect(empty.text()).toContain('不代表未扣费')
    await router.push({ query: { usage_log_id: '52' } })
    await flushPromises()
    const linked = view.getComponent(UsageLookupEmpty)
    expect(linked.text()).toContain('连接诊断')
    expect(linked.text()).not.toContain('msg_')
  })

  it('uses the supplied match source on each candidate and copies the full billing ID', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const items = [
      { ...record, request_id: 'local:fixture', request_match: 'message' },
      { ...record, id: 53, request_id: 'msg_fixture', request_match: 'billing' },
      { ...record, id: 54, request_id: 'client:msg_fixture' },
    ]
    list.mockResolvedValueOnce({ ...page(items), request_match_revision: 'verified' })
    const { view } = await render('?request_lookup=msg_fixture', 'zh')
    const rows = view.findAll('tbody tr')
    expect(rows).toHaveLength(3)
    expect(rows[0].text()).toContain('命中 · 消息 ID')
    expect(rows[1].text()).toContain('命中 · 计费 ID')
    expect(rows[2].text()).not.toContain('命中')
    await rows[0].get('button[aria-label="复制完整计费请求 ID"]').trigger('click')
    expect(writeText).toHaveBeenCalledWith('local:fixture')
    expect(view.findComponent(UsageLookupEmpty).exists()).toBe(false)
  })

  it.each([
    ['usage', '仅查用量记录', 'Only usage records were checked'],
    ['usage_and_recent_diagnostics', '已查用量记录和近期诊断', 'Usage records and recent diagnostics were checked'],
  ])('keeps even one match in the candidate list for coverage %s', async (coverage, zh, en) => {
    const row = { ...record, request_id: 'msg_fixture', request_match: 'billing' }
    const result = { ...page([row]), request_match_revision: 'opaque' }
    list.mockResolvedValueOnce({ ...result, request_match_coverage: coverage })
    const { view, form, i18n, router } = await render('?request_lookup=msg_fixture', 'zh')
    expect(form().text()).toContain(zh)
    expect(form().text()).toContain('可能遗漏同号请求')
    expect(view.get('tbody').text()).toContain('命中 · 计费 ID')
    expect(view.find('[data-testid="usage-record-details"]').exists()).toBe(false)
    expect(view.getComponent({ name: 'UsageLivePanel' }).props('history')).toEqual([])
    expect(view.get('button.btn-primary').attributes('disabled')).toBeUndefined()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(form().text()).toContain(en)
    expect(form().text()).toContain('Other requests may share this ID')
    list.mockResolvedValueOnce(result)
    await router.push({ query: { request_lookup: 'msg_legacy' } })
    await flushPromises()
    expect(form().text()).not.toContain(en)
    expect(view.find('[data-testid="usage-record-details"]').exists()).toBe(true)
  })

  it('reports limited coverage on an empty result and rejects a change during refresh', async () => {
    const result = { ...page(), request_match_revision: 'shared' }
    list.mockResolvedValueOnce({ ...result, request_match_coverage: 'usage_and_recent_diagnostics' })
      .mockResolvedValueOnce({ ...result, request_match_coverage: 'usage' })
    const { view, form } = await render('?request_lookup=msg_fixture', 'zh')
    expect(form().get('[role="status"]').text()).toContain('近期诊断')
    expect(view.getComponent(UsageLookupEmpty).text()).toContain('不代表未扣费')
    view.vm.refreshData()
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain('匹配结果已变化')
    expect(form().get('[role="status"]').text()).not.toContain('近期诊断')
  })

  it.each([
    [{ request_match_revision: 'fixture-private', request_match_incomplete: true }, '部分来源暂不可用'],
    [{ request_match_revision: 'verified', request_match_coverage: 'fixture-private' }, '无法确认精确查找结果是否完整'],
    [{}, '无法确认精确查找结果是否完整'],
    [{ request_match_revision: '  ' }, '无法确认精确查找结果是否完整'],
  ])('preserves direct hits without inferring a unique match on a partial response %j', async (meta, warning) => {
    list.mockResolvedValueOnce({ ...page([record]), ...meta })
    const { view } = await render('?request_lookup=client:fixture-A', 'zh')
    expect(view.get('[role="alert"]').text()).toContain(warning)
    expect(view.html()).not.toContain('fixture-private')
    expect(view.find('[data-testid="usage-record-details"]').exists()).toBe(false)
    expect(view.get('tbody').text()).toContain(record.request_id)
    expect(view.get('button.btn-primary').attributes('disabled')).toBeDefined()
    list.mockResolvedValueOnce({ ...page([record]), request_match_revision: 'fixture-complete' })
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expect(view.get('[data-testid="usage-record-details"]').text()).toContain(record.request_id)
    expect(view.get('button.btn-primary').attributes('disabled')).toBeUndefined()
  })

  it('checks the revision across list pages and keeps the warning until a fresh search', async () => {
    list.mockResolvedValueOnce({ ...page([record], 41), request_match_revision: 'first-private' })
      .mockResolvedValueOnce({ ...page([record], 41), request_match_revision: 'next-private' })
      .mockResolvedValueOnce({ ...page([record]), request_match_revision: 'next-private' })
    const { view } = await render('?request_lookup=client:fixture-A', 'zh')
    view.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain('匹配结果已变化')
    expect(view.html()).not.toContain('next-private')
    view.getComponent(Pagination).vm.$emit('update:page', 1)
    await flushPromises()
    expect(view.find('[data-testid="usage-record-details"]').exists()).toBe(false)
    expect(view.get('button.btn-primary').attributes('disabled')).toBeDefined()
  })

  it('distinguishes unverified empty results from a confirmed miss and keeps the diagnostic link', async () => {
    list.mockResolvedValueOnce({ ...page(), request_match_incomplete: true })
    const { view } = await render('?request_lookup=client:fixture-A', 'zh')
    expect(view.text()).toContain('当前可核实的记录中没有匹配项')
    expect(view.getComponent(UsageLookupEmpty).text()).toContain('不代表未扣费')
    expect(view.text()).not.toContain('没有匹配的用量记录')
    expect(view.find('a[href="/admin/connections?request_id=client:fixture-A"]').exists()).toBe(true)
  })

  it('does not expose diagnostic failure details or claim an empty result on an unavailable lookup', async () => {
    list.mockRejectedValueOnce({ status: 503, message: 'private-fixture-message' })
    const { view } = await render('?request_lookup=fixture-A', 'zh')
    expect(view.text()).toContain('暂时无法核实请求匹配结果')
    expect(view.findComponent(UsageLookupEmpty).exists()).toBe(false)
    expect(view.html()).not.toContain('private-fixture-message')
    expect(view.find('button.btn-primary').exists()).toBe(false)
  })

  it('resumes once when moving between usage tooltips', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(2001, 0, 2, 14))
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private callback: (entries: { target: Element; isIntersecting: boolean }[]) => void) {}
      observe(target: Element) {
        if (target.matches('[data-testid="usage-live"]')) this.callback([{ target, isIntersecting: true }])
      }
      disconnect() {}
    })
    list.mockResolvedValue(page([record]))
    const { view } = await render()
    const trigger = view.get('tbody [role="button"][tabindex="0"]')
    expect(inflight).toHaveBeenCalledOnce()
    for (let i = 0; i < 4; i++) {
      await trigger.trigger('mouseenter')
      await vi.advanceTimersByTimeAsync(50)
      await trigger.trigger('mouseleave')
      await vi.advanceTimersByTimeAsync(50)
    }
    expect(inflight).toHaveBeenCalledOnce()
    await vi.advanceTimersByTimeAsync(200)
    expect(inflight).toHaveBeenCalledTimes(2)
    expect(list).toHaveBeenCalledOnce()
  })

  it('polls the committed scope and applies a background page without reloading charts or losing the lower bound', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(2001, 0, 2, 14))
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private callback: (entries: { target: Element; isIntersecting: boolean }[]) => void) {}
      observe(target: Element) {
        if (target.matches('[data-testid="usage-live"]')) this.callback([{ target, isIntersecting: true }])
      }
      disconnect() {}
    })
    list.mockResolvedValue({ ...page([record], 21), total_is_lower_bound: true })
    const { view, input, form, router } = await render('?user_id=4&api_key_id=3&account_id=5&group_id=6', 'zh')
    expect(inflight.mock.lastCall?.[0]).toEqual({ user_id: 4, api_key_id: 3, account_id: 5, group_id: 6 })
    await vi.advanceTimersByTimeAsync(500)
    await form().get('input[value="prefix"]').setValue()
    await input().setValue('fixture_')
    await vi.advanceTimersByTimeAsync(32000)
    expect(inflight).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledTimes(1)
    await form().trigger('submit')
    await flushPromises()
    expect(inflight.mock.lastCall?.[0]).toEqual({ user_id: 4, api_key_id: 3, account_id: 5, group_id: 6, request_prefix: 'fixture_' })
    list.mockResolvedValueOnce({ ...page([{ ...record, id: 7, request_id: 'fixture_next', request_match: 'client' }], 22), total_is_lower_bound: true })
    await vi.advanceTimersByTimeAsync(32000)
    expect(view.text()).toContain('fixture_next')
    expect(view.text()).toContain('命中 · 客户端 ID')
    expect(view.getComponent(Pagination).props('totalIsLowerBound')).toBe(true)
    expect(view.getComponent(Pagination).props('total')).toBe(22)
    expect(list.mock.lastCall?.[0]).toMatchObject({ request_prefix: 'fixture_', page: 1, exact_total: false })
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    expect(getStats).toHaveBeenCalledTimes(1)
    const count = inflight.mock.calls.length
    await view.get('[data-testid="usage-column-settings"]').trigger('click')
    await vi.advanceTimersByTimeAsync(9000)
    expect(inflight).toHaveBeenCalledTimes(count)
    await view.get('[data-testid="usage-column-settings"]').trigger('click')
    await form().get('input[value="exact"]').setValue()
    await input().setValue('fixture_next')
    await form().trigger('submit')
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ request_lookup: 'fixture_next' })
    expect(inflight.mock.lastCall?.[0]).toEqual({ request_id: 'fixture_next' })
    const afterExact = inflight.mock.calls.length
    await router.push({ query: { usage_log_id: '6' } })
    await vi.advanceTimersByTimeAsync(32000)
    expect(view.find('[data-testid="usage-live"]').exists()).toBe(false)
    expect(inflight).toHaveBeenCalledTimes(afterExact)
  })

  it('places one control before the user, retains mixed filters on prefix pages and resets safely', async () => {
    list.mockResolvedValue(page([record], 51))
    const { view, form, input, router } = await render('?user_id=17&start_date=2001-01-01&end_date=2001-01-07')
    const filters = view.getComponent(UsageFilters)
    expect(filters.find('form[role="search"]').exists()).toBe(true)
    expect(form().element.nextElementSibling?.querySelector('input')?.id).toBe('usage-user')
    await input().trigger('focus')
    expect(form().text()).toContain('X-Client-Request-Id')
    expect(form().text()).toContain('msg_…')
    await input().setValue('^msg_demo')
    await form().trigger('submit')
    await flushPromises()
    const params = { request_prefix: 'msg_demo', user_id: 17, start_date: '2001-01-01', end_date: '2001-01-07' }
    expect(list.mock.lastCall?.[0]).toMatchObject({ ...params, page: 1 })
    expect(getStats).toHaveBeenCalledTimes(1)
    expect(getStats.mock.lastCall?.[0]).not.toHaveProperty('request_prefix')
    expect(view.findAll('input[name="request_lookup"]')).toHaveLength(1)
    expect(filters.text()).not.toContain('admin.usage.cleanup.button')
    view.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ ...params, page: 2 })
    const model = filters.getComponent({ name: 'Select' })
    model.vm.$emit('update:modelValue', 'demo')
    model.vm.$emit('change', 'demo')
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ ...params, page: 1, model: 'demo' })
    await input().setValue('=msg_demo_001')
    await form().trigger('submit')
    await flushPromises()
    expect(list.mock.lastCall?.[0].request_lookup).toBe('msg_demo_001')
    expect(list.mock.lastCall?.[0]).not.toHaveProperty('request_prefix')
    expect(list.mock.lastCall?.[0]).not.toHaveProperty('user_id')
    expect(view.findAll('input[name="request_lookup"]')).toHaveLength(1)
    expect(form().text()).toContain('across all dates')
    router.back()
    await flushPromises()
    expect(input().element.value).toBe('')
    expect(list.mock.lastCall?.[0]).toMatchObject({ user_id: 17, model: 'demo' })
    await input().setValue('^msg_demo')
    await form().trigger('submit')
    filters.vm.$emit('reset')
    await flushPromises()
    expect(input().element.value).toBe('')
    expect(list.mock.lastCall?.[0]).not.toHaveProperty('request_prefix')
    expect(list.mock.lastCall?.[0].user_id).toBeUndefined()
  })

  it('validates the prefix before listing and supports leaving a linked lookup for a prefix', async () => {
    const { input, form, router } = await render('?usage_log_id=52&start_date=2001-01-01&end_date=2001-01-08')
    await input().setValue('^client:123')
    await form().trigger('submit')
    expect(form().get('[role="alert"]').text()).toContain('8 characters')
    expect(list).toHaveBeenCalledTimes(1)
    await input().setValue('^msg_demo')
    await form().trigger('submit')
    await flushPromises()
    expect(router.currentRoute.value.query.usage_log_id).toBeUndefined()
    expect(form().get('[role="alert"]').text()).toContain('7 calendar days')
    expect(list).toHaveBeenCalledTimes(1)
    await input().trigger('keydown.esc')
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ start_date: '2001-01-01', end_date: '2001-01-08' })
    expect(list.mock.lastCall?.[0]).not.toHaveProperty('request_prefix')
  })

  it('opens a linked log once and shows its recorded request ID on mobile', async () => {
    vi.useFakeTimers()
    const desktopMatch = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query => ({ ...desktopMatch(query), matches: false }))
    let finish!: (response: ReturnType<typeof page>) => void
    list.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))

    const logId = '9007199254740993'
    const { view, router, i18n, form, input } = await render(`?usage_log_id=${logId}`, 'zh')
    expect(list).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledWith({
      usage_log_id: logId, page: 1, page_size: expect.any(Number), sort_by: 'created_at', sort_order: 'desc',
    }, expect.objectContaining({ signal: expect.any(AbortSignal) }))
    expect(form().text()).toContain('正在查找关联用量')
    expect(view.text()).not.toContain('没有匹配的用量记录')
    expect(view.findComponent(UsageFilters).exists()).toBe(false)
    expect(view.findComponent({ name: 'UsageCleanupDialog' }).exists()).toBe(false)
    expect(view.findComponent({ name: 'UsageStatsCards' }).exists()).toBe(false)
    expect(view.findAll('[data-testid="usage-detail-tab"]')).toHaveLength(0)

    finish(page([record]))
    await flushPromises()
    expect(form().text()).toContain('已定位到关联用量')
    const details = view.get('[data-testid="usage-record-details"]')
    expect(details.get('[data-field="request_id"] dd').text()).toContain(record.request_id)
    expect(details.get('[data-field="upstream_request_id"] dd').text()).toContain(record.upstream_request_id)
    expect(details.get('[data-field="user_agent"] dd').text()).toContain(record.user_agent)
    expect(view.find('table').exists()).toBe(false)
    expect(form().get('a').text()).toBe('连接诊断')
    expect(form().get('a').attributes('href')).toBe('/admin/connections?request_id=usage:Recorded-Test')
    expect(input().element.value).toBe(record.request_id)
    expect(router.currentRoute.value.query).toEqual({ usage_log_id: logId })

    i18n.global.locale.value = 'en'
    await vi.advanceTimersByTimeAsync(500)
    expect(form().text()).toContain('Linked usage record found')
    expect(form().get('a').text()).toBe('Connection diagnostics')
    expect(list).toHaveBeenCalledTimes(1)
    for (const api of [getStats, getModelStats, getSnapshotV2, getUserBreakdown, listGroups, listErrors]) {
      expect(api).not.toHaveBeenCalled()
    }

    const refreshQuery = router.currentRoute.value.fullPath.slice(endpoint.length)
    view.unmount()
    list.mockResolvedValueOnce(page([record]))
    const refreshed = await render(refreshQuery)
    expect(refreshed.form().text()).toContain('Linked usage record found')
    expect(refreshed.input().element.value).toBe(record.request_id)
    expect(list).toHaveBeenCalledTimes(2)
    expect(list.mock.calls[1][0]).toEqual(list.mock.calls[0][0])
  })

  it('leaves a newer draft in place when the linked record arrives', async () => {
    let finish!: (response: ReturnType<typeof page>) => void
    list.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const { router, form, input } = await render('?usage_log_id=52')
    await input().setValue('client:Draft')
    finish(page([record]))
    await flushPromises()
    expect(input().element.value).toBe('client:Draft')
    expect(form().text()).toContain('Linked usage record found')
    expect(router.currentRoute.value.query).toEqual({ usage_log_id: '52' })
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('leaves the input and diagnosis link empty for an unsafe recorded request ID', async () => {
    list.mockResolvedValueOnce(page([{ ...record, request_id: 'sk-fake-test' }]))
    const { form, input } = await render('?usage_log_id=52')
    expect(input().element.value).toBe('')
    expect(form().get('a').attributes('href')).toBe('/admin/connections')
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('searches on submit or paste, keeps ordinary filters, and restores the lookup on Back', async () => {
    const { view, router, form, input } = await render('?user_id=17&start_date=2001-01-01&end_date=2001-01-05')
    const filters = view.getComponent(UsageFilters)
    const modelFilter = filters.getComponent({ name: 'Select' })
    modelFilter.vm.$emit('update:modelValue', record.model)
    modelFilter.vm.$emit('change', record.model)
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ user_id: 17, model: record.model, start_date: '2001-01-01' })
    expect(view.findAll('a[href="/admin/connections"]')).toHaveLength(2)
    for (const api of [list, getStats, getModelStats, getSnapshotV2, getUserBreakdown]) api.mockClear()

    input().element.value = ' client:Test-Exact '
    input().element.dispatchEvent(new Event('input', { bubbles: true }))
    expect(list).not.toHaveBeenCalled()
    await form().trigger('submit')
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledWith({
      request_lookup: 'client:Test-Exact', page: 1, page_size: expect.any(Number), sort_by: 'created_at', sort_order: 'desc',
    }, expect.anything())
    expect(router.currentRoute.value.query.request_lookup).toBe('client:Test-Exact')
    expect(input().element.value).toBe('client:Test-Exact')
    expect(filters.isVisible()).toBe(false)
    expect(view.findComponent({ name: 'UsageStatsCards' }).exists()).toBe(false)
    expect(view.findComponent({ name: 'ModelDistributionChart' }).exists()).toBe(false)
    expect(view.text()).toContain('No matching usage records')
    expect(view.findAll('a[href="/admin/connections?request_id=client:Test-Exact"]')).toHaveLength(2)

    await input().trigger('paste', { clipboardData: { getData: () => ' upstream:Test\n' } })
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(2)
    expect(list.mock.lastCall?.[0].request_lookup).toBe('upstream:Test')
    expect(router.currentRoute.value.query.request_lookup).toBe('upstream:Test')
    for (const api of [getStats, getModelStats, getSnapshotV2, getUserBreakdown]) {
      expect(api).not.toHaveBeenCalled()
    }

    await form().get('button[type="button"]').trigger('click')
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(3)
    expect(list.mock.lastCall?.[0]).toMatchObject({ user_id: 17, model: record.model, start_date: '2001-01-01' })
    expect(router.currentRoute.value.query).toEqual({ user_id: '17', start_date: '2001-01-01', end_date: '2001-01-05' })
    expect(input().element.value).toBe('')
    expect(filters.isVisible()).toBe(true)
    expect(view.get<HTMLInputElement>('#usage-user').element.value).toBe('synthetic@example.test')
    expect(view.findComponent({ name: 'UsageStatsCards' }).exists()).toBe(true)
    expect(listGroups).toHaveBeenCalledTimes(1)

    router.back()
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(4)
    expect(list.mock.lastCall?.[0].request_lookup).toBe('upstream:Test')
    expect(input().element.value).toBe('upstream:Test')
    expect(filters.isVisible()).toBe(false)
  })

  it('loads the current same-route lookup once and drops older list responses', async () => {
    vi.useFakeTimers()
    let finishBrowse!: (response: ReturnType<typeof page>) => void
    let finishLegacy!: (response: ReturnType<typeof page>) => void
    list.mockReturnValueOnce(new Promise(resolve => { finishBrowse = resolve }))
      .mockReturnValueOnce(new Promise(resolve => { finishLegacy = resolve }))
      .mockResolvedValueOnce({ ...page([record]), request_match_revision: 'fixture-linked' })
    const { view, router } = await render()

    await router.push({ query: { request_id: 'legacy:Test' } })
    expect(list.mock.calls[1][0].request_lookup).toBe('legacy:Test')
    await router.push({ query: { request_lookup: 'upstream:Test', usage_log_id: '52', start_date: '2002-01-01' } })
    await flushPromises()
    expect(list.mock.calls[2][0]).toEqual({
      request_lookup: 'upstream:Test', usage_log_id: '52', page: 1, page_size: expect.any(Number),
      sort_by: 'created_at', sort_order: 'desc',
    })
    expect(list.mock.calls[0][1].signal.aborted).toBe(true)
    expect(list.mock.calls[1][1].signal.aborted).toBe(true)
    expect(view.get('[data-testid="usage-record-details"]').text()).toContain(record.request_id)

    finishLegacy(page([{ ...record, request_id: 'old:Legacy' }]))
    finishBrowse(page([{ ...record, request_id: 'old:Overview' }]))
    await vi.advanceTimersByTimeAsync(500)
    expect(view.get('[data-testid="usage-record-details"]').text()).toContain(record.request_id)
    expect(view.text()).not.toContain('old:')
    expect(getSnapshotV2).not.toHaveBeenCalled()

    await router.push({ query: { ...router.currentRoute.value.query, start_date: '2002-02-01' } })
    expect(list).toHaveBeenCalledTimes(3)
  })

  it('starts a new exact revision only on an active sort or query change after paging', async () => {
    const result = (revision: string) => ({ ...page([record], 60), request_match_revision: revision })
    list.mockResolvedValue(result('initial'))
    const { view, input, form } = await render('?request_lookup=client:Test')
    view.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(list.mock.calls[1][0]).toEqual({ ...list.mock.calls[0][0], page: 2 })
    list.mockResolvedValue(result('sorted'))
    await view.get('th[aria-sort="descending"]').trigger('click')
    await flushPromises()
    expect(list.mock.calls[2][0]).toEqual({ ...list.mock.calls[0][0], sort_order: 'asc' })
    expect(getStats).not.toHaveBeenCalled()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expect(view.get('button.btn-primary').attributes('disabled')).toBeUndefined()
    view.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    list.mockResolvedValue(result('drift'))
    view.vm.refreshData()
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain('Matches changed')
    expect(view.get('button.btn-primary').attributes('disabled')).toBeDefined()
    list.mockResolvedValue(result('another'))
    await input().setValue('client:another')
    await form().trigger('submit')
    await flushPromises()
    expect(list.mock.lastCall?.[0]).toMatchObject({ page: 1, request_lookup: 'client:another' })
    expect(view.find('[role="alert"]').exists()).toBe(false)
  })

  it.each([
    ['?request_lookup', 'Enter a full request ID'],
    ['?request_lookup=ok:Test&request_lookup=other:Test', 'Enter a full request ID'],
    ['?request_id=ok:Test&request_lookup=other:Test', 'Enter a full request ID'],
    ['?request_id=ok:Test&request_prefix=example_', 'Enter a full request ID'],
    ['?request_lookup=test%2Ffragment', 'Enter a full request ID'],
    ['?request_id=sk-fake-test', 'Enter a full request ID'],
    ['?usage_log_id=0', 'usage log ID in this link is invalid'],
    ['?usage_log_id=9223372036854775808', 'usage log ID in this link is invalid'],
    ['?usage_log_id=1e2&request_lookup=client:Test', 'usage log ID in this link is invalid'],
    ['?usage_log_id=52&usage_log_id=53', 'usage log ID in this link is invalid'],
  ])('blocks an invalid lookup link %s', async (query, message) => {
    const { view, input } = await render(query)
    expect(view.get('[role="alert"]').text()).toContain(message)
    expect(input().element.value).toBe('')
    expect(view.find('table').exists()).toBe(false)
    for (const api of [list, getStats, getModelStats, getSnapshotV2, listGroups]) {
      expect(api).not.toHaveBeenCalled()
    }
  })

  it('cancels an in-flight lookup on an invalid URL and allows replacing it with a valid search', async () => {
    let finish!: (response: ReturnType<typeof page>) => void
    list.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const { view, router, form, input } = await render('?request_lookup=client:Pending')
    await router.push({ query: { usage_log_id: '-1' } })
    expect(list.mock.calls[0][1].signal.aborted).toBe(true)
    finish(page([record]))
    await flushPromises()
    expect(view.text()).not.toContain(record.request_id)

    await input().trigger('paste', { clipboardData: { getData: () => 'sk-fake-test' } })
    await flushPromises()
    expect(form().get('[role="alert"]').text()).toContain('Enter a full request ID')
    expect(input().element.value).toBe('')
    expect(form().get('a').attributes('href')).toBe('/admin/connections')
    expect(router.currentRoute.value.query).toEqual({ usage_log_id: '-1' })
    expect(list).toHaveBeenCalledTimes(1)

    await input().setValue('client:Valid')
    await form().get('button[type="submit"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ request_lookup: 'client:Valid' })
    expect(list).toHaveBeenCalledTimes(2)
    expect(view.find('[role="alert"]').exists()).toBe(false)
  })
})
