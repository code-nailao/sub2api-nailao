import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/api/client'
import { inflight as adminInflight, list } from '@/api/admin/usage'
import { inflight, query } from '@/api/usage'

vi.mock('@/i18n', () => ({ getLocale: () => 'en' }))

const adapter = apiClient.defaults.adapter
const requestUrl = vi.fn()
let payload: unknown

beforeEach(() => {
  payload = { items: [], total: 0 }
  requestUrl.mockClear()
  apiClient.defaults.adapter = async config => {
    requestUrl(apiClient.getUri(config))
    return {
      config, headers: {}, status: 200, statusText: 'OK',
      data: { code: 0, data: payload },
    }
  }
})

afterEach(() => { apiClient.defaults.adapter = adapter })

const asOf = '2001-02-03T12:00:00Z'
const item = {
  live_id: 'event-a', api_key_id: 3, request_id: 'client:lookup_A', model: 'fixture',
  started_at: asOf, updated_at: asOf, stage: 'streaming', stream: true,
  first_token_ms: 0, group_id: 4, group_name: 'Fixture group', input_tokens: 0, output_tokens: 8, turn: 1,
}
const privileged = { user_id: 5, user_email: 'viewer@example.test', account_id: 6, account_name: 'Fixture account', attempt_count: 1 }
const extra = { prompt: 'omitted', api_key: 'omitted', headers: 'omitted', upstream_request_id: 'omitted', actual_cost: 'omitted', user_agent: 'omitted' }
const snapshot = { available: true, as_of: asOf, items: [{ ...item, ...privileged, ...extra }], truncated: false }

describe('live usage transport', () => {
  it('keeps truncated coverage even when a scoped search finds no rows and supports nanosecond timestamps', async () => {
    const time = '2001-02-03T12:00:00.123456789Z'
    const waiting = {
      live_id: '00000000-0000-4000-8000-000000000001', api_key_id: 3, model: 'fixture',
      started_at: time, updated_at: time, stage: 'waiting', stream: false,
    }
    const result = { available: true, as_of: time, truncated: true, items: [waiting] }
    payload = result
    expect(await inflight({})).toEqual(result)
    expect(await inflight({ request_id: 'other' })).toEqual({ ...result, items: [] })
    expect(await adminInflight({ account_id: 8 })).toEqual({ ...result, items: [] })
  })

  it('unwraps the personal snapshot and only returns the user projection', async () => {
    payload = snapshot
    const result = await inflight({ request_prefix: 'lookup_A', api_key_id: 3, model: 'fixture' })
    expect(result).toEqual({ ...snapshot, items: [item] })
    const url = new URL(requestUrl.mock.lastCall?.[0], 'https://example.test')
    expect(url.pathname).toBe('/api/v1/usage/inflight')
    expect(Object.fromEntries(url.searchParams)).toEqual({ request_prefix: 'lookup_A', api_key_id: '3', model: 'fixture' })
  })

  it('preserves a validated explicit timezone together with the scoped prefix and key', async () => {
    payload = snapshot
    const params = { request_prefix: 'lookup_A', api_key_id: 3, model: 'fixture', timezone: 'UTC' }
    expect(await inflight(params)).toEqual({ ...snapshot, items: [item] })
    const url = new URL(requestUrl.mock.lastCall?.[0], 'https://example.test')
    expect(Object.fromEntries(url.searchParams)).toEqual({ ...params, api_key_id: '3' })
  })

  it('keeps only authorized administrative metadata and serializes a single exact ID', async () => {
    const query = { request_id: 'client:lookup_A', user_id: 5, group_id: 4, account_id: 6 }
    payload = { ...snapshot, truncated: true, items: [...snapshot.items, { ...item, ...privileged, user_id: 7 }] }
    const result = await adminInflight(query)
    expect(result).toEqual({ ...snapshot, truncated: true, items: [{ ...item, ...privileged }] })
    const url = new URL(requestUrl.mock.lastCall?.[0], 'https://example.test')
    expect(url.pathname).toBe('/api/v1/admin/usage/inflight')
    expect(Object.fromEntries(url.searchParams)).toEqual({ request_id: query.request_id, user_id: '5', group_id: '4', account_id: '6' })
  })

  it.each([
    { user_id: 1 }, { group_id: 1 }, { account_id: 1 }, { api_key_id: 0 }, { model: '  ' },
    { request_id: '' }, { request_id: ['array'] }, { request_id: 'sk-fake' }, { request_prefix: 'client:short' },
    { request_id: 'full', request_prefix: 'lookup_A' }, { request_lookup: 'full' }, { page: 1 },
    { timezone: 'Local' }, { timezone: 'not-a-zone' }, { timezone: ['UTC', 'UTC'] },
  ])('rejects an unsupported personal filter before sending a request %j', async params => {
    await expect(inflight(params as never)).rejects.toThrow('Invalid live usage filters')
    expect(requestUrl).not.toHaveBeenCalled()
  })

  it('omits unsafe optional values and flags invalid rows without inventing measurements', async () => {
    payload = { ...snapshot, items: [
      { ...item, request_id: 'client:sk-fake', group_name: 'Bearer dummy', first_token_ms: null, input_tokens: -1 },
      { ...item, stage: 'finished' }, { ...item, api_key_id: 0 }, { ...item, started_at: 'invalid' },
    ] }
    const result = await inflight({})
    expect(result.truncated).toBe(true)
    expect(result.items).toHaveLength(1)
    for (const key of ['request_id', 'group_name', 'first_token_ms', 'input_tokens']) expect(result.items[0]).not.toHaveProperty(key)
    expect(result.items[0].output_tokens).toBe(8)
  })

  it('does not expose a cached list on an unavailable or malformed response', async () => {
    payload = { ...snapshot, available: false }
    expect((await inflight({})).items).toEqual([])
    payload = { ...snapshot, as_of: 'not-a-time' }
    await expect(inflight({})).rejects.toThrow('Invalid live usage response')
  })
})

describe('admin usage lookup transport', () => {
  it.each(['usage', 'usage_and_recent_diagnostics'])('preserves %s coverage for summary and export pages', async coverage => {
    payload = {
      items: [{ request_id: 'local:fixture', request_match: 'message' }], total: 1,
      request_match_revision: 'opaque', request_match_coverage: coverage,
    }
    for (const view of ['summary', undefined] as const) {
      const admin = view ? await list({ request_lookup: 'msg_fixture' }, { view }) : await list({ request_lookup: 'msg_fixture' })
      const personal = view ? await query({ request_id: 'msg_fixture' }, { view }) : await query({ request_id: 'msg_fixture' })
      expect(admin).toEqual(payload)
      expect(personal).toEqual(payload)
    }
    for (const [url] of requestUrl.mock.calls) expect(url).not.toContain('request_match_coverage')
  })

  it('reads match state on the unwrapped data page for both roles without attaching it to a row', async () => {
    const result = { items: [{ request_id: 'client:fixture-A', request_match: 'client' }], total: 1,
      request_match_revision: 'opaque-fixture', request_match_incomplete: false }
    payload = result
    expect(await list({ request_lookup: 'fixture-A' })).toEqual(result)
    expect(await query({ request_id: 'fixture-A' })).toEqual(result)
    payload = { items: result.items, total: 1, request_match_incomplete: true }
    expect(await list({ request_lookup: 'fixture-A' })).toEqual(payload)
    expect(await query({ request_id: 'fixture-A' })).toEqual(payload)
  })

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
