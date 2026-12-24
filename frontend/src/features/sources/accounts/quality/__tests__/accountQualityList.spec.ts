import { afterEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { effectScope, ref, shallowRef } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/admin/accounts'
import type { AccountListItem } from '@/types'
import AccountProbeCell from '../AccountProbeCell.vue'
import AccountQualityCell from '../AccountQualityCell.vue'
import { formatDateTimeToMinute } from '@/utils/format'
import { qualityAPI, type AccountQualityMetrics, type ProbePoint, type QualityBatch, type QualitySummary } from '../api'
import { useQualityBatch } from '../useQualityBatch'

vi.mock('../api', () => ({ qualityAPI: { batch: vi.fn() } }))

const batch = vi.mocked(qualityAPI.batch)
const asOf = '2099-01-01T12:00:00Z'
const earlier = '2099-01-01T11:59:45Z'
const copy = zh.accounts.quality

enableAutoUnmount(afterEach)
afterEach(() => { batch.mockReset() })

function summary(overrides: Partial<QualitySummary> = {}): QualitySummary {
  return {
    recent: [], metrics: null, scheduled: false, paused_reason: '', next_run_at: null,
    guard_enabled: false, isolated: false, wrong_streak: 0, correct_streak: 0, ...overrides
  }
}

function result(rows: QualityBatch['rows'], overrides: Partial<QualityBatch> = {}): QualityBatch {
  return { rows, as_of: asOf, metrics_unavailable: false, ...overrides }
}

// Settle even after abort, as a response can already be on its way to the caller.
function pendingBatch() {
  let resolve!: (value: QualityBatch) => void
  let reject!: (error: Error) => void
  batch.mockReturnValueOnce(new Promise<QualityBatch>((done, fail) => {
    resolve = done
    reject = fail
  }))
  return { resolve, reject }
}

function account(id: number, platform = 'openai') {
  return { id, platform } as AccountListItem
}

function setup(initial = [account(1)], visible = ['quality_metrics', 'quality_probe', 'schedulable']) {
  const scope = effectScope()
  onTestFinished(() => scope.stop())
  const accounts = shallowRef(initial)
  const columns = ref(visible)
  const viewer = ref<number | undefined>(1)
  const state = scope.run(() => useQualityBatch(accounts, key => columns.value.includes(key), () => viewer.value))!
  return { accounts, columns, viewer, state, scope }
}

describe('useQualityBatch', () => {
  it('skips unsupported pages and coalesces equivalent ID sets and concurrent refreshes', async () => {
    const pending = pendingBatch()
    const { accounts, state } = setup([account(3, 'other')])
    await state.refresh()
    expect(batch).not.toHaveBeenCalled()

    accounts.value = [account(12), account(3, 'other'), account(2), account(12)]
    expect(batch).toHaveBeenCalledWith([2, 12], true, expect.any(AbortSignal))
    accounts.value = [account(2), account(12)]
    void state.refresh()
    expect(batch).toHaveBeenCalledTimes(1)
    expect(state.loading.value).toBe(true)
    pending.resolve(result({ 2: summary(), 12: summary() }))
    await flushPromises()
    expect(Object.keys(state.rows.value)).toEqual(['2', '12'])
    accounts.value = [account(3, 'other')]
    expect(state.rows.value).toEqual({})
    expect(state.loading.value).toBe(false)
    expect(batch).toHaveBeenCalledTimes(1)
  })

  it('loads isolation for scheduling alone and shares that read with the probe badge', async () => {
    const pending = pendingBatch()
    const { columns, state } = setup([account(1), account(2, 'other')], ['schedulable'])
    expect(batch).toHaveBeenCalledWith([1], false, expect.any(AbortSignal))
    columns.value = ['schedulable', 'quality_probe']
    const isolated = summary({ scheduled: true, guard_enabled: true, isolated: true, correct_streak: 2 })
    pending.resolve(result({ 1: isolated }))
    await flushPromises()
    columns.value = ['schedulable']
    expect(batch).toHaveBeenCalledTimes(1)
    expect(state.rows.value[1]).toEqual(isolated)
    expect(state.failed.value).toBe(false)

    columns.value = ['name']
    expect(state.rows.value).toEqual({})
    expect(state.asOf.value).toBe('')
    expect(batch).toHaveBeenCalledTimes(1)
  })

  it('fetches metrics only when visible and cancels when all three consumers are hidden', async () => {
    batch.mockResolvedValueOnce(result({ 1: summary() }))
    const metrics = pendingBatch()
    const { columns, state } = setup([account(1)], ['name'])
    await state.reload()
    expect(batch).not.toHaveBeenCalled()

    columns.value = ['quality_probe']
    await flushPromises()
    expect(batch).toHaveBeenCalledWith([1], false, expect.any(AbortSignal))
    expect(state.rows.value[1]).toBeDefined()
    columns.value = ['quality_metrics']
    expect(batch).toHaveBeenLastCalledWith([1], true, expect.any(AbortSignal))
    columns.value = ['name']
    expect(batch.mock.calls[1][2].aborted).toBe(true)
    expect(state.loading.value).toBe(false)
    metrics.resolve(result({ 1: summary() }, { metrics_unavailable: true }))
    await flushPromises()
    await state.refresh()
    expect(state.rows.value).toEqual({})
    expect(state.asOf.value).toBe('')
    expect(state.metricsUnavailable.value).toBe(false)
    expect(batch).toHaveBeenCalledTimes(2)
  })

  it('clears the previous viewer synchronously and rejects stale results even for the same IDs', async () => {
    batch.mockResolvedValueOnce(result({ 1: summary({ isolated: true }) }, { metrics_unavailable: true }))
    const old = pendingBatch()
    const current = pendingBatch()
    const { viewer, state } = setup()
    await flushPromises()
    expect(state.rows.value[1].isolated).toBe(true)
    expect(state.metricsUnavailable.value).toBe(true)
    void state.refresh()
    viewer.value = 2
    expect(batch.mock.calls[1][2].aborted).toBe(true)
    expect(state.rows.value).toEqual({})
    expect(state.asOf.value).toBe('')
    expect(state.metricsUnavailable.value).toBe(false)

    current.resolve(result({ 1: summary({ scheduled: true }) }))
    await flushPromises()
    old.resolve(result({ 1: summary({ isolated: true }) }, { as_of: earlier, metrics_unavailable: true }))
    await flushPromises()
    expect(state.rows.value).toEqual({ 1: summary({ scheduled: true }) })
    expect(state.asOf.value).toBe(asOf)
    expect(state.metricsUnavailable.value).toBe(false)
  })

  it('does not query or publish data after sign out', async () => {
    const pending = pendingBatch()
    const { viewer, state } = setup()
    viewer.value = undefined
    expect(batch.mock.calls[0][2].aborted).toBe(true)
    await state.reload()
    pending.resolve(result({ 1: summary() }))
    await flushPromises()
    expect(batch).toHaveBeenCalledOnce()
    expect(state.rows.value).toEqual({})
    expect(state.loading.value).toBe(false)
    expect(state.failed.value).toBe(false)
  })

  it('compares actual times across mixed fractional precision', async () => {
    batch.mockResolvedValueOnce(result({}, { as_of: asOf.replace('Z', '.800Z') }))
      .mockResolvedValueOnce(result({}))
    const { state } = setup(Array.from({ length: 101 }, (_, i) => account(i + 1)))
    await flushPromises()
    expect(state.asOf.value).toBe(asOf)
  })

  it('clears the retry state when the viewer changes', async () => {
    batch.mockRejectedValueOnce(new Error('read failed'))
    const current = pendingBatch()
    const { viewer, state } = setup()
    await flushPromises()
    expect(state.failed.value).toBe(true)
    viewer.value = 2
    expect(state.failed.value).toBe(false)
    expect(state.loading.value).toBe(true)
    current.resolve(result({ 1: summary() }))
    await flushPromises()
    expect(state.rows.value[1]).toBeDefined()
  })

  it('ignores a late failure while the next page is loading', async () => {
    const first = pendingBatch()
    const second = pendingBatch()
    const { accounts, state } = setup()
    accounts.value = [account(2)]
    expect(batch.mock.calls[0][2].aborted).toBe(true)
    expect(batch).toHaveBeenLastCalledWith([2], true, expect.any(AbortSignal))
    first.reject(new Error('stale page'))
    await flushPromises()
    expect(state.failed.value).toBe(false)
    expect(state.loading.value).toBe(true)
    second.resolve(result({ 2: summary() }))
    await flushPromises()
    expect(state.rows.value).toEqual({ 2: summary() })
    expect(state.loading.value).toBe(false)
  })

  it('serializes slices of at most 100, publishing a single snapshot with the oldest timestamp', async () => {
    const ids = Array.from({ length: 201 }, (_, i) => i + 1)
    const first = pendingBatch()
    const middle = pendingBatch()
    const last = pendingBatch()
    const { state } = setup(ids.map(id => account(id)))
    expect(batch).toHaveBeenCalledTimes(1)
    first.resolve(result({ 1: summary({ isolated: true }) }))
    await flushPromises()
    expect(batch).toHaveBeenCalledTimes(2)
    middle.resolve(result({ 101: summary() }, { as_of: earlier, metrics_unavailable: true }))
    await flushPromises()
    expect(batch.mock.calls.map(([slice]) => slice)).toEqual([ids.slice(0, 100), ids.slice(100, 200), [201]])
    expect(state.rows.value).toEqual({})
    expect(state.loading.value).toBe(true)

    last.resolve(result({ 201: summary({ scheduled: true }) }))
    await flushPromises()
    expect(state.rows.value).toEqual({ 1: summary({ isolated: true }), 101: summary(), 201: summary({ scheduled: true }) })
    expect(state.asOf.value).toBe(earlier)
    expect(state.metricsUnavailable.value).toBe(true)
    expect(state.failed.value).toBe(false)
    expect(state.loading.value).toBe(false)
  })

  it('discards an incomplete page on error and recovers on retry', async () => {
    batch.mockResolvedValueOnce(result({ 1: summary() })).mockRejectedValueOnce(new Error('slice failed'))
    const { state } = setup(Array.from({ length: 101 }, (_, i) => account(i + 1)))
    await flushPromises()
    expect(state.failed.value).toBe(true)
    expect(state.loading.value).toBe(false)
    expect(state.rows.value).toEqual({})
    expect(state.asOf.value).toBe('')

    batch.mockResolvedValueOnce(result({ 1: summary() })).mockResolvedValueOnce(result({ 101: summary() }))
    await state.reload()
    expect(state.rows.value).toEqual({ 1: summary(), 101: summary() })
    expect(state.failed.value).toBe(false)
    expect(state.loading.value).toBe(false)
  })

  it('forces a new read on reload and replaces rather than appends to the last snapshot', async () => {
    const previous = result({ 1: summary(), 2: summary() }, { as_of: earlier, metrics_unavailable: true })
    batch.mockResolvedValueOnce(previous)
    const stale = pendingBatch()
    const { state } = setup([account(1), account(2)])
    await flushPromises()
    void state.refresh()
    expect(state.rows.value).toEqual(previous.rows)
    batch.mockResolvedValueOnce(result({ 2: summary({ scheduled: true }) }))
    await state.reload()
    expect(batch.mock.calls[1][2].aborted).toBe(true)
    stale.resolve(previous)
    await flushPromises()
    expect(state.rows.value).toEqual({ 2: summary({ scheduled: true }) })
    expect(state.metricsUnavailable.value).toBe(false)
    expect(state.asOf.value).toBe(asOf)
  })

  it('aborts on disposal and cannot restart through a late callback', async () => {
    const pending = pendingBatch()
    const { scope, state } = setup(Array.from({ length: 101 }, (_, i) => account(i + 1)))
    scope.stop()
    expect(batch.mock.calls[0][2].aborted).toBe(true)
    pending.resolve(result({ 1: summary() }))
    await flushPromises()
    await state.reload()
    expect(batch).toHaveBeenCalledTimes(1)
    expect(state.rows.value).toEqual({})
    expect(state.loading.value).toBe(false)
  })
})

function globalOptions() {
  return { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh: { admin: zh } } })] }
}

function point(status: ProbePoint['status']): ProbePoint {
  return { status, started_at: asOf, model: 'fixture', first_token_ms: null, duration_ms: null }
}

function mountProbe(value?: QualitySummary, loading = false, attachTo?: HTMLElement) {
  return mount(AccountProbeCell, {
    attachTo,
    props: { name: 'Fixture', summary: value, loading, unavailable: false },
    global: globalOptions()
  })
}

describe('AccountProbeCell', () => {
  it('labels a reviewed timeout as a failed probe', () => {
    const badge = mountProbe(summary({ isolated: true, recent: [{ ...point('error'), error_code: 'timeout', reviewed: true }] })).get('button')
    expect(badge.text()).toBe('检测失败（超时）')
    expect(badge.attributes('title')).toContain('检测失败（超时）')
  })

  it.each([
    ['empty', summary()],
    ['passed', summary({ recent: [point('passed'), point('incorrect')], scheduled: true })],
    ['incorrect', summary({ recent: [point('incorrect'), point('passed')] })],
    ['error', summary({ recent: [point('error')] })],
    ['unknown', summary({ recent: [point('unknown')] })],
    ['reviewed', summary({ recent: [{ ...point('unknown'), reviewed: true }] })],
    ['running', summary({ recent: [point('running')], isolated: true })],
    ['isolated', summary({ recent: [point('passed')], isolated: true })],
    ['paused', summary({ recent: [point('passed')], paused_reason: 'bank_missing' })]
  ] as const)('shows %s for the latest result or overriding plan state', (status, value) => {
    const button = mountProbe(value).get('button')
    expect(button.text()).toBe(copy[status])
    expect(button.attributes('aria-label')).toContain('Fixture')
    expect(button.attributes('aria-label')).toContain(copy[status])
  })

  it('prioritizes an unresolved result over isolation and an earlier successful probe', () => {
    const view = mountProbe(summary({ recent: [point('passed')], paused_reason: 'unknown_result', isolated: true }))
    expect(view.get('button').text()).toBe(copy.unknown)
  })

  it('mutes old probe results on a stopped row, retaining history and current review or isolation', async () => {
    const recent = [point('error'), point('passed'), point('running')]
    const view = mountProbe(summary({ recent, scheduled: true }))
    await view.setProps({ schedulable: false })
    const badge = view.get('button')
    expect(badge.text()).toBe(copy.scheduledOff)
    expect(badge.classes()).toContain('text-muted')
    expect(badge.findAll('span.rounded-full').every(bar => bar.classes('bg-gray-200'))).toBe(true)
    expect(badge.attributes('title').split('\n')[0]).toBe(copy.scheduledOff)
    expect(badge.attributes('title')).toContain(copy.error)
    expect(badge.attributes('title')).toContain(copy.passed)
    await badge.trigger('click')
    expect(view.emitted('open')).toHaveLength(1)

    await view.setProps({ summary: summary({ recent, isolated: true, paused_reason: 'account_unavailable' }) })
    expect(badge.text()).toBe(copy.isolated)
    expect(badge.attributes('title')).not.toContain(copy.fallback)
    expect(badge.attributes('aria-label')).toContain(copy.scheduledOff)
    await view.setProps({ summary: summary({ isolated: true, recent: [point('passed'), point('unknown')] }) })
    expect(badge.text()).toBe(copy.unknown)
    expect(badge.attributes('aria-label')).toContain(copy.scheduledOff)
  })

  it('describes a stopped account with no plan or history in the present tense', async () => {
    const view = mountProbe(summary())
    await view.setProps({ schedulable: false })
    expect(view.get('button').text()).toBe(copy.scheduledOff)
    expect(view.get('button').attributes('title')).toBe(copy.scheduledOff)
  })

  it('opens without triggering the parent row and stays usable during refresh', async () => {
    const row = document.createElement('div')
    const rowClick = vi.fn()
    row.addEventListener('click', rowClick)
    const view = mountProbe(undefined, false, row)
    expect(view.text()).toContain(copy.empty)
    await view.get('button').trigger('click')
    expect(view.emitted('open')).toHaveLength(1)
    await view.setProps({ loading: true, summary: summary({ recent: [point('passed')] }) })
    expect(view.text()).toContain(copy.passed)
    await view.get('button').trigger('click')
    expect(view.emitted('open')).toHaveLength(2)
    expect(view.emitted('retry')).toBeUndefined()
    expect(rowClick).not.toHaveBeenCalled()
  })

  it('offers only retry after an initial read failure, not a probe action', async () => {
    const view = mountProbe(undefined, true)
    expect(view.find('[aria-busy="true"]').exists()).toBe(true)
    expect(view.find('button').exists()).toBe(false)
    await view.setProps({ loading: false, unavailable: true })
    expect(view.get('button').text()).toContain(copy.retry)
    await view.get('button').trigger('click')
    expect(view.emitted('retry')).toHaveLength(1)
    expect(view.emitted('open')).toBeUndefined()
  })
})

const metrics: AccountQualityMetrics = {
  avg_tps: 12.34, cache_rate: 25, error_rate_5m: 10, error_rate: 2, burst_rate: 7.5,
  tps_samples: 7, cache_samples: 8, requests_5m: 10, errors_5m: 1,
  requests: 100, errors: 2, stream_samples: 40, bursts: 3
}

function mountMetrics(value: AccountQualityMetrics | null, loading = false) {
  return mount(AccountQualityCell, {
    props: { metrics: value, asOf, loading, unavailable: false },
    global: globalOptions()
  })
}

const metricNames = ['tps', 'cache', 'five', 'overall', 'burst'] as const
const missing = { tps: '—', cache: '—', five: '—', overall: '—', burst: '—' }
const readings = { tps: '12.3 t/s', cache: '25.0%', five: '10.0%', overall: '2.0%', burst: '7.5%' }

function expectReadings(view: ReturnType<typeof mountMetrics>, expected: Record<typeof metricNames[number], string>) {
  // Match the reading beside its label, not counts or thresholds in accessible descriptions.
  const text = view.text().replace(/\s+/g, '')
  for (const name of metricNames) {
    expect(text).toContain((copy[name] + expected[name]).replace(/\s+/g, ''))
  }
}

describe('AccountQualityCell', () => {
  it('does not invent zeros for missing, unsampled or non-finite readings', async () => {
    const view = mountMetrics(null)
    expect(view.text()).toContain('—')
    await view.setProps({ metrics: {
      ...metrics, tps_samples: 0, cache_samples: 0, requests_5m: 0, requests: 0, stream_samples: 0
    } })
    expectReadings(view, missing)
    await view.setProps({ metrics: {
      ...metrics, avg_tps: null, cache_rate: NaN, error_rate_5m: null, error_rate: Infinity, burst_rate: null
    } })
    expectReadings(view, missing)
  })

  it('keeps measured zero speed and rates distinct from a missing sample', () => {
    const view = mountMetrics({
      ...metrics, avg_tps: 0, cache_rate: 0, error_rate_5m: 0, errors_5m: 0,
      error_rate: 0, errors: 0, burst_rate: 0, bursts: 0
    })
    expectReadings(view, { tps: '0.0 t/s', cache: '0.0%', five: '0.0%', overall: '0.0%', burst: '0.0%' })
  })

  it('uses the sample count for each window independently', () => {
    const view = mountMetrics({ ...metrics, requests_5m: 0, errors_5m: 0, error_rate_5m: 0 })
    expectReadings(view, { ...readings, five: '—' })
  })

  it('uses end-to-end TPS independently of samples with first-token timing', () => {
    const view = mountMetrics({ ...metrics, avg_tps: 20, tps_samples: 2, stream_samples: 0, burst_rate: null })
    expectReadings(view, { ...readings, tps: '20.0 t/s', burst: '—' })
    expect(view.get('dl [title]').attributes('title')).toContain(copy.tpsHint)
  })

  it('does not hide a fresh account when a different slice fails', async () => {
    const view = mountMetrics(null, true)
    const reading = { ...metrics, as_of: earlier }
    await view.setProps({ metrics: reading, loading: false, unavailable: true })
    expectReadings(view, readings)
    expect(view.get('dl [title]').attributes('title')).toContain(formatDateTimeToMinute(earlier, 'zh'))
    expect(view.find('button').exists()).toBe(false)
    expect(view.find('time').exists()).toBe(false)
    await view.setProps({ metrics: null })
    expect(view.get('button').text()).toBe(copy.retry)
    expect(view.find('dl').exists()).toBe(false)
  })

  it('marks stale data and expires it from the original measurement, even when retried', async () => {
    vi.useFakeTimers()
    onTestFinished(() => { vi.useRealTimers() })
    vi.setSystemTime(Date.parse(earlier) + 88_000)
    const view = mountMetrics(null)
    const reading = { ...metrics, as_of: earlier, stale: true }
    await view.setProps({ metrics: reading, unavailable: true })
    expectReadings(view, readings)
    expect(view.get('time').attributes('datetime')).toBe(earlier)
    await view.get('button').trigger('click')
    expect(view.emitted('retry')).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1000)
    await view.setProps({ loading: true })
    expect(view.find('time').exists()).toBe(true)
    await view.setProps({ metrics: { ...reading }, loading: false })
    await vi.advanceTimersByTimeAsync(1000)
    expect(view.find('dl').exists()).toBe(false)
    expect(view.find('time').exists()).toBe(false)
    expect(view.get('button').text()).toBe(copy.retry)
    await view.setProps({ metrics: { ...metrics, as_of: new Date().toISOString() }, unavailable: false })
    expectReadings(view, readings)
    expect(view.find('button').exists()).toBe(false)
  })

  it('reuses only same-viewer fresh overlapping rows until the new page arrives', async () => {
    const reading = { ...metrics, as_of: new Date().toISOString() }
    batch.mockResolvedValueOnce(result({ 1: summary({ metrics: reading }), 2: summary({ metrics: reading }) }))
    const refresh = pendingBatch()
    const { accounts, viewer, state } = setup([account(1), account(2)])
    await flushPromises()
    accounts.value = [account(2), account(3)]
    expect(Object.keys(state.rows.value)).toEqual(['2'])
    expect(state.loading.value).toBe(true)
    refresh.resolve(result({ 2: summary({ metrics: reading }), 3: summary() }))
    await flushPromises()
    expect(Object.keys(state.rows.value)).toEqual(['2', '3'])
    batch.mockResolvedValueOnce(result({}))
    viewer.value = 2
    expect(state.rows.value).toEqual({})
    await flushPromises()
  })

  it('does not display a retained transport failure as a fresh reading forever', async () => {
    vi.useFakeTimers()
    onTestFinished(() => { vi.useRealTimers() })
    vi.setSystemTime(Date.parse(earlier) + 89_000)
    const reading = { ...metrics, as_of: earlier }
    batch.mockResolvedValueOnce(result({ 1: summary({ metrics: reading }) }))
    const { state } = setup()
    await flushPromises()
    batch.mockRejectedValueOnce(new Error('read failed'))
    await state.refresh()
    expect(state.rows.value[1].metrics?.stale).toBe(true)
    const view = mountMetrics(state.rows.value[1].metrics)
    await view.setProps({ unavailable: state.failed.value })
    expectReadings(view, readings)
    expect(view.get('time').attributes('datetime')).toBe(earlier)
    await vi.advanceTimersByTimeAsync(1000)
    expect(view.find('dl').exists()).toBe(false)
    expect(view.get('button').text()).toBe(copy.retry)
  })

  it('shows query failure reasons without offering useless retries for truncated windows', async () => {
    const view = mountMetrics(null, false)
    await view.setProps({ unavailable: true, status: 'busy' })
    expect(view.get('button').text()).toBe(copy.metricsBusy)
    await view.setProps({ status: 'timeout' })
    expect(view.get('button').text()).toBe(copy.metricsTimeout)
    await view.setProps({ status: 'limit' })
    expect(view.find('button').exists()).toBe(false)
    expect(view.text()).toContain(copy.metricsLimit)
  })

  it('keeps known metrics during refresh and emits retry on unavailable metrics', async () => {
    const view = mountMetrics(null, true)
    expect(view.find('[aria-busy="true"]').exists()).toBe(true)
    await view.setProps({ metrics })
    expectReadings(view, readings)
    await view.setProps({ loading: false, unavailable: true })
    expect(view.get('button').text()).toContain(copy.retry)
    await view.get('button').trigger('click')
    expect(view.emitted('retry')).toHaveLength(1)
  })
})
