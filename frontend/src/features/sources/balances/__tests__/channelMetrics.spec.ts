import { flushPromises } from '@vue/test-utils'
import { effectScope, ref, type EffectScope } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useWalletChannelMetrics, walletChannelMetricsAPI } from '../channelMetrics'

const scopes: EffectScope[] = []
const date = '2026-01-01T00:00:00Z'
type MetricsResult = Awaited<ReturnType<typeof walletChannelMetricsAPI.list>>

function metrics(ids: number[], current = 2): MetricsResult {
  return {
    generated_at: date,
    window_start: date,
    window_end: date,
    timezone: 'UTC',
    channels: ids.map(id => ({
      account_id: id,
      concurrency: 5,
      current_concurrency: current,
      usage: { requests: 10, tokens: 20, cost: 1, user_cost: 2 }
    }))
  }
}

function deferredMetrics() {
  let finish!: (value: MetricsResult) => void
  const result = new Promise<MetricsResult>(resolve => { finish = resolve })
  return { result, finish }
}

function setup(initialIDs: number[]) {
  const scope = effectScope()
  scopes.push(scope)
  const ids = ref(initialIDs)
  return { ids, state: scope.run(() => useWalletChannelMetrics(ids))! }
}

afterEach(() => {
  scopes.splice(0).forEach(scope => scope.stop())
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('upstream channel metrics', () => {
  it('caps batch size for a large wallet and retains every channel', async () => {
    const ids = Array.from({ length: 101 }, (_, i) => i + 1)
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockImplementation(async batch => metrics(batch))
    const { state } = setup(ids)
    await flushPromises()

    expect(list.mock.calls.map(([batch, includeUsage]) => [batch.length, includeUsage])).toEqual([[100, true], [1, true]])
    expect(Object.keys(state.byID.value)).toHaveLength(ids.length)
    expect(state.loading.value).toBe(false)
  })

  it('never applies a late response for a different page', async () => {
    let finishOld!: (data: MetricsResult) => void
    const firstResponse = new Promise<MetricsResult>(resolve => { finishOld = resolve })
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockReturnValueOnce(firstResponse)
      .mockResolvedValueOnce(metrics([2]))
    const { ids, state } = setup([1])
    ids.value = [2]
    await flushPromises()

    expect(list.mock.calls[0][2].aborted).toBe(true)
    expect(state.byID.value[2]?.current_concurrency).toBe(2)
    finishOld(metrics([1]))
    await flushPromises()
    expect(Object.keys(state.byID.value)).toEqual(['2'])
  })

  it('keeps last known metrics on failure without turning missing data into zero', async () => {
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce(metrics([1], 0))
      .mockRejectedValueOnce(new Error('Read failed'))
    const { state } = setup([1, 2])
    await flushPromises()

    expect(state.byID.value[1]?.current_concurrency).toBe(0)
    expect(state.byID.value[1]?.concurrencyFailed).toBe(false)
    expect(state.byID.value[2]).toMatchObject({ current_concurrency: null, usage: null, concurrencyFailed: true, usageFailed: true })
    await state.refresh()

    expect(list).toHaveBeenCalledTimes(2)
    expect(state.byID.value[1]).toMatchObject({ current_concurrency: 0, usage: { requests: 10 }, concurrencyFailed: true, usageFailed: true })
    expect(state.byID.value[2]?.current_concurrency).toBeNull()
    expect(state.loading.value).toBe(false)
  })

  it('polls concurrency and prioritizes refreshing usage when its minute is due', async () => {
    vi.useFakeTimers()
    const visible = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const partial = metrics([1], 3)
    partial.channels[0].usage = null
    const full = metrics([1], 4)
    full.channels[0].usage = { requests: 11, tokens: 22, cost: 1, user_cost: 2 }
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce(metrics([1]))
      .mockResolvedValueOnce(partial).mockResolvedValueOnce(partial).mockResolvedValueOnce(partial)
      .mockResolvedValueOnce(full)
    const { state } = setup([1])
    await flushPromises()
    await vi.advanceTimersByTimeAsync(15_000)

    expect(list.mock.calls.map(([, includeUsage]) => includeUsage)).toEqual([true, false])
    expect(state.byID.value[1]).toMatchObject({ current_concurrency: 3, usage: { requests: 10 }, usageFailed: false })
    await vi.advanceTimersByTimeAsync(45_000)

    expect(list.mock.calls.map(([, includeUsage]) => includeUsage)).toEqual([true, false, false, false, true])
    expect(state.byID.value[1]).toMatchObject({ current_concurrency: 4, usage: { requests: 11 }, usageFailed: false })
    expect(visible).toHaveBeenCalled()
  })

  it('reuses successful usage on filter changes, fetches only missing ids and bypasses the cache on refresh', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const later = '2026-01-01T00:00:25Z'
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce(metrics([1, 2]))
      .mockImplementation(async batch => ({ ...metrics(batch), window_end: later }))
    const { ids, state } = setup([1, 2])
    await flushPromises()
    ids.value = [2, 3, 3]
    await flushPromises()
    ids.value = [1, 2, 3]
    await flushPromises()
    expect(list.mock.calls.map(([batch, include]) => [batch, include])).toEqual([
      [[1, 2], true], [[3], true], [[1], false]
    ])
    expect(state.byID.value[1]?.usage?.requests).toBe(10)
    expect(state.byID.value[1]?.usageWindow?.window_end).toBe(date)
    expect(state.byID.value[3]?.usageWindow?.window_end).toBe(later)
    await state.refresh()
    expect(list.mock.calls.at(-1)?.slice(0, 2)).toEqual([[1, 2, 3], true])
    ids.value = []
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60_000)
    ids.value = [2]
    await flushPromises()
    expect(list.mock.calls.at(-1)?.slice(0, 2)).toEqual([[2], true])
  })

  it('keeps polling concurrency during a slow usage read and ignores its older concurrency values', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const slow = deferredMetrics()
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockReturnValueOnce(slow.result)
      .mockResolvedValueOnce(metrics([1], 2)).mockResolvedValueOnce(metrics([1], 3)).mockResolvedValueOnce(metrics([1], 4))
    const { state } = setup([1])
    await vi.advanceTimersByTimeAsync(999)
    expect(list).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(state.byID.value[1]?.current_concurrency).toBe(2)
    await vi.advanceTimersByTimeAsync(29_000)
    expect(list.mock.calls.map(([, include]) => include)).toEqual([true, false, false, false])
    expect(state.byID.value[1]).toMatchObject({ current_concurrency: 4, usage: null, usageFailed: false })
    slow.finish(metrics([1], 2))
    await flushPromises()
    expect(state.byID.value[1]).toMatchObject({ current_concurrency: 4, usage: { requests: 10 } })
  })

  it('backs up only the visible pending ids when a periodic usage refresh is slow', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const slow = deferredMetrics()
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockImplementation(async batch => metrics(batch, 3))
    const { ids, state } = setup([1, 2])
    await vi.advanceTimersByTimeAsync(45_000)
    expect(list.mock.calls.map(([, include]) => include)).toEqual([true, false, false, false])
    list.mockReturnValueOnce(slow.result)
    await vi.advanceTimersByTimeAsync(15_000)
    ids.value = [2]
    await vi.advanceTimersByTimeAsync(1000)
    expect(list.mock.calls.slice(-2).map(call => call.slice(0, 2))).toEqual([[[1, 2], true], [[2], false]])
    slow.finish(metrics([1, 2], 1))
    await flushPromises()
    expect(state.byID.value[2]?.current_concurrency).toBe(3)
    expect(state.byID.value[1]).toBeUndefined()
  })

  it('backs up queued chunks once, without re-reading a fast first chunk', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const slow = deferredMetrics()
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockImplementation(async batch => metrics(batch))
      .mockResolvedValueOnce(metrics(Array.from({ length: 100 }, (_, i) => i + 1)))
      .mockReturnValueOnce(slow.result)
    setup(Array.from({ length: 201 }, (_, i) => i + 1))
    await vi.advanceTimersByTimeAsync(1_000)
    expect(list.mock.calls.map(([batch, include]) => [batch[0], batch.length, include])).toEqual([
      [1, 100, true], [101, 100, true], [101, 100, false], [201, 1, false]
    ])
    slow.finish(metrics(list.mock.calls[1][0]))
    await vi.advanceTimersByTimeAsync(1_000)
    expect(list).toHaveBeenCalledTimes(5)
    expect(list.mock.calls[4].slice(0, 2)).toEqual([[201], true])
  })

  it('retains overlapping in-flight ids without duplicating the request or restoring hidden channels', async () => {
    const slow = deferredMetrics()
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockReturnValueOnce(slow.result)
      .mockResolvedValueOnce(metrics([3]))
    const { ids, state } = setup([1, 2])
    ids.value = [2, 3]
    await flushPromises()
    const refresh = state.refresh()
    expect(list.mock.calls[0][2].aborted).toBe(false)
    slow.finish(metrics([1, 2]))
    await refresh
    expect(list.mock.calls.map(([batch]) => batch)).toEqual([[1, 2], [3]])
    expect(Object.keys(state.byID.value)).toEqual(['2', '3'])
  })

  it('does not reuse failed reads, keeps genuine zeroes and preserves the last same-day value with a timeout label', async () => {
    const first = metrics([1, 2])
    first.channels[0].usage = { requests: 0, tokens: 0, cost: 0, user_cost: 0 }
    first.channels[1].usage = null
    first.channels[1].usage_error = true
    const timeout = metrics([1])
    timeout.channels[0].usage = null
    timeout.channels[0].usage_error = true
    timeout.channels[0].usage_error_reason = 'timeout'
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce(first)
      .mockResolvedValueOnce(timeout).mockResolvedValueOnce(metrics([1, 2]))
      .mockRejectedValueOnce({ code: 'ECONNABORTED' })
    const { ids, state } = setup([1, 2])
    await flushPromises()
    expect(state.byID.value[2]).toMatchObject({ usage: null, usage_error_reason: 'unavailable' })
    ids.value = [1]
    await flushPromises()
    await state.refresh()
    expect(state.byID.value[1]).toMatchObject({ usage: { requests: 0 }, usageFailed: true, usage_error_reason: 'timeout' })
    ids.value = []
    await flushPromises()
    ids.value = [1, 2]
    await flushPromises()
    expect(list.mock.calls.at(-1)?.slice(0, 2)).toEqual([[1, 2], true])
    expect(state.byID.value[1]?.usageFailed).toBe(false)
    await state.refresh()
    expect(state.byID.value[2]?.usage_error_reason).toBe('timeout')
  })

  it('expires visible and cached usage at site midnight even on a failed refresh and ignores a late previous-day result', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const before = {
      ...metrics([1, 2]), timezone: 'Asia/Shanghai',
      window_start: '2026-01-01T00:00:00+08:00', window_end: '2026-01-01T15:59:55Z'
    }
    const slow = deferredMetrics()
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce(before)
      .mockReturnValueOnce(slow.result).mockResolvedValueOnce(before).mockRejectedValueOnce({ status: 504 })
      .mockResolvedValueOnce({ ...metrics([2]), timezone: 'Asia/Shanghai',
        window_start: '2026-01-02T00:00:00+08:00', window_end: '2026-01-01T16:00:05Z' })
    const { ids, state } = setup([1, 2])
    await flushPromises()
    ids.value = [1]
    await flushPromises()
    void state.refresh()
    await vi.advanceTimersByTimeAsync(5_000)
    expect(list.mock.calls[1][2].aborted).toBe(true)
    slow.finish(before)
    await flushPromises()
    expect(state.byID.value[1]).toMatchObject({ current_concurrency: 2, usage: null, usage_error_reason: 'timeout' })
    expect(state.byID.value[1]?.usageWindow).toBeNull()
    ids.value = [2]
    await flushPromises()
    expect(list.mock.calls.at(-1)?.slice(0, 2)).toEqual([[2], true])
    expect(state.byID.value[2]?.usageWindow?.window_start).toBe('2026-01-02T00:00:00+08:00')
  })

  it('also detects a changed day from concurrency-only responses and refreshes usage once', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const tomorrow = '2026-01-02T00:00:00Z'
    const following = { ...metrics([1], 3), window_start: tomorrow, window_end: tomorrow }
    const pending = deferredMetrics()
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce(metrics([1]))
      .mockResolvedValueOnce(following).mockReturnValueOnce(pending.result)
    const { state } = setup([1])
    await flushPromises()
    await vi.advanceTimersByTimeAsync(15_000)
    expect(list.mock.calls.map(([, include]) => include)).toEqual([true, false, true])
    expect(state.byID.value[1]).toMatchObject({ usage: null, current_concurrency: 3 })
    expect(state.byID.value[1]?.usageWindow).toBeNull()
    pending.finish(following)
    await flushPromises()
    expect(state.byID.value[1]?.usageWindow?.window_start).toBe(tomorrow)
  })

  it('uses the supplied next window boundary even when the site zone is unknown to Intl', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce({
      ...metrics([1]), timezone: 'Legacy/Local', window_end: '2026-01-01T22:59:58Z',
      next_window_start: '2026-01-01T23:00:00Z'
    }).mockRejectedValueOnce(new Error('offline'))
    const { state } = setup([1])
    await flushPromises()
    expect(state.byID.value[1]?.usage).toBeTruthy()
    await vi.advanceTimersByTimeAsync(2000)
    expect(state.byID.value[1]?.usage).toBeNull()
  })

  it('keeps successful reads from a legacy server with an unsupported timezone', async () => {
    vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce({ ...metrics([1]), timezone: 'Legacy/Local' })
    const { state } = setup([1])
    await flushPromises()
    expect(state.byID.value[1]).toMatchObject({ usage: { requests: 10 }, usageFailed: false })
  })

  it('expires usage on a site day shortened by daylight saving time', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValueOnce({
      ...metrics([1]), timezone: 'America/New_York',
      window_start: '2026-03-08T00:00:00-05:00', window_end: '2026-03-08T23:59:58-04:00'
    }).mockRejectedValueOnce(new Error('offline'))
    const { state } = setup([1])
    await flushPromises()
    expect(state.byID.value[1]?.usage).toBeTruthy()
    await vi.advanceTimersByTimeAsync(2000)
    expect(state.byID.value[1]?.usage).toBeNull()
  })
})
