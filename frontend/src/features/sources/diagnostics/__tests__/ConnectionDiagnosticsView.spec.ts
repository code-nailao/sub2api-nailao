import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh/core'
import en from '@/i18n/locales/en/core'
import zhAdmin from '@/i18n/locales/zh/admin/shared'
import enAdmin from '@/i18n/locales/en/admin/shared'
import Select from '@/components/common/Select.vue'
import ConnectionDiagnosticsView from '../ConnectionDiagnosticsView.vue'
import type { Connection, ConnectionDetail, ConnectionPage } from '../api'

const { get, copy } = vi.hoisted(() => ({ get: vi.fn(), copy: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const endpoint = '/admin/connections'
const row: Connection = {
  id: 'opaque:row', created_at: '2026-01-01T00:00:00Z', started_at: null,
  request_id: 'gateway:test', client_request_id: 'client:test', upstream_request_id: 'upstream:test',
  usage_request_id: 'usage:test', model: 'test-model', account_id: 7, stream: false,
  status_code: 200, upstream_status_code: null, outcome: 'unknown', has_error: false,
  zero_output: null, input_tokens: null, output_tokens: 0, billing_type: null,
  actual_cost: null, currency: null, total_ms: 0, first_token_ms: null, first_visible_ms: null,
  attempt_count: null, sources: ['usage']
}
const stages = ['read_body', 'auth', 'routing', 'connect', 'first_byte', 'upstream',
  'first_token', 'first_visible', 'forward', 'response', 'total'] as const

function page(fields: Partial<ConnectionPage> = {}) {
  return { data: { items: [row], page: 1, page_size: 20, has_more: false, truncated: false, ...fields } }
}

function detail(fields: Partial<ConnectionDetail> = {}) {
  return { data: {
    ...row, events: [], attempts: [],
    timeline: stages.map(stage => ({
      stage, ms: stage === 'read_body' ? 0 : null, source: stage === 'read_body' ? 'timing' : null
    })),
    ...fields
  } }
}

async function render(query = '', locale = 'zh') {
  const router = createRouter({
    history: createMemoryHistory(), routes: [{ path: endpoint, component: ConnectionDiagnosticsView }]
  })
  await router.push(endpoint + query)
  const i18n = createI18n({
    legacy: false, locale, messages: { zh: { ...zh, admin: zhAdmin }, en: { ...en, admin: enAdmin } }
  })
  const view = mount(ConnectionDiagnosticsView, {
    attachTo: document.body,
    global: { plugins: [router, i18n], stubs: { teleport: true } }
  })
  await flushPromises()
  return { view, router, i18n }
}

enableAutoUnmount(afterEach)
beforeEach(() => { vi.resetAllMocks() })
afterEach(() => { vi.restoreAllMocks() })

describe('request diagnostics', () => {
  it('uses a complete ID for the lookup and the encoded opaque key for a unique result', async () => {
    get.mockResolvedValueOnce(page()).mockResolvedValueOnce(detail())
    const { view, i18n } = await render('?request_id=gateway%3Atest')
    expect(get).toHaveBeenCalledWith(endpoint, {
      params: { request_id: row.request_id, page: 1, page_size: 20, hours: 168 }, signal: expect.any(AbortSignal)
    })
    expect(get).toHaveBeenLastCalledWith(endpoint + '/opaque%3Arow', { signal: expect.any(AbortSignal) })
    const drawer = view.get('[role=dialog]')
    expect(drawer.findAll('[data-stage]').map(el => el.attributes('data-stage'))).toEqual(stages)
    expect(drawer.get('[data-stage=read_body]').text()).toContain('0 ms')
    expect(drawer.get('[data-stage=auth]').text()).toContain('未采集')
    expect(view.get('form').text()).toContain('未采样仍可查已有用量和错误记录')
    expect(drawer.text()).toContain('未确认')
    expect(drawer.text()).toContain('零输出信号未采集')
    expect(drawer.text()).toContain('输出 Token0')
    expect(drawer.text()).toContain('实际费用未采集')
    expect(view.get('tbody').text()).not.toContain('零输出信号')
    for (const id of [row.request_id, row.client_request_id, row.upstream_request_id, row.usage_request_id]) {
      expect(drawer.text()).toContain(id)
    }
    await drawer.get('[aria-label="复制上游请求 ID"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(row.upstream_request_id)
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(view.text()).toContain('Connection diagnostics')
    expect(view.get('form').text()).toContain('Unsampled requests')
    expect(view.text()).toContain('Request timeline')
    expect(view.text()).toContain('First visible output')
    expect(view.text()).toContain('Unconfirmed')
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('shows independent signals, attempts, error phases and the original decimal cost', async () => {
    const observed: Connection = {
      ...row, outcome: 'completed', has_error: true, zero_output: true, billing_type: 'balance',
      currency: 'CNY', actual_cost: '0.0000000100', attempt_count: 3
    }
    get.mockResolvedValueOnce(page({ items: [observed] })).mockResolvedValueOnce(detail({
      ...observed,
      attempts: [{
        index: 3, account_id: 7, upstream_request_id: 'attempt:test', status_code: 200,
        outcome: 'completed', connect_ms: 0, first_byte_ms: 12, upstream_ms: null,
        first_token_ms: null, first_visible_ms: null, forward_ms: null
      }],
      events: [{
        at: null, kind: 'failover', phase: 'upstream', account_id: 8, status_code: null,
        upstream_status_code: 429, upstream_request_id: 'event:test'
      }]
    }))
    const { view } = await render()
    expect(view.get('tbody').text()).toContain('零输出信号')
    expect(view.get('tbody').text()).toContain('已完成')
    await view.get('tbody button').trigger('click')
    await flushPromises()
    const drawer = view.get('[role=dialog]')
    expect(drawer.get('details').text()).toContain('attempt:test')
    expect(drawer.get('details').text()).toContain('12 ms')
    expect(drawer.text()).toContain('保留 1 次，共 3 次')
    expect(drawer.get('article').text()).toContain('故障转移')
    expect(drawer.get('article').text()).toContain('event:test')
    expect(drawer.get('article').text()).toContain('429')
    expect(drawer.text()).toContain('0.0000000100 CNY')
  })

  it('applies the submitted filters to pagination, clears the incoming link and resets to the first page', async () => {
    get.mockResolvedValueOnce(page({ truncated: true })).mockResolvedValue(page({ has_more: true }))
    const { view, router } = await render('?request_id=initial')
    expect(view.text()).toContain('已达检索上限')
    expect(view.find('[role=dialog]').exists()).toBe(false)
    await view.get('[name=request_id]').setValue('  upstream:test ')
    await view.get('[name=account_id]').setValue('7')
    view.getComponent(Select).vm.$emit('update:modelValue', 6)
    for (const checkbox of view.findAll('form input[type=checkbox]')) await checkbox.setValue(true)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(router.currentRoute.value.query.request_id).toBeUndefined()
    const filters = { upstream_request_id: 'upstream:test', account_id: 7, hours: 6, zero_output: true, errors_only: true, page_size: 20 }
    expect(get).toHaveBeenCalledTimes(2)
    expect(get.mock.lastCall?.[1].params).toEqual({ ...filters, page: 1 })
    await view.get('[name=account_id]').setValue('8')
    await view.get('nav button:last-child').trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ ...filters, page: 2 })
    await view.get('form .btn-secondary').trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ page: 1, page_size: 20, hours: 24 })
  })

  it('rejects invalid deep links and invalid edits without sending a broader query', async () => {
    const { view } = await render('?request_id=client:authorization')
    expect(view.get('[role=alert]').text()).toContain('请求 ID')
    for (const id of ['bad/value', 'a'.repeat(129), 'two words', 'client:access_token']) {
      await view.get('[name=request_id]').setValue(id)
      await view.get('form').trigger('submit')
    }
    await view.get('[name=request_id]').setValue('valid')
    for (const account of ['0', '1e3', '-1', '9007199254740993']) {
      await view.get('[name=account_id]').setValue(account)
      await view.get('form').trigger('submit')
      expect(view.get('[role=alert]').text()).toContain('正整数')
    }
    expect(get).not.toHaveBeenCalled()
  })

  it('ignores stale lists and closed details when switching between deep links', async () => {
    let resolveList!: (value: ReturnType<typeof page>) => void
    let resolveDetail!: (value: ReturnType<typeof detail>) => void
    get.mockReturnValueOnce(new Promise(resolve => { resolveList = resolve }))
      .mockResolvedValueOnce(page())
      .mockReturnValueOnce(new Promise(resolve => { resolveDetail = resolve }))
      .mockResolvedValueOnce(page({ items: [] }))
    const { view, router } = await render('?request_id=older')
    await router.push(endpoint + '?request_id=latest')
    await flushPromises()
    expect(get.mock.calls[0][1].signal.aborted).toBe(true)
    expect(get.mock.calls[1][1].params.request_id).toBe('latest')
    expect(view.find('[role=dialog]').exists()).toBe(true)
    await view.get('[aria-label="Close modal"]').trigger('click')
    expect(get.mock.calls[2][1].signal.aborted).toBe(true)
    await router.push(endpoint)
    await flushPromises()
    resolveDetail(detail())
    resolveList(page())
    await flushPromises()
    expect(view.text()).toContain('没有匹配的记录')
    expect(view.find('[role=dialog]').exists()).toBe(false)
    expect(view.text()).not.toContain('test-model')
    expect(get).toHaveBeenCalledTimes(4)
  })

  it('retains results on refresh failure and only retries the requested read', async () => {
    get.mockResolvedValueOnce(page()).mockRejectedValueOnce({ status: 503, message: 'internal-debug' })
      .mockResolvedValueOnce(page()).mockRejectedValueOnce({ status: 503 })
      .mockRejectedValueOnce({ status: 404 })
    const { view } = await render('', 'en')
    await view.get('[aria-label="Refresh"]').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('previous results')
    expect(view.text()).not.toContain('internal-debug')
    expect(view.get('tbody').text()).toContain(row.model)
    await view.get('[role=alert] + button').trigger('click')
    await flushPromises()
    expect(view.find('[role=alert]').exists()).toBe(false)
    await view.get('tbody button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('Could not load request details')
    await view.get('[role=alert] + button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('expired')
    expect(get.mock.calls.map(([url]) => url)).toEqual([
      endpoint, endpoint, endpoint, endpoint + '/opaque%3Arow', endpoint + '/opaque%3Arow'
    ])
  })

  it('uses the mobile cards for ambiguous matches and keeps a recorded zero cost visible', async () => {
    const media = window.matchMedia('(min-width: 768px)')
    vi.spyOn(window, 'matchMedia').mockReturnValue({ ...media, matches: false })
    get.mockResolvedValue(page({ items: [
      { ...row, actual_cost: '0', currency: 'USD' }, { ...row, id: 'other', outcome: 'canceled' }
    ] }))
    const { view } = await render('?request_id=shared', 'en')
    expect(view.find('table').exists()).toBe(false)
    expect(view.findAll('.table-card-actions button')).toHaveLength(2)
    expect(view.get('[data-field=cost]').text()).toContain('0 USD')
    expect(view.text()).toContain('Canceled')
    expect(view.find('[role=dialog]').exists()).toBe(false)
    expect(get).toHaveBeenCalledTimes(1)
  })

  it('shows a failed list separately from empty results and cancels a pending read on unmount', async () => {
    get.mockRejectedValueOnce({ status: 400 }).mockReturnValueOnce(new Promise(() => {}))
    const { view } = await render()
    expect(view.get('[role=alert]').text()).toContain('查询条件无效')
    expect(view.text()).not.toContain('没有匹配的记录')
    await view.get('form').trigger('submit')
    view.unmount()
    expect(get.mock.lastCall?.[1].signal.aborted).toBe(true)
  })
})
