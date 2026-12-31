import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/api/client'
import { list } from '@/api/admin/usage'
import { query } from '@/api/usage'

vi.mock('@/i18n', () => ({ getLocale: () => 'en' }))

const adapter = apiClient.defaults.adapter
const requests: URLSearchParams[] = []

beforeEach(() => {
  requests.length = 0
  apiClient.defaults.adapter = async config => {
    const [, search] = apiClient.getUri(config).split('?')
    requests.push(new URLSearchParams(search))
    return { config, headers: {}, status: 200, statusText: 'OK', data: { code: 0, data: { items: [] } } }
  }
})

afterEach(() => { apiClient.defaults.adapter = adapter })

describe('usage list projections', () => {
  it('preserves exact lookup parameters and never adds the summary to a later export', async () => {
    const params = { request_lookup: 'client:fixture', usage_log_id: '9007199254740993', page: 2, start_date: '2020-01-01' }
    await list(params, { view: 'summary' })
    await list(params)
    expect(Object.fromEntries(requests[0])).toEqual({
      request_lookup: params.request_lookup, usage_log_id: params.usage_log_id, page: '2', view: 'summary'
    })
    expect(requests[1].has('view')).toBe(false)
    expect(params).not.toHaveProperty('view')
  })

  it('opts in per browser request for both scopes, independent of filters', async () => {
    const params = { request_prefix: 'example_', start_date: '2020-01-01', end_date: '2020-01-02' }
    await list(params, { view: 'summary' })
    await query(params, { view: 'summary' })
    await query(params)
    for (const q of requests.slice(0, 2)) {
      expect(q.get('view')).toBe('summary')
      expect(q.get('request_prefix')).toBe(params.request_prefix)
      expect(q.get('start_date')).toBe(params.start_date)
    }
    expect(requests[2].has('view')).toBe(false)
  })
})
