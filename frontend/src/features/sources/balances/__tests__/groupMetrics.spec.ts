import { effectScope, ref, type EffectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { adminAPI } from '@/api/admin'
import { useWalletGroupMetrics, type GroupCapacity, type GroupUsage } from '../groupMetrics'

const capacityRow: GroupCapacity = {
  group_id: 1,
  concurrency_used: 0,
  concurrency_max: 4,
  sessions_used: 0,
  sessions_max: 0,
  rpm_used: 0,
  rpm_max: 0
}
const usageRow: GroupUsage = { group_id: 1, today_cost: 0, yesterday_cost: 0, total_cost: 0 }
const scopes: EffectScope[] = []

function setup(enabled = ref(true)) {
  const scope = effectScope()
  scopes.push(scope)
  return { scope, state: scope.run(() => useWalletGroupMetrics(enabled))! }
}

afterEach(() => {
  scopes.splice(0).forEach(scope => scope.stop())
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('group management summaries', () => {
  it('loads only in group mode, distinguishes failures and stops after disposal', async () => {
    const enabled = ref(false)
    const capacity = vi.spyOn(adminAPI.groups, 'getCapacitySummary').mockResolvedValue([capacityRow])
    const usage = vi.spyOn(adminAPI.groups, 'getUsageSummary').mockResolvedValue([usageRow])
    const { scope, state } = setup(enabled)
    expect(capacity).not.toHaveBeenCalled()
    enabled.value = true
    await flushPromises()
    expect(state.usage.value.get(1)?.today_cost).toBe(0)
    expect(state.usageFailed.value).toBe(false)
    usage.mockRejectedValueOnce(new Error('unavailable'))
    await state.refresh()
    expect(state.usageFailed.value).toBe(true)
    expect(state.capacityFailed.value).toBe(false)
    expect(state.capacity.value.get(1)?.concurrency_used).toBe(0)
    scope.stop()
    await state.refresh()
    expect(usage).toHaveBeenCalledTimes(2)
  })

  it('discards a response after switching away and reloads if switched back while pending', async () => {
    const enabled = ref(true)
    let resolve!: (value: GroupCapacity[]) => void
    const capacity = vi.spyOn(adminAPI.groups, 'getCapacitySummary')
      .mockImplementationOnce(() => new Promise(done => { resolve = done }))
      .mockResolvedValue([{ ...capacityRow, concurrency_used: 2 }])
    vi.spyOn(adminAPI.groups, 'getUsageSummary').mockResolvedValue([usageRow])
    const { state } = setup(enabled)
    await flushPromises()
    enabled.value = false
    enabled.value = true
    expect(state.usage.value.size).toBe(0)
    expect(capacity).toHaveBeenCalledTimes(1)
    resolve([capacityRow])
    await flushPromises()
    expect(capacity).toHaveBeenCalledTimes(2)
    expect(state.capacity.value.get(1)?.concurrency_used).toBe(2)
  })

  it('keeps capacity current during slow usage and retries failures at the usage interval', async () => {
    vi.useFakeTimers()
    let reject!: (reason: Error) => void
    const capacity = vi.spyOn(adminAPI.groups, 'getCapacitySummary')
      .mockResolvedValueOnce([capacityRow])
      .mockResolvedValue([{ ...capacityRow, concurrency_used: 1 }])
    const usage = vi.spyOn(adminAPI.groups, 'getUsageSummary')
      .mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail }))
      .mockResolvedValue([usageRow])
    const { state } = setup()
    await vi.advanceTimersByTimeAsync(0)
    expect(state.capacity.value.get(1)?.concurrency_used).toBe(0)
    await vi.advanceTimersByTimeAsync(15_000)
    expect(capacity).toHaveBeenCalledTimes(2)
    expect(state.capacity.value.get(1)?.concurrency_used).toBe(1)
    reject(new Error('unavailable'))
    await vi.advanceTimersByTimeAsync(30_000)
    expect(usage).toHaveBeenCalledTimes(1)
    expect(state.usageFailed.value).toBe(true)
    await vi.advanceTimersByTimeAsync(15_000)
    expect(usage).toHaveBeenCalledTimes(2)
    expect(state.usageFailed.value).toBe(false)
  })

  it('pauses polling in a hidden tab and reloads both summaries immediately on return', async () => {
    vi.useFakeTimers()
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const capacity = vi.spyOn(adminAPI.groups, 'getCapacitySummary').mockResolvedValue([capacityRow])
    const usage = vi.spyOn(adminAPI.groups, 'getUsageSummary').mockResolvedValue([usageRow])
    const { state } = setup()
    await vi.advanceTimersByTimeAsync(0)
    expect(capacity).toHaveBeenCalledTimes(1)
    expect(usage).toHaveBeenCalledTimes(1)
    visibility.mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(60_000)
    expect(capacity).toHaveBeenCalledTimes(1)
    expect(usage).toHaveBeenCalledTimes(1)
    expect(state.usage.value.size).toBe(0)
    visibility.mockReturnValue('visible')
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(0)
    expect(capacity).toHaveBeenCalledTimes(2)
    expect(usage).toHaveBeenCalledTimes(2)
  })
})
