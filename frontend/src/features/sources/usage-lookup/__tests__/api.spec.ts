import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/api/client'
import { list } from '@/api/admin/usage'

vi.mock('@/i18n', () => ({ getLocale: () => 'en' }))

const adapter = apiClient.defaults.adapter
const requestUrl = vi.fn()

beforeEach(() => {
  requestUrl.mockClear()
  apiClient.defaults.adapter = async config => {
    requestUrl(apiClient.getUri(config))
    return {
      config, headers: {}, status: 200, statusText: 'OK',
      data: { code: 0, data: { items: [], total: 0 } },
    }
  }
})

afterEach(() => { apiClient.defaults.adapter = adapter })

describe('admin usage lookup transport', () => {
  it('serializes only exact lookup parameters and pagination/sort on the wire', async () => {
    await list({
      request_lookup: 'upstream:Test-A',
      usage_log_id: '9007199254740993',
      page: 2,
      page_size: 20,
      sort_by: 'model',
      sort_order: 'asc',
      start_date: '2001-01-01',
      end_date: '2001-01-02',
      exact_total: true,
      user_id: 3,
      timezone: 'UTC',
    })

    expect(requestUrl).toHaveBeenCalledTimes(1)
    const url = new URL(requestUrl.mock.lastCall?.[0], 'https://example.test')
    expect(url.pathname).toBe('/api/v1/admin/usage')
    expect(Object.fromEntries(url.searchParams)).toEqual({
      request_lookup: 'upstream:Test-A', usage_log_id: '9007199254740993',
      page: '2', page_size: '20', sort_by: 'model', sort_order: 'asc',
    })
  })

  it('retains standard filters and browser timezone on a regular list', async () => {
    await list({ user_id: 3, start_date: '2001-01-01', exact_total: false })
    const url = new URL(requestUrl.mock.lastCall?.[0], 'https://example.test')
    expect(Object.fromEntries(url.searchParams)).toEqual({
      user_id: '3', start_date: '2001-01-01', exact_total: 'false', timezone: expect.any(String),
    })
  })
})
