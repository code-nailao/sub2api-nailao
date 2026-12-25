import { expect, it, vi } from 'vitest'
import { qualityAPI } from '../api'

const post = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { post } }))

it('uses the lightweight summary request and sends only account IDs to the metrics endpoint', async () => {
  const signal = new AbortController().signal
  const data = { rows: {}, as_of: '', metrics_unavailable: false }
  post.mockResolvedValue({ data })
  expect(await qualityAPI.batch([1], false, signal)).toBe(data)
  expect(await qualityAPI.metricsBatch([1], signal)).toBe(data)
  expect(post.mock.calls).toEqual([
    ['/admin/accounts/quality-batch', { account_ids: [1], include_metrics: false }, { signal }],
    ['/admin/accounts/quality-metrics-batch', { account_ids: [1] }, { signal }]
  ])
})
