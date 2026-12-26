import { expect, it, vi } from 'vitest'
import { qualityAPI } from '../api'

const post = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { post } }))

it('sends the selected window only to the metrics endpoint', async () => {
  const signal = new AbortController().signal
  const summary = { rows: {}, as_of: '', metrics_unavailable: false }
  const metrics = { ...summary, window_hours: 12 }
  post.mockResolvedValueOnce({ data: summary }).mockResolvedValueOnce({ data: metrics })
  expect(await qualityAPI.batch([1], false, signal)).toBe(summary)
  expect(await qualityAPI.metricsBatch([1], 12, signal)).toBe(metrics)
  expect(post.mock.calls).toEqual([
    ['/admin/accounts/quality-batch', { account_ids: [1], include_metrics: false }, { signal }],
    ['/admin/accounts/quality-metrics-batch', { account_ids: [1], window_hours: 12 }, { signal }]
  ])
})
