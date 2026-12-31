import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { nextTick } from 'vue'
import type { UsageLog } from '@/types'
import type { AdminInflightUsage } from '../inflight'
import UsageLivePanel from '../UsageLivePanel.vue'
import UsageIdentifier from '../UsageIdentifier.vue'
import { liveKey, liveScope, localDay, outstandingRows, reconcileHistory } from '../liveRows'

const { success, failure } = vi.hoisted(() => ({ success: vi.fn(), failure: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: success, showError: failure }) }))

const now = new Date('2001-02-03T12:00:05Z')
const today = localDay(now)
const started = '2001-02-03T12:00:00Z'
const query = { page: 1, page_size: 20, start_date: today, end_date: today, sort_by: 'created_at', sort_order: 'desc' as const }
const event: AdminInflightUsage = {
  live_id: 'private-live-handle', request_id: 'client:fixture-A', api_key_id: 3, model: 'fixture-model',
  started_at: started, updated_at: now.toISOString(), stream: true, stage: 'streaming', group_name: 'Fixture group',
}
const adminEvent = { ...event, user_id: 4, user_email: 'person@example.test', account_id: 5, account_name: 'Fixture account', attempt_count: 2 }
const snapshot = { available: true, truncated: false, as_of: now.toISOString(), items: [event] }
const usage = { id: 1, user_id: 4, api_key_id: 3, account_id: 5, request_id: event.request_id, created_at: now.toISOString() } as UsageLog
const pause = '[data-testid="usage-live-pause"]'
const liveRow = '[data-testid="usage-live-row"]'
const read = vi.fn()
const readPage = vi.fn()
let intersect: (visible: boolean) => void
let visibility: DocumentVisibilityState

function render(admin = false) {
  const i18n = createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })
  return mount(UsageLivePanel, {
    props: { admin, params: query, history: [], busy: false, read, readPage },
    global: { plugins: [i18n], stubs: { RouterLink: RouterLinkStub } },
  })
}

async function show() {
  await nextTick()
  intersect(true)
  await flushPromises()
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(now)
  visibility = 'visible'
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility)
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private callback: (entries: { target: Element; isIntersecting: boolean }[]) => void) {}
    observe(target: Element) { intersect = isIntersecting => this.callback([{ target, isIntersecting }]) }
    disconnect() {}
  })
  read.mockReset().mockResolvedValue(snapshot)
  readPage.mockReset().mockResolvedValue({ items: [usage], total: 1, page: 1 })
  localStorage.setItem('auth_user', JSON.stringify({ id: 4 }))
})
afterEach(() => {
  localStorage.removeItem('auth_user')
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('live filter boundaries', () => {
  it('projects only supported filters, preserving identifiers and admin scope', () => {
    const filters = { request_prefix: 'lookup_a', api_key_id: 1, user_id: 2, account_id: 3, group_id: 4, model: 'm' }
    expect(liveScope({ ...query, ...filters, native_compaction_v2: null }, true, today)).toEqual({ query: filters })
    expect(liveScope({ page: 1, page_size: 20, sort_by: 'created_at', sort_order: 'desc', request_lookup: 'exact' }, true, today))
      .toEqual({ query: { request_id: 'exact' } })
    expect(liveScope({ ...query, request_id: 'exact' }, false, today)).toEqual({ query: { request_id: 'exact' } })
  })

  it.each([
    { billing_type: 0 }, { native_compaction_v2: false }, { request_type: 'sync' }, { stream: false },
    { group_id: 1 }, { user_id: 2 }, { account_id: 3 }, { api_key_id: -1 }, { request_id: 'bad/id' },
    { request_prefix: 'short' }, { request_prefix: 'lookup_a', request_id: 'exact' },
    { usage_log_id: '5' }, { request_lookup: 'other' }, { unexpected_filter: 'value' },
  ])('blocks incompatible personal conditions %j', filter => {
    expect(liveScope({ ...query, ...filter }, false, today)).toEqual({ reason: 'incompatible' })
  })
})

describe('history and live identity', () => {
  const settling = { ...adminEvent, stage: 'settling' as const }
  it('only retires a unique settled identity in its own scope', () => {
    const otherUser = { ...settling, user_id: 6 }
    const otherKey = { ...settling, api_key_id: 7 }
    expect(new Set([settling, otherUser, otherKey].map(liveKey)).size).toBe(3)
    expect(outstandingRows([settling, otherUser, otherKey], [usage], true, 4, false)).toEqual([otherUser, otherKey])
    const personal = { ...event, stage: 'settling' as const }
    expect(outstandingRows([personal], [usage], false, 4, false)).toEqual([])
    expect(outstandingRows([personal], [usage], false, null, false)).toEqual([personal])
    expect(outstandingRows([personal], [usage], false, 8, false)).toEqual([personal])
  })

  it.each(['client', 'billing', 'diagnostic', 'upstream', 'message', 'attempt'] as const)(
    'does not use the search source %s to decide whether a full billing identity has posted', request_match => {
      const row = { ...usage, request_match }
      expect(outstandingRows([settling], [row], true, 4, false)).toEqual([])
      expect(outstandingRows([event, settling], [row], true, 4, false)).toHaveLength(2)
      const other = { ...row, request_id: 'fixture-A', upstream_request_id: event.request_id }
      expect(outstandingRows([settling], [other], true, 4, false)).toEqual([settling])
    },
  )

  it('does not collapse ambiguous, partial, or differently namespaced IDs', () => {
    const twins = [settling, { ...settling, live_id: 'second' }]
    expect(outstandingRows(twins, [usage], true, 4, false)).toEqual(twins)
    for (const history of [
      [usage, { ...usage, id: 2 }], [{ ...usage, account_id: 6 }], [{ ...usage, request_id: 'fixture-A' }],
      [{ ...usage, created_at: '2001-02-03T11:59:00Z' }],
      [{ ...usage, request_id: 'other', upstream_request_id: event.request_id }],
    ]) {
      expect(outstandingRows([settling], history, true, 4, false)).toEqual([settling])
    }
    for (const item of [adminEvent, { ...settling, request_id: undefined }, { ...settling, user_id: undefined }]) {
      expect(outstandingRows([item], [usage], true, 4, false)).toEqual([item])
    }
    expect(outstandingRows([settling], [usage], true, 4, true)).toEqual([settling])
  })

  it('reuses unchanged history by row ID and respects the server order, scope and corrections', () => {
    const current = [usage, { ...usage, id: 2 }]
    expect(reconcileHistory(current, current.map(row => ({ ...row })))).toBe(current)
    const changed = { ...usage, id: 2, api_key_id: 6 }
    const result = reconcileHistory(current, [changed, { ...usage }])
    expect(result[0]).toBe(changed)
    expect(result[1]).toBe(usage)
    expect(result).toHaveLength(2)
  })
})

describe('live panel', () => {
  it('stays idle offscreen, displays real progress, and keeps private data out of personal rows', async () => {
    read.mockResolvedValue({ ...snapshot, items: [{ ...adminEvent, first_token_ms: 0, input_tokens: 0, output_tokens: 7 }] })
    const view = render()
    await vi.advanceTimersByTimeAsync(60000)
    expect(read).not.toHaveBeenCalled()
    await show()
    expect(read).toHaveBeenCalledWith({}, { signal: expect.any(AbortSignal) })
    expect(view.text()).toContain('生成中')
    expect(view.text()).toContain('首字 0 ms')
    expect(view.text()).toContain('00:05')
    expect(view.text()).toContain(event.group_name)
    expect(view.findComponent(RouterLinkStub).exists()).toBe(false)
    for (const hidden of [event.live_id, adminEvent.user_email, adminEvent.account_name, '尝试 2 次']) expect(view.html()).not.toContain(hidden)
    await vi.advanceTimersByTimeAsync(1000)
    expect(view.text()).toContain('00:06')
    await view.get(pause).trigger('click')
    await vi.advanceTimersByTimeAsync(30000)
    expect(view.text()).toContain('00:06')
    expect(read).toHaveBeenCalledTimes(1)
    await view.get(pause).trigger('click')
    await flushPromises()
    expect(read).toHaveBeenCalledTimes(2)
    intersect(false)
    await vi.advanceTimersByTimeAsync(30000)
    expect(read).toHaveBeenCalledTimes(2)
  })

  it('renders distinct admin rows and links to diagnostics with only the validated ID', async () => {
    read.mockResolvedValue({ ...snapshot, truncated: true, items: [
      adminEvent, { ...adminEvent, user_id: 7, stage: 'waiting' }, { ...adminEvent, api_key_id: 8, stage: 'settling' },
      { ...adminEvent, live_id: 'no-id', request_id: undefined, group_name: undefined, group_id: 9 },
    ] })
    const view = render(true)
    await show()
    expect(view.findAll(liveRow)).toHaveLength(4)
    for (const value of ['等待中', '生成中', '入账中', '仅显示部分请求', adminEvent.account_name, adminEvent.user_email, '#9']) {
      expect(view.text()).toContain(value)
    }
    expect(view.findAllComponents(RouterLinkStub)).toHaveLength(3)
    expect(view.getComponent(RouterLinkStub).props('to')).toEqual({ path: '/admin/connections', query: { request_id: event.request_id } })
    expect(view.text()).not.toContain('首字')
    expect(view.html()).not.toContain(event.live_id)
  })

  it('aborts stale generations even if a late adapter ignores cancellation', async () => {
    let finish!: (value: unknown) => void
    read.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const view = render()
    await show()
    await vi.advanceTimersByTimeAsync(30000)
    expect(read).toHaveBeenCalledTimes(1)
    await view.setProps({ params: { ...query, api_key_id: 3 } })
    await flushPromises()
    expect(read.mock.calls[0][1].signal.aborted).toBe(true)
    expect(read.mock.calls[1][0]).toEqual({ api_key_id: 3 })
    finish({ ...snapshot, items: [{ ...event, model: 'stale' }] })
    await flushPromises()
    expect(view.text()).not.toContain('stale')
    expect(view.text()).toContain(event.model)
    view.unmount()
    expect(read.mock.calls[1][1].signal.aborted).toBe(true)
    await vi.advanceTimersByTimeAsync(60000)
    expect(read).toHaveBeenCalledTimes(2)
  })

  it('stops on drafts, filters, sort, old dates, hidden documents, dialogs and account changes', async () => {
    const view = render()
    await show()
    await view.setProps({ busy: true })
    expect(read.mock.calls[0][1].signal.aborted).toBe(true)
    await vi.advanceTimersByTimeAsync(60000)
    for (const params of [
      { ...query, page: 2 }, { ...query, sort_by: 'model' }, { ...query, sort_order: 'asc' as const },
      { ...query, billing_type: 0 }, { ...query, start_date: '2000-01-01', end_date: '2000-01-02' },
    ]) {
      await view.setProps({ params, busy: false })
      await vi.advanceTimersByTimeAsync(60000)
    }
    expect(read).toHaveBeenCalledTimes(1)
    expect(view.find(liveRow).exists()).toBe(false)
    visibility = 'hidden'
    document.dispatchEvent(new Event('visibilitychange'))
    await view.setProps({ params: query })
    await vi.advanceTimersByTimeAsync(60000)
    expect(read).toHaveBeenCalledTimes(1)
    visibility = 'visible'
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(read).toHaveBeenCalledTimes(2)
    const dialog = document.createElement('div')
    dialog.setAttribute('aria-modal', 'true')
    document.body.appendChild(dialog)
    try {
      await flushPromises()
      await vi.advanceTimersByTimeAsync(60000)
      expect(read).toHaveBeenCalledTimes(2)
    } finally {
      dialog.remove()
    }
    await flushPromises()
    expect(read).toHaveBeenCalledTimes(3)
    const guide = document.createElement('div')
    guide.className = 'theme-tour-popover'
    document.body.appendChild(guide)
    try {
      await flushPromises()
      await vi.advanceTimersByTimeAsync(9000)
      expect(read).toHaveBeenCalledTimes(3)
    } finally {
      guide.remove()
    }
    await flushPromises()
    expect(read).toHaveBeenCalledTimes(4)
    localStorage.setItem('auth_user', JSON.stringify({ id: 6 }))
    window.dispatchEvent(new StorageEvent('storage', { key: 'auth_user' }))
    await vi.advanceTimersByTimeAsync(60000)
    expect(read).toHaveBeenCalledTimes(4)
    expect(view.find(liveRow).exists()).toBe(false)
  })

  it.each(['zh', 'en'])('distinguishes a truncated empty search, an unavailable cache and a confirmed empty snapshot in %s', async locale => {
    read.mockResolvedValueOnce({ ...snapshot, items: [], truncated: true })
      .mockResolvedValueOnce({ ...snapshot, available: false, items: [], truncated: true })
      .mockResolvedValueOnce({ ...snapshot, items: [] })
    const view = render()
    view.vm.$i18n.locale = locale
    await view.setProps({ params: { ...query, request_id: 'fixture-A' } })
    await show()
    const empty = locale === 'zh' ? '实时快照中没有匹配的请求 ID' : 'No matching request ID in this snapshot'
    const limited = locale === 'zh' ? '实时请求覆盖不完整' : 'Live coverage is limited'
    expect(view.text()).toContain(limited)
    expect(view.text()).not.toContain(empty)
    await view.get(pause).trigger('click')
    expect(view.text()).toContain(limited)
    await view.get(pause).trigger('click')
    await flushPromises()
    await vi.advanceTimersByTimeAsync(4000)
    expect(view.text()).toContain(locale === 'zh' ? '实时请求暂不可用' : 'Live requests unavailable')
    expect(view.text()).not.toContain(empty)
    await vi.advanceTimersByTimeAsync(4000)
    expect(view.text()).toContain(empty)
  })

  it('keeps failures local, backs off and never treats missing cache data as completed usage', async () => {
    read.mockResolvedValueOnce(snapshot).mockResolvedValueOnce({ ...snapshot, available: false })
      .mockRejectedValueOnce(new Error('offline'))
    const view = render()
    await show()
    await vi.advanceTimersByTimeAsync(4000)
    expect(view.text()).toContain('实时请求暂不可用')
    expect(view.find(liveRow).exists()).toBe(false)
    expect(view.emitted('refresh')).toBeUndefined()
    await vi.advanceTimersByTimeAsync(7000)
    expect(read).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(1000)
    expect(read).toHaveBeenCalledTimes(3)
    await view.findAll('button').find(button => button.text() === '重试')!.trigger('click')
    await flushPromises()
    expect(view.find(liveRow).exists()).toBe(true)
    expect(failure).not.toHaveBeenCalled()
  })

  it('updates only the first page after a transition, and fences delayed history separately', async () => {
    let finish!: (value: unknown) => void
    read.mockResolvedValueOnce(snapshot).mockResolvedValue({ ...snapshot, items: [] })
    readPage.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const view = render()
    await show()
    await vi.advanceTimersByTimeAsync(8000)
    expect(readPage).toHaveBeenCalledTimes(1)
    await view.setProps({ busy: true })
    expect(readPage.mock.calls[0][0].aborted).toBe(true)
    finish({ items: [usage], total: 1, page: 1 })
    await flushPromises()
    expect(view.emitted('refresh')).toBeUndefined()
    await view.setProps({ busy: false })
    readPage.mockRejectedValueOnce(new Error('page unavailable'))
    await vi.advanceTimersByTimeAsync(32000)
    expect(view.text()).toContain('明细刷新失败')
    expect(view.emitted('refresh')).toBeUndefined()
    await vi.advanceTimersByTimeAsync(32000)
    expect(view.emitted('refresh')).toHaveLength(1)
  })

  it('shows only server-evidenced match labels, and never renders, links or copies unsafe values', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const view = mount(UsageIdentifier, {
      props: { diagnostics: true, value: event.request_id, match: 'response' },
      global: {
        plugins: [createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })],
        stubs: { RouterLink: RouterLinkStub },
      },
    })
    expect(view.text()).toContain('命中 · 响应 ID')
    await view.get('button').trigger('click')
    expect(writeText).toHaveBeenCalledWith(event.request_id)
    await view.setProps({ match: undefined })
    expect(view.text()).not.toContain('命中')
    await view.setProps({ match: 'unsupported' as never, value: 'client:sk-fake' })
    expect(view.html()).not.toContain('sk-fake')
    expect(view.text()).not.toContain('命中')
    expect(view.find('button').exists()).toBe(false)
    expect(view.findComponent(RouterLinkStub).exists()).toBe(false)
  })
})
