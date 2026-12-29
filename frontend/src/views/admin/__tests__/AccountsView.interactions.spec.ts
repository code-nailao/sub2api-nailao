import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { i18n, loadLocaleMessages } from '@/i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh'
import AccountBulkActionsBar from '@/components/admin/account/AccountBulkActionsBar.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
import ScheduledTestsPanel from '@/components/admin/account/ScheduledTestsPanel.vue'
import AccountTableFilters from '@/components/admin/account/AccountTableFilters.vue'
import AccountGroupsCell from '@/components/account/AccountGroupsCell.vue'
import { qualityAPI, type MetricsBatch, type QualityBatch, type QualitySummary } from '@/features/sources/accounts/quality/api'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import AccountsView from '../AccountsView.vue'

const api = vi.hoisted(() => ({
  list: vi.fn(),
  listWithEtag: vi.fn(),
  getById: vi.fn(),
  getAvailableModels: vi.fn(),
  setSchedulable: vi.fn(),
  bulkUpdate: vi.fn(),
  batchDelete: vi.fn(),
  batchClearError: vi.fn(),
  batchRefresh: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getUpstreamBillingProbeSettings: vi.fn(async () => ({ enabled: true }))
}))
const showError = vi.hoisted(() => vi.fn())
const auth = await vi.hoisted(async () => {
  const { reactive } = await import('vue')
  return reactive({ isAdmin: true, isSimpleMode: false, user: undefined as { id: number } | undefined })
})

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: api,
    proxies: { getAllWithCount: async () => [] },
    groups: { getAll: async () => [{ id: 1, name: 'Group' }] }
  }
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))

const first = { id: 1, name: 'Sample A', platform: 'openai', type: 'oauth', group_ids: [1], status: 'active', schedulable: true }
const second = { ...first, id: 2, name: 'Sample B', platform: 'anthropic', type: 'apikey' }
const third = { ...first, id: 3, name: 'Sample C' }
const page = (items = [first, second], total = items.length) => ({
  items, total, page: 1, page_size: 20, pages: Math.ceil(total / 20)
})

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { resolve, promise }
}

async function mountView(search = '') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/admin/accounts', component: AccountsView }]
  })
  await router.push({ path: '/admin/accounts', query: { search } })
  await loadLocaleMessages('zh')
  i18n.global.locale.value = 'zh'
  const wrapper = mount(AccountsView, {
    attachTo: document.body,
    global: {
      plugins: [router, i18n],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        CreateAccountModal: true, EditAccountModal: true, SyncFromCrsModal: true,
        ImportDataModal: true, ReAuthAccountModal: true, AccountStatsModal: true, AccountTestModal: true,
        ScheduledTestsPanel: true, TempUnschedStatusModal: true, ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true, WalletManagementDrawer: true, TotpStepUpDialog: true,
        AccountUsageCell: true, AccountCapacityCell: true, AccountBalanceCell: true,
        AccountStatusIndicator: true, AccountGroupsCell: true, UpstreamBillingRateCell: true,
        ProxySelector: true, GroupSelector: true
      }
    }
  })
  await flushPromises()
  return wrapper
}

let wrapper: Awaited<ReturnType<typeof mountView>>
const row = (id: number) => wrapper.get('[data-row-id="' + id + '"]')
const checkbox = (id: number) => row(id).get<HTMLInputElement>('input[type="checkbox"]')
const bar = () => wrapper.getComponent(AccountBulkActionsBar)
const bulkEditTrigger = () => bar().get('button[aria-label="' + zh.admin.accounts.bulkActions.editSelected + '"]')
const modal = () => wrapper.getComponent({ name: 'BulkEditAccountModal' })
const searchInput = () => wrapper.getComponent(AccountTableFilters).get<HTMLInputElement>('input')
const doc = () => new DOMWrapper(document.body)

async function waitForBulkEdit() {
  await flushPromises()
  await vi.dynamicImportSettled()
  expect(modal().props('show')).toBe(true)
}

async function submitPriority() {
  await doc().get('#bulk-edit-priority-enabled').setValue(true)
  await doc().get('#bulk-edit-priority').setValue('7')
  await doc().get('#bulk-edit-account-form').trigger('submit')
  await flushPromises()
}

beforeEach(() => {
  auth.isSimpleMode = false
  auth.isAdmin = true
  auth.user = undefined
  localStorage.clear()
  vi.clearAllMocks()
  api.list.mockReset().mockResolvedValue(page())
  api.getBatchTodayStats.mockResolvedValue({ stats: {} })
  api.setSchedulable.mockReset()
  api.bulkUpdate.mockReset().mockResolvedValue({ success: 2, failed: 0 })
  api.batchDelete.mockReset()
  api.batchClearError.mockReset()
  api.batchRefresh.mockReset()
  api.listWithEtag.mockResolvedValue({ notModified: true, etag: null, data: null })
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('AccountsView account quality', () => {
  const copy = zh.admin.accounts.quality
  const asOf = '2099-01-01T00:00:00Z'
  const scheduled: QualitySummary = {
    metrics: null, scheduled: true, next_run_at: asOf, paused_reason: '',
    guard_enabled: false, isolated: false, wrong_streak: 0, correct_streak: 0,
    recent: [{ status: 'passed', started_at: asOf, model: 'fixture', first_token_ms: null, duration_ms: null }]
  }
  const stopped = { ...scheduled, scheduled: false, next_run_at: null }
  const snapshot = (summary: QualitySummary): QualityBatch => ({
    rows: { 1: summary, 3: scheduled }, as_of: asOf, metrics_unavailable: false
  })
  const metricSnapshot = (summary: QualitySummary, windowHours = 6): MetricsBatch & QualityBatch => ({
    ...snapshot(summary), window_hours: windowHours
  })
  const badge = (id: number) => row(id).get('[data-test="account-quality-probe"]')
  const routingSwitch = (id: number) => row(id).get('[role="switch"]')

  beforeEach(() => {
    auth.user = { id: 1 }
    api.list.mockResolvedValue(page([first, third]))
    vi.spyOn(qualityAPI, 'metricsBatch').mockImplementation(async (_ids, windowHours) => metricSnapshot(scheduled, windowHours))
    vi.spyOn(qualityAPI, 'batch').mockResolvedValue(snapshot(scheduled))
  })

  function selectGroup(value: string) {
    const group = wrapper.getComponent(AccountTableFilters).findAllComponents(Select)[4]
    group.vm.$emit('update:modelValue', value)
    group.vm.$emit('change', value)
  }

  it('changes the metric window in the filter bar without refreshing the account list or probe summaries', async () => {
    const metrics = vi.mocked(qualityAPI.metricsBatch)
    const reading = {
      avg_tps: null, cache_rate: null, error_rate_5m: 10, error_rate: 2, burst_rate: null,
      tps_samples: 0, cache_samples: 0, requests_5m: 10, errors_5m: 1,
      requests: 100, errors: 2, stream_samples: 0, bursts: 0
    }
    metrics.mockResolvedValueOnce(metricSnapshot({ ...scheduled, metrics: reading }))
    wrapper = await mountView()
    const filters = wrapper.getComponent(AccountTableFilters).findAllComponents(Select)
    expect(filters.at(-2)?.text()).toBe(zh.admin.accounts.allGroups)
    const period = filters.at(-1)!.get('button')
    expect(period.text()).toBe('账号指标 · 近 6 小时')
    expect(metrics).toHaveBeenCalledWith([1, 3], 6, expect.any(AbortSignal))
    expect(row(1).get('dl').text()).toContain('6 小时错误率')

    const replacement = deferred<MetricsBatch>()
    metrics.mockReturnValueOnce(replacement.promise)
    await period.trigger('click')
    const options = doc().get('#' + period.attributes('aria-controls'))
    expect(options.find('input').exists()).toBe(false)
    expect(options.findAll('[role="option"]').map(option => option.text())).toEqual([
      '近 1 小时', '近 3 小时', '近 6 小时', '近 12 小时', '近 24 小时'
    ])
    await options.findAll('[role="option"]')[3].trigger('click')
    expect(period.text()).toBe('账号指标 · 近 12 小时')
    expect(metrics).toHaveBeenCalledTimes(2)
    expect(metrics).toHaveBeenLastCalledWith([1, 3], 12, expect.any(AbortSignal))
    expect(api.list).toHaveBeenCalledOnce()
    expect(qualityAPI.batch).toHaveBeenCalledOnce()
    expect(row(1).find('dl').exists()).toBe(false)

    const header = wrapper.findAll('thead th').find(heading => heading.text().startsWith(copy.metrics))!
    expect(header.text()).toContain('12h')
    expect(header.get('button').attributes('aria-label')).toContain('近 12 小时')
    expect(header.get('button').attributes('aria-label')).toContain('指标缓存 60 秒')
    replacement.resolve(metricSnapshot({
      ...scheduled, metrics: { ...reading, error_rate: 8, errors: 8 }
    }, 12))
    await flushPromises()
    const rates = row(1).get('dl')
    const overall = rates.findAll('dt').find(label => label.text() === '12 小时错误率')
    expect(overall?.element.parentElement?.getAttribute('title')).toContain('近 12 小时归属上游的失败占比')
    expect(rates.text()).toContain('8.0%')
    expect(rates.text()).toContain(copy.five)
    expect(rates.text()).toContain('10.0%')
  })

  it('hides the window selector when the metric column is hidden or unavailable', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['quality_metrics']))
    wrapper = await mountView()
    const filters = wrapper.getComponent(AccountTableFilters)
    expect(filters.findAllComponents(Select)).toHaveLength(5)
    expect(qualityAPI.metricsBatch).not.toHaveBeenCalled()

    await wrapper.get('button[title="' + zh.admin.accounts.moreActions + '"]').trigger('click')
    const visibility = doc().findAll('button[aria-pressed]').find(button => button.text() === copy.metrics)!
    await visibility.trigger('click')
    await flushPromises()
    expect(filters.findAllComponents(Select)).toHaveLength(6)
    expect(qualityAPI.metricsBatch).toHaveBeenCalledOnce()

    api.list.mockResolvedValueOnce(page([second]))
    await wrapper.get('button[aria-label="' + zh.common.refresh + '"]').trigger('click')
    await flushPromises()
    expect(filters.findAllComponents(Select)).toHaveLength(5)
    expect(qualityAPI.metricsBatch).toHaveBeenCalledOnce()
  })

  it('retries a failed metric row alone and shows loading on that row', async () => {
    const metrics = vi.mocked(qualityAPI.metricsBatch)
    metrics.mockRejectedValueOnce(new Error('Metrics read failed'))
    wrapper = await mountView()
    const retryButton = (id: number, label = copy.retry) =>
      row(id).findAll<HTMLButtonElement>('button').find(button => button.text() === label)!
    expect(wrapper.find('button[aria-label="' + copy.metricsRetryPage + '"]').exists()).toBe(true)
    expect(retryButton(3).element.disabled).toBe(false)

    const retry = deferred<MetricsBatch>()
    metrics.mockReturnValueOnce(retry.promise)
    await retryButton(1).trigger('click')
    expect(metrics).toHaveBeenCalledTimes(2)
    expect(metrics).toHaveBeenLastCalledWith([1], 6, expect.any(AbortSignal))
    expect(retryButton(1, copy.metricsRetrying).element.disabled).toBe(true)
    expect(row(1).find('[aria-busy="true"]').exists()).toBe(true)
    expect(row(3).find('[aria-busy="true"]').exists()).toBe(false)
    expect(retryButton(3).element.disabled).toBe(false)
    retry.resolve({ ...metricSnapshot(scheduled), rows: { 1: { metrics: null } } })
    await flushPromises()
    expect(row(1).find('[aria-busy="true"]').exists()).toBe(false)
    expect(retryButton(1)).toBeUndefined()
    expect(retryButton(3).element.disabled).toBe(false)
    expect(qualityAPI.batch).toHaveBeenCalledOnce()
  })

  it('drops summaries and metrics if the same viewer loses administrative access', async () => {
    wrapper = await mountView()
    const late = deferred<MetricsBatch & QualityBatch>()
    vi.mocked(qualityAPI.batch).mockReturnValueOnce(late.promise)
    vi.mocked(qualityAPI.metricsBatch).mockReturnValueOnce(late.promise)
    selectGroup('1')
    await flushPromises()
    auth.isAdmin = false
    expect(vi.mocked(qualityAPI.batch).mock.calls[1][2].aborted).toBe(true)
    expect(vi.mocked(qualityAPI.metricsBatch).mock.calls[1][2].aborted).toBe(true)
    late.resolve(metricSnapshot({ ...scheduled, isolated: true }))
    await flushPromises()
    expect(wrapper.find('[data-row-id="1"]').exists()).toBe(false)
    expect(qualityAPI.batch).toHaveBeenCalledTimes(2)
    expect(qualityAPI.metricsBatch).toHaveBeenCalledTimes(2)
  })

  it('cancels a stale list during text debounce, before its replacement starts', async () => {
    wrapper = await mountView()
    vi.useFakeTimers()
    const old = deferred<ReturnType<typeof page>>()
    api.list.mockReturnValueOnce(old.promise)
    selectGroup('1')
    const signal = api.list.mock.calls.at(-1)![3].signal
    await searchInput().setValue('Sample')
    expect(signal.aborted).toBe(true)
    old.resolve(page([second]))
    await flushPromises()
    expect(wrapper.text()).not.toContain(second.name)
    expect(api.list).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(300)
    expect(api.list).toHaveBeenCalledTimes(3)
  })

  it('rejects late A and B responses on A → B → A even with identical account IDs', async () => {
    wrapper = await mountView()
    const old = deferred<MetricsBatch & QualityBatch>()
    const other = deferred<MetricsBatch & QualityBatch>()
    const current = deferred<MetricsBatch & QualityBatch>()
    const read = vi.mocked(qualityAPI.batch)
    const metrics = vi.mocked(qualityAPI.metricsBatch)
    read.mockReturnValueOnce(old.promise).mockReturnValueOnce(other.promise).mockReturnValueOnce(current.promise)
    metrics.mockReturnValueOnce(old.promise).mockReturnValueOnce(other.promise).mockReturnValueOnce(current.promise)
    for (const group of ['1', 'ungrouped', '1']) {
      selectGroup(group)
      await flushPromises()
      expect(wrapper.find('[data-test="account-quality-probe"]').exists()).toBe(false)
    }
    expect(read).toHaveBeenCalledTimes(4)
    expect(metrics).toHaveBeenCalledTimes(4)
    expect(read.mock.calls[1][2].aborted).toBe(true)
    expect(metrics.mock.calls[2][2].aborted).toBe(true)
    current.resolve(metricSnapshot(scheduled))
    await flushPromises()
    other.resolve(metricSnapshot({ ...scheduled, isolated: true }))
    old.resolve(metricSnapshot({ ...scheduled, isolated: true }))
    await flushPromises()
    expect(badge(1).text()).toBe(copy.passed)
    expect(row(1).text()).not.toContain(copy.reserve)
  })

  it('requests each channel once on manual refresh even if the page changes', async () => {
    wrapper = await mountView()
    api.list.mockResolvedValueOnce(page([third]))
    await wrapper.get('button[aria-label="' + zh.common.refresh + '"]').trigger('click')
    await flushPromises()
    expect(qualityAPI.batch).toHaveBeenCalledTimes(2)
    expect(qualityAPI.metricsBatch).toHaveBeenCalledTimes(2)
    expect(qualityAPI.batch).toHaveBeenLastCalledWith([3], false, expect.any(AbortSignal))
  })

  function enablePolling() {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
  }

  it.each([true, false])('rejects late isolation after polling changes schedulable to %s', async schedulable => {
    enablePolling()
    const previous = deferred<QualityBatch>()
    const current = deferred<QualityBatch>()
    const metrics = deferred<MetricsBatch>()
    const read = vi.mocked(qualityAPI.batch)
    read.mockReturnValueOnce(previous.promise).mockReturnValueOnce(current.promise)
    vi.mocked(qualityAPI.metricsBatch).mockReturnValueOnce(metrics.promise)
    api.list.mockResolvedValueOnce(page([{ ...first, schedulable: !schedulable }]))
    api.listWithEtag.mockResolvedValueOnce({ notModified: false, data: page([{ ...first, schedulable }]) })
    wrapper = await mountView()
    await vi.advanceTimersByTimeAsync(6900)
    expect(routingSwitch(1).attributes('aria-checked')).toBe(String(schedulable))
    current.resolve(snapshot(schedulable ? scheduled : stopped))
    await flushPromises()
    // A transport may still complete after abort.
    previous.resolve(snapshot({ ...stopped, isolated: true }))
    await flushPromises()
    expect(row(1).text()).not.toContain(copy.reserve)
    expect(badge(1).text()).toBe(schedulable ? copy.passed : copy.scheduledOff)
    expect(read.mock.calls[0][2].aborted).toBe(true)
    expect(read).toHaveBeenCalledTimes(2)
    expect(qualityAPI.metricsBatch).toHaveBeenCalledOnce()
    expect(vi.mocked(qualityAPI.metricsBatch).mock.calls[0][2].aborted).toBe(false)
    metrics.resolve(metricSnapshot(scheduled))
  })

  it('removes the previous isolation before the replacement summary completes', async () => {
    enablePolling()
    const replacement = deferred<QualityBatch>()
    vi.mocked(qualityAPI.batch).mockResolvedValueOnce(snapshot({ ...stopped, isolated: true }))
      .mockReturnValueOnce(replacement.promise)
    api.list.mockResolvedValueOnce(page([{ ...first, schedulable: false }, third]))
    api.listWithEtag.mockResolvedValueOnce({ notModified: false, data: page([first, third]) })
    wrapper = await mountView()
    expect(badge(1).text()).toBe(copy.isolated)
    await vi.advanceTimersByTimeAsync(6900)
    expect(row(1).text()).not.toContain(copy.reserve)
    expect(row(1).find('[data-test="account-quality-probe"]').exists()).toBe(false)
    expect(badge(3).text()).toBe(copy.passed)
    replacement.resolve(snapshot(scheduled))
    await flushPromises()
    expect(badge(1).text()).toBe(copy.passed)
  })

  it('shares one replacement read when both routing and page membership change', async () => {
    enablePolling()
    api.listWithEtag.mockResolvedValueOnce({ notModified: false, data: page([{ ...first, schedulable: false }]) })
    wrapper = await mountView()
    await vi.advanceTimersByTimeAsync(6900)
    expect(qualityAPI.batch).toHaveBeenCalledTimes(2)
    expect(qualityAPI.batch).toHaveBeenLastCalledWith([1], false, expect.any(AbortSignal))
    expect(qualityAPI.metricsBatch).toHaveBeenCalledTimes(2)
  })

  it('coalesces pending reads for unchanged routing and a subsequent 304', async () => {
    enablePolling()
    const pending = deferred<MetricsBatch & QualityBatch>()
    vi.mocked(qualityAPI.batch).mockReturnValueOnce(pending.promise)
    vi.mocked(qualityAPI.metricsBatch).mockReturnValueOnce(pending.promise)
    api.listWithEtag.mockResolvedValueOnce({ notModified: false, data: page([first, third]) })
    wrapper = await mountView()
    await vi.advanceTimersByTimeAsync(12000)
    expect(api.listWithEtag).toHaveBeenCalledTimes(2)
    expect(qualityAPI.batch).toHaveBeenCalledOnce()
    expect(qualityAPI.metricsBatch).toHaveBeenCalledOnce()
    pending.resolve(metricSnapshot(scheduled))
    await flushPromises()
    expect(badge(1).text()).toBe(copy.passed)
  })

  it.each([true, false])('keeps exactly one retry on a stopped row with probe hidden=%s', async hidden => {
    if (hidden) localStorage.setItem('account-hidden-columns', JSON.stringify(['quality_probe']))
    api.list.mockResolvedValueOnce(page([{ ...first, schedulable: false }]))
    vi.mocked(qualityAPI.batch).mockRejectedValueOnce(new Error('summary failed'))
    wrapper = await mountView()
    const retries = () => row(1).findAll('button').filter(button => button.text() === copy.retry)
    expect(row(1).text()).toContain(copy.stopped)
    expect(retries()).toHaveLength(1)
    await retries()[0].trigger('click')
    await flushPromises()
    expect(qualityAPI.batch).toHaveBeenCalledTimes(2)
    expect(qualityAPI.metricsBatch).toHaveBeenCalledOnce()
    expect(row(1).text()).toContain(copy.stopped)
    expect(retries()).toHaveLength(0)
    expect(api.setSchedulable).not.toHaveBeenCalled()
  })

  it('reads both channels once per changed page and once per 304', async () => {
    enablePolling()
    api.listWithEtag.mockResolvedValueOnce({ notModified: false, data: page([third]), etag: 'new' })
    wrapper = await mountView()
    expect(qualityAPI.batch).toHaveBeenCalledOnce()
    expect(qualityAPI.metricsBatch).toHaveBeenCalledOnce()
    await vi.advanceTimersByTimeAsync(12000)
    expect(api.listWithEtag).toHaveBeenCalledTimes(2)
    expect(qualityAPI.batch).toHaveBeenCalledTimes(3)
    expect(qualityAPI.metricsBatch).toHaveBeenCalledTimes(3)
    expect(qualityAPI.batch).toHaveBeenLastCalledWith([3], false, expect.any(AbortSignal))
  })

  it('shows a single stop immediately and prevents an earlier snapshot from reviving the schedule on re-enable', async () => {
    wrapper = await mountView()
    const read = vi.mocked(qualityAPI.batch)
    const afterStop = deferred<QualityBatch>()
    const afterEnable = deferred<QualityBatch>()
    read.mockReturnValueOnce(afterStop.promise).mockReturnValueOnce(afterEnable.promise)
    api.setSchedulable.mockResolvedValueOnce({ ...first, schedulable: false }).mockResolvedValueOnce(first)
    expect(badge(1).text()).toBe(copy.passed)

    await routingSwitch(1).trigger('click')
    await flushPromises()
    expect(api.setSchedulable).toHaveBeenLastCalledWith(1, false)
    expect(routingSwitch(1).attributes('aria-checked')).toBe('false')
    expect(badge(1).text()).toBe(copy.scheduledOff)
    expect(read).toHaveBeenCalledTimes(2)
    const stopReadSignal = read.mock.calls[1][2]

    await routingSwitch(1).trigger('click')
    await flushPromises()
    expect(api.setSchedulable).toHaveBeenLastCalledWith(1, true)
    expect(routingSwitch(1).attributes('aria-checked')).toBe('true')
    expect(read).toHaveBeenCalledTimes(3)
    expect(stopReadSignal.aborted).toBe(true)
    afterStop.resolve(snapshot(scheduled))
    await flushPromises()
    expect(badge(1).attributes('title').split('\n')).not.toContain(copy.scheduled)

    afterEnable.resolve(snapshot(stopped))
    await flushPromises()
    expect(badge(1).attributes('title').split('\n')).not.toContain(copy.scheduled)
  })

  it('shows a batch stop only on successful rows, then reads the retained isolation from the server', async () => {
    wrapper = await mountView()
    const read = vi.mocked(qualityAPI.batch)
    const afterStop = deferred<QualityBatch>()
    read.mockReturnValueOnce(afterStop.promise)
    api.bulkUpdate.mockResolvedValueOnce({ success: 1, failed: 1, success_ids: [1], failed_ids: [3] })
    await checkbox(1).setValue(true)
    await checkbox(3).setValue(true)
    bar().vm.$emit('toggle-schedulable', false)
    await flushPromises()
    expect(api.bulkUpdate).toHaveBeenCalledWith([1, 3], { schedulable: false })
    expect(routingSwitch(1).attributes('aria-checked')).toBe('false')
    expect(badge(1).text()).toBe(copy.scheduledOff)
    expect(routingSwitch(3).attributes('aria-checked')).toBe('true')
    expect(badge(3).text()).toBe(copy.passed)
    expect(bar().props('selectedIds')).toEqual([3])
    expect(read).toHaveBeenCalledTimes(2)

    afterStop.resolve(snapshot({ ...stopped, isolated: true, guard_enabled: true, paused_reason: 'account_unavailable' }))
    await flushPromises()
    expect(badge(1).text()).toBe(copy.isolated)
    expect(badge(1).attributes('title')).toContain(copy.scheduledOff)
    expect(badge(1).attributes('title')).not.toContain(copy.fallback)
  })
})

describe('AccountsView selection while a batch is pending', () => {
  beforeEach(async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    api.list.mockResolvedValue(page([first, second, third]))
    wrapper = await mountView()
    await checkbox(1).setValue(true)
  })

  it.each([false, true])('drops a confirmed deletion before the next batch, even if reloading fails (%s)', async readFailed => {
    const deletion = deferred<unknown>()
    api.batchDelete.mockReturnValueOnce(deletion.promise).mockResolvedValueOnce({ success: 1, failed: 0 })
    bar().vm.$emit('delete')
    expect(api.batchDelete).toHaveBeenCalledWith([1])
    await checkbox(2).setValue(true)
    if (readFailed) api.list.mockRejectedValueOnce(new Error('Reload failed'))
    else api.list.mockResolvedValueOnce(page([second, third]))
    deletion.resolve({ success: 1, failed: 0 })
    await flushPromises()
    expect(bar().props('selectedIds')).toEqual([2])
    expect(checkbox(2).element.checked).toBe(true)
    if (readFailed) {
      expect(showError).toHaveBeenCalledWith('Reload failed')
      expect(checkbox(1).element.checked).toBe(false)
    } else {
      expect(wrapper.find('[data-row-id="1"]').exists()).toBe(false)
    }
    bar().vm.$emit('delete')
    await flushPromises()
    expect(api.batchDelete).toHaveBeenLastCalledWith([2])
  })

  it.each([
    { action: 'delete', request: api.batchDelete, details: { failed_ids: [2] } },
    { action: 'toggle-schedulable', request: api.bulkUpdate, details: { success_ids: [1], failed_ids: [2] } },
    { action: 'reset-status', request: api.batchClearError, details: { success_ids: [1] } },
    { action: 'refresh-token', request: api.batchRefresh, details: { errors: [{ account_id: 2, error: 'failed' }] } }
  ])('keeps failed and newly selected rows for $action without resubmitting successes', async ({ action, request, details }) => {
    const batch = deferred<unknown>()
    request.mockReturnValueOnce(batch.promise).mockResolvedValueOnce({ success: 2, failed: 0 })
    const submit = () => {
      if (action === 'toggle-schedulable') bar().vm.$emit('toggle-schedulable', false)
      else bar().vm.$emit(action)
    }
    await checkbox(2).setValue(true)
    submit()
    expect(request.mock.calls[0][0]).toEqual([1, 2])
    await checkbox(3).setValue(true)
    batch.resolve({ success: 1, failed: 1, ...details })
    await flushPromises()
    expect(bar().props('selectedIds')).toEqual([2, 3])
    expect(checkbox(1).element.checked).toBe(false)
    expect(checkbox(2).element.checked).toBe(true)
    expect(checkbox(3).element.checked).toBe(true)
    submit()
    await flushPromises()
    expect(request.mock.calls[1][0]).toEqual([2, 3])
    expect(bar().props('selectedIds')).toEqual([])
  })

  it('does not restore a manually deselected failure, or remove new IDs outside the submitted batch', async () => {
    const batch = deferred<unknown>()
    api.bulkUpdate.mockReturnValueOnce(batch.promise)
    await checkbox(2).setValue(true)
    bar().vm.$emit('toggle-schedulable', false)
    await checkbox(2).setValue(false)
    await checkbox(3).setValue(true)
    batch.resolve({ results: [
      { account_id: 1, success: true }, { account_id: 2, success: false }, { account_id: 3, success: true }
    ] })
    await flushPromises()
    expect(bar().props('selectedIds')).toEqual([3])
    expect(row(1).get('[role="switch"]').attributes('aria-checked')).toBe('false')
    expect(row(3).get('[role="switch"]').attributes('aria-checked')).toBe('true')
  })

  it.each([
    { success: 1, failed: 1 },
    { success: 1, failed: 1, failed_ids: [99] },
    { total: 3, success: 2, failed: 0 },
    { success: 1, failed: 0 }
  ])('does not infer successful IDs from incomplete results %j', async result => {
    await checkbox(2).setValue(true)
    api.batchDelete.mockResolvedValueOnce(result)
    bar().vm.$emit('delete')
    await flushPromises()
    expect(bar().props('selectedIds')).toEqual([1, 2])
  })

  it('retains the latest selection when a batch result is unknown and the follow-up read fails', async () => {
    const batch = deferred<unknown>()
    api.bulkUpdate.mockReturnValueOnce(batch.promise)
    api.list.mockRejectedValueOnce(new Error('Reload failed'))
    await checkbox(2).setValue(true)
    bar().vm.$emit('toggle-schedulable', false)
    await checkbox(2).setValue(false)
    await checkbox(3).setValue(true)
    batch.resolve({})
    await flushPromises()
    expect(showError).toHaveBeenCalledWith(zh.admin.accounts.bulkSchedulableResultUnknown)
    expect(showError).toHaveBeenCalledWith('Reload failed')
    expect(bar().props('selectedIds')).toEqual([1, 3])
    expect(checkbox(2).element.checked).toBe(false)
    expect(api.bulkUpdate).toHaveBeenCalledTimes(1)
  })
})

describe('AccountsView pending filters', () => {
  beforeEach(async () => {
    vi.useFakeTimers()
    api.list.mockImplementation(async (number, _size, filters) => {
      if (filters.search || filters.status) return page(number === 1 ? [third] : [], 1)
      return page(number === 1 ? [first] : [second], 41)
    })
    wrapper = await mountView()
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    await checkbox(2).setValue(true)
  })

  it.each(['refresh', 'old page'])('uses page one for a new filter followed immediately by %s', async action => {
    const pagination = wrapper.getComponent(Pagination)
    if (action === 'refresh') {
      await searchInput().setValue('Sample C')
    } else {
      const status = wrapper.getComponent(AccountTableFilters).findAllComponents(Select)[2]
      status.vm.$emit('update:modelValue', 'active')
      status.vm.$emit('change', 'active')
      await flushPromises()
    }
    const pageBeforeRead = pagination.props('page')
    expect(bar().props('selectedIds')).toEqual([])
    expect(api.list).toHaveBeenCalledTimes(2)
    if (action === 'refresh') await wrapper.get('button[aria-label="' + zh.common.refresh + '"]').trigger('click')
    else pagination.vm.$emit('update:page', 3)
    await vi.advanceTimersByTimeAsync(750)
    expect(api.list.mock.calls.map(([number]) => number)).toEqual([1, 2, 1])
    expect(pageBeforeRead).toBe(1)
    expect(pagination.props('page')).toBe(1)
    expect(row(3).text()).toContain('Sample C')
    expect(api.getBatchTodayStats).toHaveBeenLastCalledWith([3])
  })

  it('only resets the page and selection when IME text is committed, then refreshes once', async () => {
    const input = searchInput()
    await input.trigger('compositionstart')
    input.element.value = 'zhong'
    input.element.dispatchEvent(new InputEvent('input', { bubbles: true, isComposing: true }))
    await vi.advanceTimersByTimeAsync(400)
    expect(wrapper.getComponent(Pagination).props('page')).toBe(2)
    expect(bar().props('selectedIds')).toEqual([2])
    expect(api.list).toHaveBeenCalledTimes(2)
    input.element.value = '中'
    await input.trigger('compositionend')
    await input.trigger('input')
    await input.trigger('keydown', { key: 'Enter', keyCode: 229 })
    await wrapper.get('button[aria-label="' + zh.common.refresh + '"]').trigger('click')
    await vi.advanceTimersByTimeAsync(750)
    expect(api.list).toHaveBeenCalledTimes(3)
    expect(api.list).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ search: '中' }), expect.anything())
    expect(bar().props('selectedIds')).toEqual([])
    expect(checkbox(3).element.checked).toBe(false)
  })

  it('ignores old paging while the first filtered read is in flight and restores paging on success', async () => {
    const filtered = deferred<ReturnType<typeof page>>()
    api.list.mockReturnValueOnce(filtered.promise)
    await searchInput().setValue('Sample')
    await vi.advanceTimersByTimeAsync(301)
    const pagination = wrapper.getComponent(Pagination)
    pagination.vm.$emit('update:page', 3)
    await flushPromises()
    filtered.resolve(page([third], 21))
    await flushPromises()
    expect(api.list.mock.calls.map(([number]) => number)).toEqual([1, 2, 1])
    expect(pagination.props('page')).toBe(1)
    expect(row(3).text()).toContain('Sample C')
    pagination.vm.$emit('update:page', 2)
    await flushPromises()
    expect(api.list).toHaveBeenLastCalledWith(2, 20, expect.objectContaining({ search: 'Sample' }), expect.anything())
  })
})

describe('AccountsView list and dialog boundaries', () => {
  it.each([
    ['CreateAccountModal', zh.admin.accounts.createAccount],
    ['EditAccountModal', zh.common.edit],
    ['BulkEditAccountModal', zh.admin.accounts.bulkActions.editSelected]
  ])('loads %s only on demand and ignores a first load cancelled with Escape', async (name, label) => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const path = `@/components/account/${name}.vue`
    const started = deferred<void>()
    const release = deferred<void>()
    const load = vi.fn()
    // Hold the module result even when the editor is already in Vite's cache.
    vi.doMock(path, async importOriginal => {
      load()
      const editor = await importOriginal()
      started.resolve()
      await release.promise
      return editor
    })
    try {
      wrapper = await mountView()
      await vi.dynamicImportSettled()
      expect(load).not.toHaveBeenCalled()
      expect(wrapper.findComponent({ name }).exists()).toBe(false)

      if (name === 'EditAccountModal') api.getById.mockResolvedValue(first)
      if (name === 'BulkEditAccountModal') await checkbox(1).setValue(true)
      const trigger = name === 'BulkEditAccountModal'
        ? bulkEditTrigger()
        : wrapper.findAll('button').find(button => button.text() === label)!
      trigger.element.focus()
      await trigger.trigger('click')
      await started.promise
      expect(load).toHaveBeenCalledOnce()
      await vi.advanceTimersByTimeAsync(180)
      expect(doc().get('[role="dialog"] [role="status"]').text()).toContain(zh.common.loading)
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
      await flushPromises()
      expect(doc().find('[role="dialog"]').exists()).toBe(false)

      release.resolve()
      await vi.dynamicImportSettled()
      expect(wrapper.findComponent({ name }).exists()).toBe(false)
      expect(doc().find('[role="dialog"]').exists()).toBe(false)
      expect(document.activeElement).toBe(trigger.element)

      await trigger.trigger('click')
      await vi.dynamicImportSettled()
      expect(wrapper.getComponent({ name }).props('show')).toBe(true)
    } finally {
      release.resolve()
      vi.doUnmock(path)
    }
  })

  it('keeps table, rows and scroll in place through check, edit, Escape and clear', async () => {
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockImplementation(() =>
      window.innerWidth - (document.body.classList.contains('modal-open') ? 0 : 8)
    )
    wrapper = await mountView()
    const table = wrapper.get('.table-wrapper').element
    const initialRow = row(1).element
    const groupProps = wrapper.getComponent(AccountGroupsCell).props('groups')
    const initialBar = bar().element
    const header = wrapper.get<HTMLInputElement>('thead input[type="checkbox"]')
    table.scrollTop = 58
    table.scrollLeft = 82
    await checkbox(1).setValue(true)
    expect(header.element.indeterminate).toBe(true)
    expect(bar().props('selectedIds')).toEqual([1])
    const edit = bulkEditTrigger()
    edit.element.focus()
    await edit.trigger('click')
    await waitForBulkEdit()
    expect(doc().get('[role="dialog"]').find('#bulk-edit-account-form').exists()).toBe(true)
    expect(document.body.classList.contains('modal-open')).toBe(true)
    expect(wrapper.get('main').element.style.maxWidth).toBe('calc(100vw - 8px)')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(modal().props('show')).toBe(false)
    expect(document.activeElement).toBe(edit.element)
    expect(document.body.classList.contains('modal-open')).toBe(false)
    expect(wrapper.get('main').element.style.maxWidth).toBe('')
    await bar().get('button[aria-label="' + zh.admin.accounts.bulkActions.clear + '"]').trigger('click')
    expect(header.element.indeterminate).toBe(false)
    expect(checkbox(1).element.checked).toBe(false)
    expect(row(1).element).toBe(initialRow)
    expect(bar().element).toBe(initialBar)
    expect(wrapper.get('.table-wrapper').element).toBe(table)
    expect([table.scrollTop, table.scrollLeft]).toEqual([58, 82])
    expect(wrapper.getComponent(AccountGroupsCell).props('groups')).toBe(groupProps)
    expect(api.list).toHaveBeenCalledTimes(1)
  })

  it('does not reserve a gutter on overlay scrollbars and closes the tool menu on Escape', async () => {
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(window.innerWidth)
    wrapper = await mountView()
    const toolbar = wrapper.get('button[title="' + zh.admin.accounts.moreActions + '"]')
    await toolbar.trigger('click')
    expect(toolbar.attributes('aria-expanded')).toBe('true')
    expect(doc().find('.account-tools-menu-item').exists()).toBe(true)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(document.activeElement).toBe(toolbar.element)
    expect(doc().find('.account-tools-menu-item').exists()).toBe(false)
    await checkbox(1).setValue(true)
    bar().vm.$emit('edit-selected')
    await waitForBulkEdit()
    expect(wrapper.get('main').element.style.maxWidth).toBe('')
  })

  it('does not dispatch pending searches after navigating away', async () => {
    vi.useFakeTimers()
    wrapper = await mountView()
    await searchInput().setValue('next')
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(700)
    expect(api.list).toHaveBeenCalledTimes(1)
  })

  it('keeps groups out of the simple mode column menu and dismisses tools on row selection', async () => {
    auth.isSimpleMode = true
    wrapper = await mountView()
    expect(wrapper.findComponent(AccountGroupsCell).exists()).toBe(false)
    const tools = wrapper.get('button[title="' + zh.admin.accounts.moreActions + '"]')
    await tools.trigger('click')
    expect(tools.attributes('aria-expanded')).toBe('true')
    const labels = doc().findAll('button[aria-pressed]').map(button => button.text())
    expect(labels).toContain(zh.admin.accounts.columns.priority)
    expect(labels).not.toContain(zh.admin.accounts.columns.groups)
    await checkbox(1).trigger('click')
    expect(checkbox(1).element.checked).toBe(true)
    expect(tools.attributes('aria-expanded')).toBe('false')
  })

  it('preserves the search deep link, saved preferences, paging and one debounced filter request', async () => {
    vi.useFakeTimers()
    localStorage.setItem('account-filter-values', JSON.stringify({ status: 'active' }))
    localStorage.setItem('account-table-sort', JSON.stringify({ key: 'priority', order: 'desc' }))
    api.list.mockResolvedValue(page([first], 41))
    wrapper = await mountView('  Sample  ')
    expect(searchInput().element.value).toBe('Sample')
    expect(api.list).toHaveBeenCalledWith(1, 20, expect.objectContaining({
      search: 'Sample', status: 'active', sort_by: 'priority', sort_order: 'desc', lite: '1'
    }), expect.anything())
    const pagination = wrapper.getComponent(Pagination)
    pagination.vm.$emit('update:page', 2)
    await flushPromises()
    expect(api.list).toHaveBeenLastCalledWith(2, 20, expect.objectContaining({ search: 'Sample' }), expect.anything())
    pagination.vm.$emit('update:pageSize', 50)
    await flushPromises()
    expect(api.list).toHaveBeenLastCalledWith(1, 50, expect.objectContaining({ search: 'Sample' }), expect.anything())

    await checkbox(1).setValue(true)
    await searchInput().setValue('Sa')
    await searchInput().setValue('Sample A')
    expect(bar().props('selectedIds')).toEqual([])
    expect(wrapper.find('[aria-busy="true"][inert]').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(700)
    expect(api.list).toHaveBeenCalledTimes(4)
    expect(api.list).toHaveBeenLastCalledWith(1, 50, expect.objectContaining({ search: 'Sample A' }), expect.anything())
    expect(api.getBatchTodayStats).toHaveBeenCalledTimes(4)
    const filters = wrapper.getComponent(AccountTableFilters).findAllComponents(Select)
    filters[3].vm.$emit('update:modelValue', '__unset__')
    filters[3].vm.$emit('change', '__unset__')
    await flushPromises()
    filters[4].vm.$emit('update:modelValue', 'ungrouped')
    filters[4].vm.$emit('change', 'ungrouped')
    expect(api.list).toHaveBeenCalledTimes(5)
    await vi.advanceTimersByTimeAsync(301)
    expect(api.list).toHaveBeenCalledTimes(5)
    expect(api.list).toHaveBeenLastCalledWith(1, 50, expect.objectContaining({
      privacy_mode: '__unset__', group: 'ungrouped', status: 'active'
    }), expect.anything())
    expect(JSON.parse(localStorage.getItem('account-filter-values')!)).toEqual({ status: 'active', platform: '' })
  })

  it('submits the selected IDs and platform metadata from both pages using the opening snapshot', async () => {
    api.list.mockResolvedValueOnce(page([first], 21)).mockResolvedValueOnce(page([second], 21))
    wrapper = await mountView()
    await checkbox(1).setValue(true)
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    await checkbox(2).setValue(true)
    bar().vm.$emit('edit-selected')
    await waitForBulkEdit()
    expect(modal().props('target')).toEqual({
      mode: 'selected', accountIds: [1, 2], selectedPlatforms: ['openai', 'anthropic'], selectedTypes: ['oauth', 'apikey']
    })
    bar().vm.$emit('clear')
    await flushPromises()
    expect(bar().props('selectedIds')).toEqual([])
    await submitPriority()
    expect(api.bulkUpdate).toHaveBeenCalledWith([1, 2], { priority: 7 })
    expect(modal().props('show')).toBe(false)
  })

  it('submits only the previewed query for a filtered edit even with an explicit selection', async () => {
    wrapper = await mountView('Sample')
    await checkbox(1).setValue(true)
    bar().vm.$emit('edit-filtered')
    await waitForBulkEdit()
    const filters = { platform: '', type: '', group: '', status: '', privacy_mode: '', search: 'Sample', sort_by: 'name', sort_order: 'asc' }
    expect(api.list).toHaveBeenLastCalledWith(1, 100, filters)
    expect(modal().props('target')).toMatchObject({ mode: 'filtered', previewCount: 2, filters })
    expect(modal().props('accountIds')).toEqual([])
    await submitPriority()
    expect(api.bulkUpdate).toHaveBeenCalledWith({ filters, priority: 7 })
    expect(bar().props('selectedIds')).toEqual([])
  })

  it('discards a slow select-all after a manual change and a stale preview after a filter change', async () => {
    vi.useFakeTimers()
    wrapper = await mountView()
    const all = deferred<ReturnType<typeof page>>()
    api.list.mockReturnValueOnce(all.promise)
    bar().vm.$emit('select-all-results')
    await checkbox(2).setValue(true)
    all.resolve(page())
    await flushPromises()
    expect(bar().props('selectedIds')).toEqual([2])
    expect(bar().props('selectingAll')).toBe(false)

    const preview = deferred<ReturnType<typeof page>>()
    api.list.mockReturnValueOnce(preview.promise)
    bar().vm.$emit('edit-filtered')
    expect(api.list).toHaveBeenLastCalledWith(1, 100, expect.objectContaining({ search: '' }))
    await searchInput().setValue('changed')
    preview.resolve(page())
    await vi.advanceTimersByTimeAsync(301)
    await vi.dynamicImportSettled()
    expect(wrapper.findComponent({ name: 'BulkEditAccountModal' }).exists()).toBe(false)
    expect(doc().find('[role="dialog"]').exists()).toBe(false)
    expect(bar().props('selectedIds')).toEqual([])
    expect(showError).not.toHaveBeenCalled()
  })

  it('rejects an in-flight poll when a dialog opens and resumes after closing it', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const poll = deferred<unknown>()
    api.listWithEtag.mockReturnValueOnce(poll.promise)
    wrapper = await mountView()
    await checkbox(1).setValue(true)
    await vi.advanceTimersByTimeAsync(6000)
    expect(api.listWithEtag).toHaveBeenCalledTimes(1)
    bar().vm.$emit('edit-selected')
    await waitForBulkEdit()
    poll.resolve({ notModified: false, etag: 'older', data: page([second]) })
    await vi.advanceTimersByTimeAsync(7000)
    expect(api.listWithEtag).toHaveBeenCalledTimes(1)
    expect(checkbox(1).element.checked).toBe(true)
    expect(modal().props('show')).toBe(true)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await vi.advanceTimersByTimeAsync(6000)
    expect(api.listWithEtag).toHaveBeenCalledTimes(2)
    expect(api.listWithEtag).toHaveBeenLastCalledWith(1, 20, expect.anything(), expect.objectContaining({ etag: null }))
  })

  it('restores paging when a poll recovers a failed filtered read without reviving the old selection', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    api.list.mockResolvedValue(page([first], 41))
    wrapper = await mountView()
    await checkbox(1).setValue(true)
    api.list.mockRejectedValueOnce(new Error('Filter read failed'))
    await searchInput().setValue('Sample B')
    await vi.advanceTimersByTimeAsync(301)
    expect(showError).toHaveBeenCalledWith('Filter read failed')
    expect(wrapper.text()).not.toContain(first.name)
    expect(bar().props('selectedIds')).toEqual([])
    api.listWithEtag.mockResolvedValueOnce({ notModified: false, data: page([second], 21) })
    await vi.advanceTimersByTimeAsync(6000)
    expect(checkbox(2).element.checked).toBe(false)
    expect(bar().props('selectedIds')).toEqual([])
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(api.list).toHaveBeenLastCalledWith(2, 20, expect.objectContaining({ search: 'Sample B' }), expect.anything())
  })

  it('keeps the latest detail action and ignores model options from a closed schedule panel', async () => {
    wrapper = await mountView()
    const stale = deferred<typeof first>()
    api.getById.mockReturnValueOnce(stale.promise).mockResolvedValueOnce(second)
    const menu = wrapper.getComponent(AccountActionMenu)
    menu.vm.$emit('test', first)
    menu.vm.$emit('stats', second)
    await flushPromises()
    stale.resolve(first)
    await flushPromises()
    expect(wrapper.getComponent({ name: 'AccountTestModal' }).props('show')).toBe(false)
    expect(wrapper.getComponent({ name: 'AccountStatsModal' }).props('account')).toEqual(second)
    wrapper.getComponent({ name: 'AccountStatsModal' }).vm.$emit('close')

    const models = deferred<unknown[]>()
    api.getAvailableModels.mockReturnValueOnce(models.promise).mockResolvedValueOnce([{ id: 'new' }])
    const panel = wrapper.getComponent(ScheduledTestsPanel)
    menu.vm.$emit('schedule', first)
    await flushPromises()
    panel.vm.$emit('close')
    await flushPromises()
    menu.vm.$emit('schedule', second)
    await flushPromises()
    models.resolve([{ id: 'old' }])
    await flushPromises()
    expect(panel.props('accountId')).toBe(2)
    expect(panel.props('modelOptions')).toEqual([{ value: 'new', label: 'new' }])
  })
})
