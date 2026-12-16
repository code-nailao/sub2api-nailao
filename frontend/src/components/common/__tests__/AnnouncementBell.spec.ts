import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick, reactive } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh/core'
import en from '@/i18n/locales/en/core'
import type { NotificationItem } from '@/api/notifications'
import { invoicesAPI, type Invoice } from '@/api/invoices'
import { useAnnouncementStore } from '@/stores/announcements'
import AnnouncementBell from '../AnnouncementBell.vue'

const client = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const announcementsAPI = vi.hoisted(() => ({ list: vi.fn(), markRead: vi.fn() }))
const app = vi.hoisted(() => ({ showError: vi.fn(), showSuccess: vi.fn() }))
const auth = reactive({ isAuthenticated: true, user: { id: 1, role: 'user' } })
const compliance = reactive({ initialized: false, loading: false, shouldShow: false, status: { required: false } })
vi.mock('@/api', () => ({ announcementsAPI }))
vi.mock('@/api/client', () => ({ default: client }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/adminCompliance', () => ({ useAdminComplianceStore: () => compliance }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/utils/format', () => ({ formatRelativeTime: () => 'now', formatRelativeWithDateTime: () => 'now', formatDateTimeToMinute: () => 'now', formatCurrency: (n: number) => String(n) }))

const date = new Date(0).toISOString()
const notice = {
  id: 1, title: 'Notice', content: '**Details**<script>bad()</script>',
  notify_mode: 'silent' as const, created_at: date, updated_at: date
}
function row(kind: NotificationItem['kind'], id = 'event'): NotificationItem {
  return { kind, id, target_id: 7, created_at: date, unread: true }
}
function page(items: NotificationItem[], total = items.length) {
  return { data: { items, total, unread: total } }
}

let wrapper: VueWrapper
let rows: NotificationItem[]
const trigger = () => wrapper.get('button[aria-haspopup="dialog"]')
const tabs = () => wrapper.findAll('[role=tab]')
const counts = () => wrapper.findAll('.message-count').map(count => count.text())
const panel = (index = 0) => wrapper.findAll('[role=tabpanel]')[index]
const byText = (name: string) => wrapper.findAll('button').find(button => button.text() === name)!
async function render(locale = 'zh') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: { template: '<main />' } }]
  })
  await router.push('/')
  const i18n = createI18n({ legacy: false, locale, messages: { zh, en } })
  wrapper = mount(AnnouncementBell, {
    attachTo: document.body,
    global: { plugins: [i18n, router], stubs: { teleport: true, transition: true } }
  })
  await flushPromises()
  return router
}
async function open() {
  await trigger().trigger('click')
  await flushPromises()
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  setActivePinia(createPinia())
  vi.resetAllMocks()
  auth.isAuthenticated = true
  auth.user = { id: 1, role: 'user' }
  Object.assign(compliance, { initialized: false, shouldShow: false, loading: false, status: { required: false } })
  rows = [row('ticket_response')]
  client.get.mockImplementation(async (path: string) =>
    path.endsWith('/unread') ? { data: { unread: rows.length } } : page(rows))
  announcementsAPI.list.mockResolvedValue([])
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
  document.body.replaceChildren()
})

describe('message center', () => {
  it.each([0, 1])('keeps site announcements first and opens unread messages when present (%i)', async count => {
    rows = rows.slice(0, count)
    await render()
    await open()
    expect(wrapper.get('.modal-title').text()).toBe('通知')
    expect(tabs().map(tab => tab.text().replace(/\d+/g, '').trim())).toEqual(['站点公告', '站内消息'])
    expect(tabs()[count].attributes('aria-selected')).toBe('true')
  })

  it('polls just the badge every visible minute and refreshes the page on each open', async () => {
    vi.useFakeTimers()
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    await render()
    expect(client.get).not.toHaveBeenCalled()
    visibility.mockReturnValue('visible')
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(client.get).toHaveBeenCalledWith('/notifications/unread', expect.anything())
    await vi.advanceTimersByTimeAsync(59_999)
    expect(client.get).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(client.get).toHaveBeenCalledTimes(2)
    expect(announcementsAPI.list).not.toHaveBeenCalled()
    await open()
    expect(client.get).toHaveBeenLastCalledWith('/notifications', expect.objectContaining({
      params: { page: 1, page_size: 20 }
    }))
    expect(announcementsAPI.list).toHaveBeenCalledTimes(1)
    await wrapper.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
    await open()
    expect(client.get).toHaveBeenCalledTimes(4)
    visibility.mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(120_000)
    expect(client.get).toHaveBeenCalledTimes(4)
  })

  it('waits for acknowledged admin compliance, aborts on identity change and drops late results', async () => {
    auth.user.role = 'admin'
    await render()
    expect(client.get).not.toHaveBeenCalled()
    Object.assign(compliance, { initialized: true, shouldShow: true, status: { required: true } })
    await nextTick()
    expect(client.get).not.toHaveBeenCalled()
    compliance.status.required = false
    compliance.shouldShow = false
    await flushPromises()
    expect(client.get).toHaveBeenCalledWith('/admin/notifications/unread', expect.anything())
    let finish!: (value: unknown) => void
    client.get.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await open()
    const signal = client.get.mock.calls[1][1].signal
    auth.user = { id: 2, role: 'user' }
    await flushPromises()
    expect(signal.aborted).toBe(true)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    await open()
    finish(page([row('ticket_reply')], 12))
    await flushPromises()
    expect(counts()).toEqual(['0', '1'])
    expect(panel().text()).not.toContain('用户回复')
    expect(client.get).toHaveBeenLastCalledWith('/notifications', expect.anything())
    auth.user.id++
    await nextTick()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    auth.isAuthenticated = false
    await nextTick()
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it.each([
    ['ticket_new', 'admin', '/admin/tickets/7'],
    ['ticket_reply', 'admin', '/admin/tickets/7'],
    ['ticket_response', 'user', '/tickets/7']
  ] as const)('opens %s in the intended area and marks just that notification', async (kind, role, path) => {
    auth.user.role = role
    compliance.initialized = true
    rows = [row(kind)]
    const router = await render()
    await open()
    await panel().get('.message-open').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe(path)
    const base = role === 'admin' ? '/admin/notifications' : '/notifications'
    expect(client.post).toHaveBeenCalledWith(`${base}/read`, { ids: ['event'] }, expect.anything())
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it.each([
    ['invoice_new', 'admin', 'pending'],
    ['invoice_ready', 'admin', 'issued'],
    ['invoice_rejected', 'user', 'rejected']
  ] as const)('keeps the same notification dialog and route for %s', async (kind, role, status) => {
    auth.user.role = role
    compliance.initialized = true
    rows = [row(kind)]
    const router = await render()
    const detail: Invoice = {
      id: 7, status, email: '', number: '', note: '', amount_cents: 200, order_ids: [1],
      reason: status === 'rejected' ? '请核对抬头' : '', created_at: date,
      header: { id: 1, name: '测试', kind: 'person', email: '', tax: '', address: '', phone: '', bank: '', account: '', is_default: true }
    }
    let finish!: (value: Invoice) => void
    const read = vi.spyOn(invoicesAPI, 'record').mockImplementation(() => new Promise(resolve => { finish = resolve }))
    await open()
    const dialog = wrapper.get('[role=dialog]').element
    const target = panel().get<HTMLButtonElement>('.message-open')
    target.element.focus()
    await target.trigger('click')
    await target.trigger('click')
    expect(read).toHaveBeenCalledOnce()
    expect(read).toHaveBeenCalledWith(7, kind === 'invoice_new', expect.anything())
    expect(target.attributes('aria-busy')).toBe('true')
    expect(client.post).not.toHaveBeenCalled()
    expect(wrapper.get('[role=dialog]').element).toBe(dialog)
    finish(detail)
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(wrapper.get('[role=dialog]').element).toBe(dialog)
    expect(wrapper.get('.invoice-dialog dl').text()).toContain('测试')
    expect(wrapper.find('#invoice-decision').exists()).toBe(status === 'pending')
    expect(client.post).toHaveBeenCalledOnce()
    expect(router.currentRoute.value.fullPath).toBe('/')
    await wrapper.get('.message-back').trigger('click')
    expect(wrapper.get('[role=dialog]').element).toBe(dialog)
    expect(panel().get('.message-open').element).toBe(target.element)
    expect(document.activeElement).toBe(target.element)
    expect(client.get).toHaveBeenCalledTimes(2)
  })

  it('cancels a pending detail when switching tabs without reading or reloading', async () => {
    rows = [row('invoice_rejected')]
    const router = await render()
    const read = vi.spyOn(invoicesAPI, 'record').mockImplementation(() => new Promise(() => {}))
    await open()
    await panel().get('.message-open').trigger('click')
    await tabs()[0].trigger('click')
    expect(read.mock.calls[0][2].aborted).toBe(true)
    await tabs()[1].trigger('click')
    expect(client.get).toHaveBeenCalledTimes(2)
    expect(client.post).not.toHaveBeenCalled()
    expect(router.currentRoute.value.fullPath).toBe('/')
  })

  it('leaves the list visible and unread on a failed invoice request', async () => {
    rows = [row('invoice_rejected')]
    await render()
    vi.spyOn(invoicesAPI, 'record').mockRejectedValue(new Error('offline'))
    await open()
    await panel().get('.message-open').trigger('click')
    await flushPromises()
    expect(app.showError).toHaveBeenCalledOnce()
    expect(client.post).not.toHaveBeenCalled()
    expect(panel().get('.message-open').attributes('aria-busy')).toBeUndefined()
    expect(wrapper.find('.invoice-dialog').exists()).toBe(false)
  })

  it('downloads the personal invoice directly even for an admin without opening the record', async () => {
    auth.user.role = 'admin'
    compliance.initialized = true
    const file = { id: 2, format: 'pdf' as const, size: 5, created_at: date }
    rows = [{ ...row('invoice_ready'), attachment: file }]
    const download = vi.spyOn(invoicesAPI, 'downloadAttachment').mockRejectedValue(new Error('offline'))
    const router = await render()
    await open()
    await panel().get('.iv-download').trigger('click')
    await flushPromises()
    expect(download).toHaveBeenCalledWith(7, file, false)
    expect(router.currentRoute.value.path).toBe('/')
    expect(app.showError).toHaveBeenCalled()
    expect(counts()).toEqual(['0', '0'])
  })

  it('separates read-all actions and preserves keyboard focus across tabs', async () => {
    announcementsAPI.list.mockResolvedValue([{ ...notice }])
    await render()
    await open()
    expect(counts()).toEqual(['1', '1'])
    expect(trigger().attributes('aria-label')).toContain('2 条未读')
    await wrapper.get('.mark-all').trigger('click')
    await flushPromises()
    expect(client.post).toHaveBeenCalledWith('/notifications/read', { all: true }, expect.anything())
    expect(announcementsAPI.markRead).not.toHaveBeenCalled()
    expect(counts()).toEqual(['1', '0'])
    await tabs()[1].trigger('keydown', { key: 'ArrowLeft' })
    expect(document.activeElement).toBe(tabs()[0].element)
    expect(tabs()[0].attributes('aria-selected')).toBe('true')
    await wrapper.get('.mark-all').trigger('click')
    await flushPromises()
    expect(announcementsAPI.markRead).toHaveBeenCalledWith(notice.id)
    expect(client.post).toHaveBeenCalledTimes(1)
    expect(counts()).toEqual(['0', '0'])
    await tabs()[1].trigger('keydown', { key: 'Home' })
    expect(document.activeElement).toBe(tabs()[0].element)
  })

  it('keeps a failed announcement confirmation open, sanitizes Markdown and only confirms on retry', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    announcementsAPI.list.mockResolvedValue([{ ...notice }])
    announcementsAPI.markRead.mockRejectedValue(new Error('offline'))
    await render()
    await open()
    await tabs()[0].trigger('click')
    await panel(1).get('.message-open').trigger('click')
    await flushPromises()
    expect(wrapper.get('.markdown-body strong').text()).toBe('Details')
    expect(wrapper.find('.markdown-body script').exists()).toBe(false)
    await byText('标记已读').trigger('click')
    await flushPromises()
    expect(announcementsAPI.markRead).toHaveBeenCalledTimes(2)
    expect(app.showSuccess).not.toHaveBeenCalled()
    expect(app.showError).toHaveBeenCalled()
    expect(wrapper.find('.markdown-body').exists()).toBe(true)
    announcementsAPI.markRead.mockResolvedValue(undefined)
    await byText('标记已读').trigger('click')
    await flushPromises()
    expect(app.showSuccess).toHaveBeenCalledWith('已标记为已读')
    expect(wrapper.find('.markdown-body').exists()).toBe(false)
    expect(useAnnouncementStore().unreadCount).toBe(0)
    expect(wrapper.findAll('[role=dialog]')).toHaveLength(1)
  })

  it('keeps failed reads unread, and ignores stale badge responses after confirmation', async () => {
    let finish!: (value: unknown) => void
    client.get.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    client.post.mockRejectedValueOnce(new Error('offline'))
    await render()
    await open()
    await panel().get('.message-read').trigger('click')
    await flushPromises()
    expect(app.showError).toHaveBeenCalled()
    expect(app.showSuccess).not.toHaveBeenCalled()
    expect(counts()).toEqual(['0', '1'])
    await panel().get('.message-read').trigger('click')
    await flushPromises()
    finish({ data: { unread: 5 } })
    await flushPromises()
    expect(counts()).toEqual(['0', '0'])
    expect(app.showSuccess).toHaveBeenCalledTimes(1)
  })

  it('waits for read confirmation before refreshing a quickly reopened dialog', async () => {
    let finish!: () => void
    client.post.mockImplementationOnce(() => new Promise<void>(resolve => { finish = resolve }))
    await render()
    await open()
    await panel().get('.message-read').trigger('click')
    await wrapper.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
    await open()
    expect(client.get).toHaveBeenCalledTimes(2)
    rows = []
    finish()
    await flushPromises()
    expect(client.get).toHaveBeenCalledTimes(3)
    expect(counts()).toEqual(['0', '0'])
    expect(panel().text()).toContain('暂无站内消息')
  })

  it('moves focus to the row after its read button disappears', async () => {
    await render()
    await open()
    const button = panel().get<HTMLButtonElement>('.message-read')
    button.element.focus()
    await button.trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(panel().get('.message-open').element)
  })

  it('rejects admin rows for a user, retries and appends unique notifications in English', async () => {
    rows = [row('ticket_new')]
    await render('en')
    await open()
    expect(panel().find('.message-open').exists()).toBe(false)
    client.get.mockResolvedValueOnce(page([row('ticket_response')], 2))
    await byText('Retry').trigger('click')
    await flushPromises()
    client.get.mockResolvedValueOnce(page([row('ticket_response'), row('invoice_rejected', 'other')]))
    await byText('Load more').trigger('click')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/notifications', expect.objectContaining({
      params: { page: 2, page_size: 20 }
    }))
    expect(panel().findAll('.message-open')).toHaveLength(2)
    expect(panel().text()).toContain('Invoice request rejected')
  })
})
