import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../client'
import {
  getBatchUserCumulativeSpend,
  getBatchUsersUsage,
  getModelStats,
  getSiteActivity,
  getSnapshotV2,
  getStats,
  getUsageTrend,
  getUserBreakdown,
  getUserSpendingRanking,
  getUserUsageTrend
} from '../admin/dashboard'

const dateRange = { start_date: '2026-01-01', end_date: '2026-01-02' }

beforeEach(() => {
  vi.spyOn(apiClient, 'get').mockResolvedValue({ data: {} })
})

afterEach(() => vi.restoreAllMocks())

describe('admin dashboard request timeout', () => {
  it('requests only published totals with cancellation and keeps the rolling payload unchanged', async () => {
    const { signal } = new AbortController()
    const post = vi.spyOn(apiClient, 'post').mockResolvedValue({ data: {} })
    const ids = [1, 2]
    await getBatchUserCumulativeSpend(ids, signal)
    await getBatchUsersUsage(ids)
    expect(post).toHaveBeenNthCalledWith(1, '/admin/dashboard/users-usage', {
      user_ids: ids, cumulative_only: true
    }, { signal })
    expect(post).toHaveBeenNthCalledWith(2, '/admin/dashboard/users-usage', { user_ids: ids })
  })

  it.each([
    ['trend', getUsageTrend],
    ['models', getModelStats],
    ['users-trend', getUserUsageTrend],
    ['users-ranking', getUserSpendingRanking],
    ['user-breakdown', getUserBreakdown]
  ] as const)('gives %s two minutes while keeping its cancellation signal', async (route, load) => {
    const { signal } = new AbortController()
    await load(dateRange, signal)
    expect(apiClient.get).toHaveBeenCalledWith(`/admin/dashboard/${route}`, {
      params: dateRange,
      signal,
      timeout: 120_000
    })
  })

  it('loads the unfiltered site calendar through its own bounded endpoint', async () => {
    const { signal } = new AbortController()
    await getSiteActivity(signal)
    expect(apiClient.get).toHaveBeenCalledWith('/admin/dashboard/activity', { signal, timeout: 8000 })
  })

  it('leaves the overview and the shared client on the default timeout', async () => {
    const { signal } = new AbortController()
    const params = {
      include_stats: true,
      include_trend: false,
      include_model_stats: false,
      include_group_stats: false,
      include_users_trend: false
    }
    await getModelStats(dateRange)
    await getSnapshotV2(params, signal)
    await getStats()
    expect(apiClient.get).toHaveBeenNthCalledWith(2, '/admin/dashboard/snapshot-v2', { params, signal })
    expect(apiClient.get).toHaveBeenNthCalledWith(3, '/admin/dashboard/stats')
    expect(apiClient.defaults.timeout).toBe(30_000)
  })

  it('propagates a timeout to the caller and allows a fresh request on manual retry', async () => {
    const timeout = Object.assign(new Error('Timed out'), { code: 'ECONNABORTED' })
    const data = { models: [] }
    vi.mocked(apiClient.get).mockRejectedValueOnce(timeout).mockResolvedValueOnce({ data })

    await expect(getModelStats(dateRange)).rejects.toBe(timeout)
    expect(apiClient.get).toHaveBeenCalledTimes(1)
    await expect(getModelStats(dateRange)).resolves.toBe(data)
    expect(apiClient.get).toHaveBeenCalledTimes(2)
  })
})
