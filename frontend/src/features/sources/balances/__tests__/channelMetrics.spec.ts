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
})
