import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../client'
import { getDashboardSnapshotV2, getDashboardStats, getDashboardTrend } from '../usage'

const range = { start_date: '2024-01-02', end_date: '2025-12-31', granularity: 'day', timezone: 'UTC' } as const

beforeEach(() => {
  vi.spyOn(apiClient, 'get').mockResolvedValue({ data: {} })
})

afterEach(() => vi.restoreAllMocks())

describe('personal dashboard requests', () => {
  it('gives the overview and activity calendar two minutes and forwards cancellation', async () => {
    const overview = new AbortController()
    const activity = new AbortController()
    await getDashboardStats(overview.signal)
    await getDashboardTrend(range, activity.signal)
    expect(apiClient.get).toHaveBeenNthCalledWith(1, '/usage/dashboard/stats', {
      signal: overview.signal,
      timeout: 120_000
    })
    expect(apiClient.get).toHaveBeenNthCalledWith(2, '/usage/dashboard/trend', {
      params: range,
      signal: activity.signal,
      timeout: 120_000
    })
  })

  it('keeps chart snapshots and the shared client on the default timeout', async () => {
    const params = { ...range, start_date: '2025-12-25', include_trend: true, include_model_stats: true }
    await getDashboardStats()
    await getDashboardTrend(range)
    await getDashboardSnapshotV2(params)
    expect(apiClient.get).toHaveBeenLastCalledWith('/usage/dashboard/snapshot-v2', { params })
    expect(apiClient.defaults.timeout).toBe(30_000)
  })

  it('propagates a timeout and makes a new request only on manual retry', async () => {
    const timeout = Object.assign(new Error('Timed out'), { code: 'ECONNABORTED' })
    const data = { ...range, trend: [] }
    vi.mocked(apiClient.get).mockRejectedValueOnce(timeout).mockResolvedValueOnce({ data })
    await expect(getDashboardTrend(range)).rejects.toBe(timeout)
    expect(apiClient.get).toHaveBeenCalledOnce()
    await expect(getDashboardTrend(range)).resolves.toBe(data)
    expect(apiClient.get).toHaveBeenCalledTimes(2)
  })
})
