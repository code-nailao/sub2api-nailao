import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh/core'
import en from '@/i18n/locales/en/core'
import zhAdmin from '@/i18n/locales/zh/admin/shared'
import enAdmin from '@/i18n/locales/en/admin/shared'
import Select from '@/components/common/Select.vue'
import CollectionSettings from '../CollectionSettings.vue'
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
  actual_cost: null, currency: null, total_ms: 0, coverage: 'usage', gateway_ms: null, forward_ms: 0,
  first_token_ms: null, semantic_ms: null, first_visible_ms: null, sample_reason: null, slow: false,
  attempt_count: null, sources: ['usage']
}

function page(fields: Partial<ConnectionPage> = {}) {
  return { data: { items: [row], page: 1, page_size: 20, has_more: false, truncated: false, retention_hours: 36, ...fields } }
}

function detail(fields: Partial<ConnectionDetail> = {}) {
  return { data: { ...row, events: [], attempts: [], timeline: [], intervals: [], ...fields } }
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
    global: { plugins: [router, i18n], stubs: { teleport: true, CollectionSettings: true } }
  })
  await flushPromises()
  return { view, router, i18n }
}

enableAutoUnmount(afterEach)
beforeEach(() => { vi.resetAllMocks() })
afterEach(() => { vi.restoreAllMocks() })

describe('request diagnostics', () => {
  it('uses a complete ID for the lookup and the encoded opaque key for a unique result', async () => {
    const sampled: Connection = { ...row, coverage: 'partial', gateway_ms: 0, sources: ['timing', 'usage'] }
    get.mockResolvedValueOnce(page({ items: [sampled] })).mockResolvedValueOnce(detail({ ...sampled, timeline: [
      { stage: 'read_body', ms: 0, source: 'timing' }, { stage: 'auth', ms: null, source: null }
    ] }))
    const { view, i18n } = await render('?request_id=gateway%3Atest')
    expect(get).toHaveBeenCalledWith(endpoint, {
      params: { request_id: row.request_id, page: 1, page_size: 20, hours: 168 }, signal: expect.any(AbortSignal)
    })
    expect(get).toHaveBeenLastCalledWith(endpoint + '/opaque%3Arow', { signal: expect.any(AbortSignal) })
    const drawer = view.get('[role=dialog]')
    expect(drawer.findAll('[data-stage]').map(el => el.attributes('data-stage'))).toEqual(['total', 'read_body', 'forward'])
    expect(drawer.get('[data-stage=read_body]').text()).toContain('0 ms')
    expect(drawer.find('[data-stage=auth]').exists()).toBe(false)
    expect(view.get('form').text()).toContain('未采样仍可查已有用量和错误记录')
    expect(view.get('form').text()).toContain('HTTP POST Responses（含 compact）')
    expect(view.get('form').text()).toContain('最长保留 36 小时')
    expect(drawer.text()).not.toContain('未确认')
    expect(drawer.text()).not.toContain('零输出信号')
    expect(drawer.text()).toContain('输出 Token0')
    expect(drawer.text()).not.toContain('实际费用')
    expect(view.get('tbody').text()).not.toContain('零输出信号')
    for (const id of [row.request_id, row.client_request_id, row.upstream_request_id, row.usage_request_id]) {
      expect(drawer.text()).toContain(id)
    }
    await drawer.get('[aria-label="复制上游请求 ID"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(row.upstream_request_id)
    await view.get('tbody [aria-label="复制请求 ID"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(row.request_id)
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(view.text()).toContain('Connection diagnostics')
    expect(view.get('form').text()).toContain('Unsampled requests')
    const translatedDrawer = view.get('[role=dialog]')
    expect(translatedDrawer.text()).toContain('Stage measurements')
    expect(translatedDrawer.text()).toContain('Partial timing')
    expect(translatedDrawer.text()).not.toContain('First effective output')
    expect(translatedDrawer.text()).not.toContain('Unconfirmed')
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('shows two usage timings and the measured time from first response to forwarding completion', async () => {
    const usage: Connection = { ...row, first_token_ms: 3005, forward_ms: 15025, total_ms: 15025, output_tokens: null, status_code: null }
    get.mockResolvedValueOnce(page({ items: [usage] })).mockResolvedValueOnce(detail({
      ...usage,
      timeline: [{ stage: 'first_token', ms: 3005, source: 'usage' }, { stage: 'forward', ms: 15025, source: 'usage' }],
      intervals: [{ phase: 'wait_first', ms: 3005 }, { phase: 'after_first', ms: 12020 }]
    }))
    const { view } = await render()
    const list = view.get('tbody')
    expect(list.text()).toContain('仅用量')
    expect(list.text()).toContain('转发总耗时15.025 s')
    expect(list.text()).toContain('首响应（TTFT）3.005 s')
    expect(list.text()).not.toContain('网关总耗时')
    await list.get('td:last-child button').trigger('click')
    await flushPromises()
    const drawer = view.get('[role=dialog]')
    expect(drawer.findAll('[data-stage]').map(el => el.attributes('data-stage'))).toEqual(['total', 'first_token'])
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('主要耗时：首响应至转发结束')
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('12.02 s 80%')
    expect(drawer.text()).toContain('仅有用量记录，无法区分连接、调度和上游等待')
    expect(drawer.get('[data-phase=wait_first]').element).toHaveProperty('style.width', '20%')
    expect(drawer.get('[data-phase=after_first]').element).toHaveProperty('style.width', '80%')
    expect(drawer.text()).not.toMatch(/首次有效输出|计费记录|上游尝试|错误事件|网关 HTTP|留样原因/)
  })

  it('keeps cumulative milestones distinct from the longest positive interval and prefers the gateway total', async () => {
    const sampled: Connection = {
      ...row, coverage: 'full', sources: ['timing', 'usage'], gateway_ms: 2000, forward_ms: 1800,
      total_ms: 2300, first_token_ms: 50, semantic_ms: 90, first_visible_ms: 1700, slow: true, sample_reason: 'critical'
    }
    get.mockResolvedValueOnce(page({ items: [sampled] })).mockResolvedValueOnce(detail({
      ...sampled,
      timeline: [
        { stage: 'first_token', ms: 50, source: 'timing' }, { stage: 'semantic', ms: 90, source: 'timing' },
        { stage: 'first_visible', ms: 1700, source: 'timing' }, { stage: 'forward', ms: 1800, source: 'timing' },
        { stage: 'total', ms: 2300, source: 'timing' }
      ],
      intervals: [
        { phase: 'before_forward', ms: 120 }, { phase: 'before_dispatch', ms: 15 }, { phase: 'connection', ms: 10 },
        { phase: 'wait_byte', ms: 20 }, { phase: 'wait_semantic', ms: 45 }, { phase: 'wait_visible', ms: 1610 },
        { phase: 'after_visible', ms: 100 }, { phase: 'after_forward', ms: 80 }, { phase: 'after_semantic', ms: 0 }
      ],
      attempt_count: 1,
      attempts: [{
        index: 1, account_id: null, upstream_request_id: null, status_code: null, outcome: 'unknown',
        connect_ms: null, first_byte_ms: null, upstream_ms: 0, first_token_ms: null, semantic_ms: 90,
        first_visible_ms: null, forward_ms: null
      }]
    }))
    const { view, i18n } = await render()
    const list = view.get('tbody')
    expect(list.text()).toContain('完整计时')
    expect(list.text()).toContain('网关总耗时2 s')
    expect(list.text()).toContain('首响应（TTFT）50 ms')
    await list.get('td:last-child button').trigger('click')
    await flushPromises()
    const drawer = view.get('[role=dialog]')
    expect(drawer.get('[data-stage=semantic]').text()).toContain('首语义事件90 ms')
    expect(drawer.findAll('[data-stage=semantic]')).toHaveLength(1)
    expect(drawer.get('[data-stage=first_visible]').text()).toContain('首次有效输出1.7 s')
    expect(drawer.get('[data-attempt-stage=semantic]').text()).toContain('90 ms')
    expect(drawer.get('[data-attempt-stage=upstream]').text()).toContain('0 ms')
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('等待首语义事件45 ms')
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('主要耗时：等待有效输出')
    expect(drawer.get('[data-phase=wait_visible]').element).toHaveProperty('style.width', '80.5%')
    expect(drawer.find('[data-phase=after_semantic]').exists()).toBe(false)
    expect(drawer.text()).toContain('超慢首响应')
    expect(drawer.text()).not.toContain('2.3 s')
    i18n.global.locale.value = 'en'
    await flushPromises()
    const translatedDrawer = view.get('[role=dialog]')
    expect(translatedDrawer.text()).toContain('Very slow start')
    expect(translatedDrawer.text()).toContain('First effective output')
  })

  it('renders legacy timings with their available scope and omits unsupported inferences', async () => {
    const legacy: Partial<Connection> = { ...row, total_ms: 900, first_token_ms: 100 }
    delete legacy.coverage
    delete legacy.gateway_ms
    delete legacy.forward_ms
    delete legacy.semantic_ms
    delete legacy.sample_reason
    delete legacy.slow
    get.mockResolvedValueOnce({ data: { ...page().data, retention_hours: undefined, items: [legacy] } })
      .mockResolvedValueOnce({ data: { ...legacy, events: [], attempts: [], timeline: [
        { stage: 'total', ms: 900, source: 'usage' }, { stage: 'first_visible', ms: null, source: null }
      ] } })
    const { view } = await render('?request_id=legacy', 'en')
    expect(view.get('form').text()).not.toContain('retained for up to')
    expect(view.get('tbody').text()).toContain('Usage only')
    const drawer = view.get('[role=dialog]')
    expect(drawer.get('[data-stage=total]').text()).toContain('Forwarding total900 ms')
    expect(drawer.get('[data-stage=first_token]').text()).toContain('First response (TTFT)100 ms')
    expect(drawer.find('[data-timing-breakdown]').exists()).toBe(false)
    expect(drawer.text()).not.toMatch(/First effective output|First semantic event|Slow first response|Sample reason|Unconfirmed/)
  })

  it('shows a slow recovered retry, prior-attempt intervals and the exact decimal cost', async () => {
    const observed: Connection = {
      ...row, outcome: 'completed', has_error: true, zero_output: true, billing_type: 'balance',
      currency: 'CNY', actual_cost: '0.0000000100', attempt_count: 3, coverage: 'partial',
      sample_reason: 'retry', slow: true, gateway_ms: 1000, forward_ms: 280, sources: ['timing', 'error', 'usage']
    }
    get.mockResolvedValueOnce(page({ items: [observed] })).mockResolvedValueOnce(detail({
      ...observed,
      attempts: [{
        index: 3, account_id: 7, upstream_request_id: 'attempt:test', status_code: 200,
        outcome: 'completed', connect_ms: 0, first_byte_ms: 12, upstream_ms: null,
        first_token_ms: null, semantic_ms: null, first_visible_ms: null, forward_ms: 280
      }],
      intervals: [
        { phase: 'before_routing', ms: 20 }, { phase: 'routing', ms: 50 }, { phase: 'prior', ms: 630 },
        { phase: 'before_dispatch', ms: 10 }, { phase: 'wait_byte', ms: 90 }, { phase: 'after_byte', ms: 180 },
        { phase: 'after_forward', ms: 20 }
      ],
      events: [{
        at: null, kind: 'failover', phase: 'upstream', account_id: 8, status_code: null,
        upstream_status_code: 429, upstream_request_id: 'event:test'
      }]
    }))
    const { view } = await render()
    expect(view.get('tbody').text()).toContain('零输出信号')
    expect(view.get('tbody').text()).toContain('已完成')
    expect(view.get('tbody').text()).toContain('慢首响应')
    expect(view.get('tbody').text()).toContain('重试 · 3 次尝试')
    expect(view.get('tbody').text()).toContain('网关总耗时1 s')
    await view.get('tbody td:last-child button').trigger('click')
    await flushPromises()
    const drawer = view.get('[role=dialog]')
    expect(drawer.get('[data-attempt-stage=first_byte]').text()).toContain('上游调用至首字节12 ms')
    expect(drawer.find('[data-attempt-stage=upstream]').exists()).toBe(false)
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('主要耗时：此前尝试与改派')
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('其他前置处理')
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('路由与调度')
    expect(drawer.get('[data-timing-breakdown]').text()).toContain('首字节后的转发')
    expect(drawer.get('[data-timing-breakdown]').text()).not.toContain('获取连接')
    expect(drawer.text()).toContain('保留 1 次，共 3 次')
    expect(drawer.get('article').text()).toContain('故障转移')
    expect(drawer.get('article').text()).toContain('event:test')
    expect(drawer.get('article').text()).toContain('429')
    await drawer.get('article button').trigger('click')
    expect(copy).toHaveBeenCalledWith('event:test')
    expect(drawer.text()).toContain('0.0000000100 CNY')
  })

  it('copies each long ID once in the drawer while preserving its correlation labels', async () => {
    const shared = 'synthetic:' + 'x'.repeat(96)
    const earlier = 'synthetic:' + 'y'.repeat(96)
    const sampled: Connection = {
      ...row, request_id: shared, usage_request_id: shared, upstream_request_id: shared, client_request_id: null,
      coverage: 'partial', sources: ['timing', 'usage', 'error'], attempt_count: 2
    }
    const attempt = {
      account_id: null, status_code: null, outcome: 'unknown', connect_ms: null,
      first_byte_ms: null, upstream_ms: null, first_token_ms: null, semantic_ms: null,
      first_visible_ms: null, forward_ms: null
    } as const
    const event = { at: null, kind: 'retry', phase: null, account_id: null, status_code: null, upstream_status_code: null }
    get.mockResolvedValueOnce(page({ items: [sampled] })).mockResolvedValueOnce(detail({
      ...sampled,
      attempts: [{ ...attempt, index: 1, upstream_request_id: earlier }, { ...attempt, index: 2, upstream_request_id: shared }],
      events: [{ ...event, upstream_request_id: earlier }, { ...event, upstream_request_id: shared }]
    }))
    const { view } = await render('?request_id=duplicate')
    const drawer = view.get('[role=dialog]')
    const copies = drawer.findAll('button[aria-label^="复制"]')
    expect(copies).toHaveLength(2)
    expect(copies[0].attributes('aria-label')).toBe('复制请求 ID · 上游请求 ID · 用量请求 ID')
    await copies[0].trigger('click')
    await copies[1].trigger('click')
    expect(copy.mock.calls).toEqual([[shared], [earlier]])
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
    const filters = { upstream_request_id: 'upstream:test', account_id: 7, hours: 6, zero_output: true,
      errors_only: true, sampled_only: true, slow_only: true, page_size: 20 }
    expect(get).toHaveBeenCalledTimes(2)
    expect(get.mock.lastCall?.[1].params).toEqual({ ...filters, page: 1 })
    await view.get('[name=account_id]').setValue('8')
    await view.get('nav button:last-child').trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ ...filters, page: 2 })
    await view.get('form button.btn-secondary:not([aria-haspopup])').trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ page: 1, page_size: 20, hours: 24 })
  })

  it('prefills collection settings from a valid account draft and refreshes the submitted page in place', async () => {
    let resolveRefresh!: (value: ReturnType<typeof page>) => void
    get.mockResolvedValueOnce(page({ has_more: true }))
      .mockResolvedValueOnce(page({ page: 2, items: [{ ...row, request_id: 'page:two' }] }))
      .mockReturnValueOnce(new Promise(resolve => { resolveRefresh = resolve }))
    const { view } = await render()
    await view.get('nav button:last-child').trigger('click')
    await flushPromises()
    const button = view.get('button[aria-haspopup=dialog]')
    const settings = view.getComponent(CollectionSettings)
    await view.get('[name=account_id]').setValue('9007199254740993')
    await button.trigger('click')
    expect(settings.props('show')).toBe(true)
    expect(settings.props('accountId')).toBeUndefined()
    settings.vm.$emit('close')
    await view.get('[name=account_id]').setValue(' 7 ')
    await button.trigger('click')
    expect(settings.props('accountId')).toBe(7)
    settings.vm.$emit('saved')
    settings.vm.$emit('close')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ page: 2, page_size: 20, hours: 24 })
    const visibleRow = view.get('tbody tr').element
    expect(visibleRow.textContent).toContain('page:two')
    expect(view.get('nav').text()).toContain('第 2 页')
    expect(settings.props('show')).toBe(false)
    resolveRefresh(page({ page: 2, retention_hours: 72, items: [{ ...row, request_id: 'page:two' }] }))
    await flushPromises()
    expect(view.get('tbody tr').element).toBe(visibleRow)
    expect(view.get('form').text()).toContain('最长保留 72 小时')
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
    await view.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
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
    await view.get('tbody td:last-child button').trigger('click')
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
