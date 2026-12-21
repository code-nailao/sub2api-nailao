import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { TicketDetail } from '@/api/tickets'
import type { SupportMode } from '@/types'
import TicketGallery from '../TicketGallery.vue'
import TicketsView from '../TicketsView.vue'

const { api, notify } = vi.hoisted(() => ({
  api: { get: vi.fn(), post: vi.fn(), patch: vi.fn() },
  notify: {
    showError: vi.fn(), showWarning: vi.fn(), showSuccess: vi.fn(),
    fetchPublicSettings: vi.fn(),
    cachedPublicSettings: { channel_monitor_enabled: true, ticket_mode: undefined as SupportMode | undefined }
  }
}))

vi.mock('@/api/client', () => ({ apiClient: {
  ...api,
  get: (url: string, ...args: unknown[]) => url === '/official-status'
    ? Promise.resolve({ data: { items: [{ id: 'sample', name: 'Demo', group: 'global', url: 'https://status.invalid', state: 'link' }] } })
    : api.get(url, ...args)
} }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 2 } }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => notify }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const date = new Date(0).toISOString()
function ticket(fields: Partial<TicketDetail> = {}): TicketDetail {
  return {
    id: 1, title: 'Subject', category: 'api', status: 'open', user_id: 1, assignee_id: null,
    created_at: date, updated_at: date, unread: false,
    messages: [
      { id: 1, author_id: 1, is_staff: false, internal: false, body: 'Public text', created_at: date },
      { id: 2, author_id: 2, is_staff: true, internal: true, body: 'Private text', created_at: date }
    ],
    ...fields
  }
}

const page = (item = ticket()) => ({ data: { items: [item], total: 21 } })
const withQuota = (limit: number, used: number, resetsAt = Date.now() + 3600000) => ({
  data: { ...page().data, quota: { limit, used, resets_at: new Date(resetsAt).toISOString() } }
})
const routes = ['/tickets', '/tickets/new', '/tickets/:id', '/admin/tickets', '/admin/tickets/:id', '/monitor']

const screenshot = (data = 'a') => new File([data], 'shot.png', { type: 'image/png', lastModified: 1 })
async function transfer(target: Element, action: 'paste' | 'drop', ...files: File[]) {
  const event = Object.assign(new Event(action, { cancelable: true, bubbles: true }), {
    [action === 'paste' ? 'clipboardData' : 'dataTransfer']: { files }
  })
  target.dispatchEvent(event)
  await flushPromises()
  return event.defaultPrevented
}
function lastUpload() {
  const [url, form, config] = api.post.mock.lastCall!
  expect(form).toBeInstanceOf(FormData)
  const payload = JSON.parse(form.get('payload'))
  expect(payload.client_id).toMatch(/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i)
  return { url, payload, config, files: form.getAll('files') }
}

async function open(path: string, locale = 'zh') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: routes.map(path => ({ path, component: TicketsView }))
  })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale })
  const view = mount(TicketsView, {
    global: {
      plugins: [router, i18n],
      stubs: { Pagination: { template: '<button class="next" @click="$emit(\'update:page\', 2)" />' } }
    }
  })
  await flushPromises()
  const body = new DOMWrapper(document.body)
  const dialog = () => body.get('[role="dialog"]')
  const field = (name: string) => {
    const selector = `button[aria-haspopup="listbox"][aria-label="${name}"]`
    return body.find('[role="dialog"]').exists() ? dialog().get(selector) : view.get(selector)
  }
  async function choose(name: string, label: string) {
    await field(name).trigger('click')
    const option = body.findAll('[role="option"]').find(item => item.text() === label)
    if (!option) throw new Error(`Missing option: ${label}`)
    await option.trigger('click')
  }
  return { view, router, i18n, field, choose, dialog, body }
}

// Dispose preview URLs before restoring jsdom's URL implementation.
afterEach(() => { vi.unstubAllGlobals() })
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  notify.cachedPublicSettings = reactive({ channel_monitor_enabled: true, ticket_mode: undefined })
  api.post.mockResolvedValue(undefined)
  api.patch.mockResolvedValue(undefined)
})

describe('ticket availability', () => {
  it('shows the list without creation or quota on a paused deep link', async () => {
    notify.cachedPublicSettings.ticket_mode = 'paused'
    api.get.mockResolvedValue(withQuota(1, 1))
    const { view, body, i18n } = await open('/tickets/new')
    expect(view.get('.ticket-entry').attributes('href')).toBe('/tickets/1')
    expect(view.get('[role=status]').text()).toContain('仍可查看和回复已有工单')
    expect(view.text()).not.toContain('今日新建')
    expect(view.find('button[aria-haspopup=dialog]').exists()).toBe(false)
    expect(body.find('#ticket-new').exists()).toBe(false)
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(view.text()).toContain('New tickets are paused')
    expect(api.post).not.toHaveBeenCalled()
  })

  it('closes an open dialog on pause and keeps the list when creation resumes', async () => {
    api.get.mockResolvedValue(withQuota(1, 0))
    const { view, body, choose, dialog } = await open('/tickets')
    await view.get('button[aria-haspopup=dialog]').trigger('click')
    await dialog().get('[name=title]').setValue('Title')
    await dialog().get('textarea').setValue('Description')
    await choose('问题分类', '其他问题')
    const form = body.get('#ticket-new')
    const row = view.get('.ticket-entry').element
    notify.cachedPublicSettings.ticket_mode = 'paused'
    await form.trigger('submit')
    await flushPromises()
    expect(body.find('#ticket-new').exists()).toBe(false)
    notify.cachedPublicSettings.ticket_mode = 'enabled'
    await flushPromises()
    expect(view.get('.ticket-entry').element).toBe(row)
    expect(view.find('button[aria-haspopup=dialog]').exists()).toBe(true)
    expect(body.find('#ticket-new').exists()).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
  })

  it('honors a stale creation denial immediately even if the settings refresh fails', async () => {
    api.get.mockResolvedValue(withQuota(1, 0))
    api.post.mockRejectedValueOnce({ status: 403, reason: 'TICKET_PAUSED' })
    notify.fetchPublicSettings.mockResolvedValueOnce(null)
    const { view, dialog, choose, body } = await open('/tickets/new')
    await dialog().get('[name=title]').setValue('Title')
    await dialog().get('textarea').setValue('Description')
    await choose('问题分类', '其他问题')
    await dialog().get('form').trigger('submit')
    await flushPromises()
    expect(notify.fetchPublicSettings).toHaveBeenCalledWith(true)
    expect(view.text()).toContain('仍可查看和回复已有工单')
    expect(view.find('.ticket-entry').exists()).toBe(true)
    expect(body.find('#ticket-new').exists()).toBe(false)
    expect(api.post).toHaveBeenCalledOnce()
  })

  it('removes a stale conversation when the server closes user access', async () => {
    api.get.mockResolvedValue({ data: ticket() })
    api.patch.mockRejectedValueOnce({ status: 403, reason: 'TICKET_DISABLED' })
    const { view } = await open('/tickets/1')
    await view.get('.ticket-heading button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('工单服务已关闭')
    expect(view.find('.ticket-thread').exists()).toBe(false)
    expect(api.patch).toHaveBeenCalledOnce()
    expect(notify.fetchPublicSettings).toHaveBeenCalledWith(true)
  })

  it('keeps disabled personal links inactive and staff inbox and actions available', async () => {
    notify.cachedPublicSettings.ticket_mode = 'disabled'
    api.get.mockResolvedValueOnce(page()).mockResolvedValue({ data: ticket() })
    const { view, router } = await open('/tickets/new')
    await router.push('/tickets/1')
    await flushPromises()
    expect(view.text()).toContain('工单服务已关闭')
    expect(api.get).not.toHaveBeenCalled()
    await router.push('/admin/tickets')
    await flushPromises()
    expect(view.get('.ticket-entry').attributes('href')).toBe('/admin/tickets/1')
    await router.push('/admin/tickets/1')
    await flushPromises()
    await view.get('.ticket-heading button').trigger('click')
    expect(api.patch).toHaveBeenCalledWith('/admin/tickets/1', { status: 'closed' })
    expect(notify.fetchPublicSettings).not.toHaveBeenCalled()
  })
})

describe('ticket list', () => {
  it('uses server counts and user scopes, keeping closed as a status filter', async () => {
    const counts = { all: 8, unread: 0, open: 5, closed: 3 }
    api.get.mockResolvedValue({ data: { ...page().data, counts } })
    const { view } = await open('/tickets')
    const tabs = view.findAll('.ticket-tabs button')
    expect(tabs.map(tab => tab.text())).toEqual(['全部8', '未读0', '未关闭5', '已关闭3'])
    for (const [index, scope, status] of [[1, 'unread', ''], [2, 'open', ''], [3, 'all', 'closed'], [0, 'all', '']] as const) {
      await tabs[index].trigger('click')
      expect(api.get.mock.lastCall?.[1].params).toMatchObject({ scope, status })
      expect(tabs[index].attributes('aria-pressed')).toBe('true')
    }
  })

  it('shows only current categories and groups historical categories without rewriting records', async () => {
    const items = [ticket({ category: 'usage' }), ticket({ id: 2, category: 'feedback' })]
    api.get.mockResolvedValueOnce({ data: { items, total: 2 } }).mockResolvedValueOnce({ data: items[1] })
    const { view, field, body, router } = await open('/tickets')
    expect(view.findAll('.ticket-record .ticket-kind').map(row => row.text())).toEqual(['充值与账单', '其他问题'])
    await field('分类').trigger('click')
    expect(body.findAll('[role=option]').map(option => option.text())).toEqual([
      '全部分类', '接口与模型', '充值与账单', '账号与权限', '其他问题'
    ])
    await field('分类').trigger('click')
    await router.push('/tickets/2')
    await flushPromises()
    expect(view.get('aside').text()).toContain('其他问题')
    expect(api.patch).not.toHaveBeenCalled()
  })

  it('keeps the panel mounted and shows the clicked title while detail is pending', async () => {
    let resolvePage!: (value: ReturnType<typeof page>) => void
    let resolveDetail!: (value: { data: TicketDetail }) => void
    api.get.mockReturnValueOnce(new Promise(resolve => { resolvePage = resolve }))
      .mockReturnValueOnce(new Promise(resolve => { resolveDetail = resolve }))
    const { view } = await open('/tickets')
    expect(view.findAll('.ticket-list-panel .console-placeholder')).toHaveLength(1)
    expect(view.find('.ticket-entry').exists()).toBe(false)
    resolvePage(page())
    await flushPromises()
    await view.get('.ticket-entry').trigger('click')
    await flushPromises()
    const panel = view.get('.ticket-thread').element
    expect(view.get('h1').text()).toBe('Subject')
    expect(view.get('textarea').attributes('disabled')).toBeDefined()
    expect(view.find('.ticket-history .console-placeholder').exists()).toBe(true)
    expect(view.text()).not.toContain('Public text')
    resolveDetail({ data: ticket({ title: 'Updated' }) })
    await flushPromises()
    expect(view.get('.ticket-thread').element).toBe(panel)
    expect(view.get('h1').text()).toBe('Updated')
    expect(view.get('textarea').attributes('disabled')).toBeUndefined()
  })

  it('keeps rows while filtering, resets pagination and ignores late responses', async () => {
    api.get.mockResolvedValue(page())
    const { view, choose } = await open('/admin/tickets')
    expect(api.get).toHaveBeenCalledWith('/admin/tickets', expect.objectContaining({
      params: { page: 1, page_size: 20, category: '', status: '', scope: 'all', q: '' }
    }))
    await view.get('.next').trigger('click')
    await flushPromises()
    expect(api.get.mock.lastCall?.[1].params.page).toBe(2)
    let complete!: (value: ReturnType<typeof page>) => void
    api.get.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
    await view.findAll('.ticket-tabs button')[2].trigger('click')
    const old = api.get.mock.lastCall?.[1]
    expect(old.params).toMatchObject({ page: 1, scope: 'mine' })
    expect(view.get('.ticket-entry').text()).toContain('Subject')
    api.get.mockResolvedValue(page(ticket({ title: 'Current' })))
    await choose('分类', '充值与账单')
    await flushPromises()
    expect(old.signal.aborted).toBe(true)
    complete(page(ticket({ title: 'Stale' })))
    await flushPromises()
    expect(view.get('.ticket-entry').text()).toContain('Current')
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ category: 'billing', scope: 'mine' })
  })

  it('debounces search and marks only unread items on the displayed page', async () => {
    api.get.mockResolvedValue({ data: { items: [ticket(), ticket({ id: 3, unread: true })], total: 2 } })
    const { view, i18n } = await open('/tickets')
    await view.get('input').setValue(' first ')
    await view.get('input').setValue(' final ')
    await vi.waitFor(() => expect(api.get.mock.lastCall?.[1].params.q).toBe('final'))
    expect(api.get).toHaveBeenCalledTimes(2)
    await view.get('button[aria-label="本页标为已读"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith('/tickets/3/read')
    expect(api.get).toHaveBeenCalledTimes(3)
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(view.get('h1').text()).toBe('My tickets')
  })

  it('queries closed separately from active assignment scopes', async () => {
    api.get.mockResolvedValue(page())
    const { view, field, choose } = await open('/admin/tickets')
    const tabs = view.findAll('.ticket-tabs button')
    await tabs[2].trigger('click')
    await choose('状态', '已关闭')
    expect(field('状态').attributes('aria-expanded')).toBe('true')
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ scope: 'mine', status: '' })
    await field('状态').trigger('click')
    await tabs[3].trigger('click')
    await flushPromises()
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ scope: 'all', status: 'closed' })
    expect(field('状态').text()).toBe('已关闭')
    await choose('状态', '等待用户')
    expect(api.get.mock.lastCall?.[1].params.status).toBe('waiting')
    await choose('状态', '已关闭')
    await tabs[1].trigger('click')
    await flushPromises()
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ scope: 'unassigned', status: '' })
  })

  it('recovers from a failed initial load and clears filters from an empty page', async () => {
    api.get.mockRejectedValueOnce(new Error()).mockResolvedValueOnce(page())
      .mockResolvedValueOnce({ data: { items: [], total: 0 } }).mockResolvedValueOnce(page())
    const { view, choose } = await open('/tickets')
    expect(view.text()).toContain('工单加载失败')
    await view.get('.empty-state button').trigger('click')
    await flushPromises()
    await choose('分类', '接口与模型')
    await flushPromises()
    expect(view.text()).toContain('没有符合条件的工单')
    await view.get('.empty-state button').trigger('click')
    await flushPromises()
    expect(api.get.mock.lastCall?.[1].params.category).toBe('')
    expect(view.get('.ticket-entry').text()).toContain('Subject')
  })

  it('keeps filters on return and refreshes unread state', async () => {
    api.get.mockResolvedValueOnce(page()).mockResolvedValueOnce(page())
      .mockResolvedValueOnce({ data: ticket({ unread: true }) }).mockResolvedValueOnce(page())
    const { router, choose } = await open('/tickets')
    await choose('分类', '其他问题')
    await flushPromises()
    await router.push('/tickets/1')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/tickets/1/read')
    await router.push('/tickets')
    await flushPromises()
    expect(api.get.mock.lastCall?.[1].params.category).toBe('other')
  })
})

describe('ticket creation and messages', () => {
  it('retains category drafts but sends only current optional fields and unconverted Beijing time', async () => {
    api.get.mockResolvedValue(withQuota(2, 0))
    api.post.mockRejectedValue(new Error())
    const { choose, dialog, i18n } = await open('/tickets/new')
    const input = (name: string) => dialog().get<HTMLInputElement>(`input[name="${name}"]`)
    const submit = async () => {
      await dialog().get('form').trigger('submit')
      await flushPromises()
    }
    const common = { title: 'Title', body: 'Description', contact: 'contact' }
    expect(input('contact').element.placeholder).toBe('QQ 号、Telegram、手机号或邮箱')
    expect(input('contact').element.required).toBe(false)
    await input('title').setValue('Title')
    await dialog().get('textarea').setValue('Description')
    await input('contact').setValue(' contact ')
    expect(dialog().get('a').text()).toContain('本站渠道状态')
    expect(dialog().get('button[aria-label="厂商官方状态"]').exists()).toBe(true)
    await choose('问题分类', '接口与模型')
    expect(dialog().get('a').attributes()).toMatchObject({ href: '/monitor', target: '_blank' })
    expect(input('occurred_at').attributes('type')).toBe('datetime-local')
    expect(input('error_code').attributes('maxlength')).toBe('64')
    const apiFields = { occurred_at: '2026-01-01T00:01', request_id: 'request', model: 'model', error_code: 'timeout' }
    for (const [name, value] of Object.entries(apiFields)) await input(name).setValue(value)
    await choose('问题分类', '充值与账单')
    expect(dialog().find('a').exists()).toBe(false)
    expect(dialog().find('[name=model]').exists()).toBe(false)
    expect(input('occurred_at').element.value).toBe('')
    await input('occurred_at').setValue('2026-01-02T01:02')
    await input('order_no').setValue(' order ')
    await submit()
    expect(api.post).toHaveBeenLastCalledWith('/tickets', {
      ...common, category: 'billing', occurred_at: '2026-01-02T01:02', order_no: 'order'
    })
    await choose('问题分类', '账号与权限')
    expect(dialog().find('[name=occurred_at]').exists()).toBe(false)
    await submit()
    expect(api.post).toHaveBeenLastCalledWith('/tickets', { ...common, category: 'account' })
    await choose('问题分类', '接口与模型')
    for (const [name, value] of Object.entries(apiFields)) expect(input(name).element.value).toBe(value)
    await submit()
    expect(api.post).toHaveBeenLastCalledWith('/tickets', { ...common, category: 'api', ...apiFields })
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(dialog().text()).toContain('Channel status')
    expect(dialog().text()).toContain('Official provider status')
    expect(input('contact').element.placeholder).toBe('QQ ID, Telegram, phone or email')
    expect(dialog().text()).toContain('Beijing time')
    await choose('Issue category', 'Payments & billing')
    expect(input('order_no').element.value).toBe(' order ')
    expect(input('occurred_at').element.value).toBe('2026-01-02T01:02')
  })

  it('honors the monitor switch, omits blank fields and checks the description limit', async () => {
    notify.cachedPublicSettings.channel_monitor_enabled = false
    api.get.mockResolvedValue(withQuota(2, 0))
    api.post.mockRejectedValue(new Error())
    const { choose, dialog } = await open('/tickets/new')
    await choose('问题分类', '接口与模型')
    expect(dialog().find('a').exists()).toBe(false)
    await dialog().get('[name=title]').setValue('Title')
    await dialog().get('[name=contact]').setValue('  ')
    const body = dialog().get('textarea')
    expect(body.attributes('maxlength')).toBe('10000')
    await body.setValue('😀'.repeat(7))
    await dialog().get('form').trigger('submit')
    await body.setValue('文'.repeat(10001))
    await dialog().get('form').trigger('submit')
    expect(api.post).not.toHaveBeenCalled()
    await body.setValue('文'.repeat(10000))
    expect(dialog().text()).toContain('10000 / 10000')
    await dialog().get('form').trigger('submit')
    expect(api.post).toHaveBeenCalledWith('/tickets', { title: 'Title', category: 'api', body: '文'.repeat(10000) })
    expect(dialog().get('.modal-footer button[type=submit]').attributes('form')).toBe('ticket-new')
    expect(dialog().get('.ticket-new-scroll').find('button[type=submit]').exists()).toBe(false)
  })

  it('opens in place, preserves filters and pagination and closes the deep link without remounting', async () => {
    api.get.mockResolvedValue(withQuota(2, 1))
    const { view, router, field, choose, dialog, body } = await open('/tickets')
    await choose('分类', '账号与权限')
    await view.findAll('.ticket-tabs button')[2].trigger('click')
    await view.get('.next').trigger('click')
    await flushPromises()
    const row = view.get('.ticket-entry').element
    const calls = api.get.mock.calls.length
    await view.get('button[aria-haspopup=dialog]').trigger('click')
    expect(router.currentRoute.value.path).toBe('/tickets')
    expect(dialog().text()).toContain('今日新建 1 / 2')
    expect(dialog().text()).toContain('请勿填写密码')
    await dialog().get('input').setValue('Draft')
    await dialog().get('.btn-secondary').trigger('click')
    expect(body.find('[role=dialog]').exists()).toBe(false)
    await router.push('/tickets/new')
    await flushPromises()
    expect(dialog().get('input').element.value).toBe('')
    await dialog().trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/tickets')
    expect(view.get('.ticket-entry').element).toBe(row)
    expect(field('分类').text()).toBe('账号与权限')
    expect(api.get).toHaveBeenCalledTimes(calls)
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ scope: 'open', page: 2, category: 'account' })
  })

  it('keeps drafts on a quota conflict and picks up an unlimited setting on refresh', async () => {
    api.get.mockResolvedValueOnce(withQuota(1, 0)).mockResolvedValueOnce(withQuota(1, 1)).mockResolvedValueOnce(withQuota(0, 1))
    api.post.mockRejectedValueOnce({ status: 409, reason: 'TICKET_DAILY_LIMIT' })
    const { view, dialog, choose } = await open('/tickets/new')
    await dialog().get('input').setValue('Title')
    await dialog().get('textarea').setValue('Description')
    await choose('问题分类', '接口与模型')
    await dialog().get('form').trigger('submit')
    await flushPromises()
    expect(notify.showWarning).toHaveBeenCalledWith(expect.stringContaining('可回复已有工单'))
    expect(view.get('.ticket-quota').text()).toContain('今日新建 1 / 1')
    expect(dialog().text()).toContain('可回复已有工单')
    expect(dialog().get('button[type=submit]').attributes('disabled')).toBeDefined()
    await dialog().get('form').trigger('submit')
    expect(api.post).toHaveBeenCalledTimes(1)
    await dialog().get('[aria-label=刷新额度]').trigger('click')
    await flushPromises()
    expect(dialog().text()).toContain('今日新建 1 / 不限')
    expect(dialog().get('textarea').element.value).toBe('Description')
    expect(dialog().get('button[type=submit]').attributes('disabled')).toBeUndefined()
  })

  it('keeps existing tickets accessible if the quota refresh after a conflict fails', async () => {
    api.get.mockResolvedValueOnce(withQuota(1, 0)).mockRejectedValueOnce(new Error())
    api.post.mockRejectedValueOnce({ status: 409, reason: 'TICKET_DAILY_LIMIT' })
    const { view, dialog, choose } = await open('/tickets/new')
    await dialog().get('input').setValue('Title')
    await dialog().get('textarea').setValue('Description')
    await choose('问题分类', '其他问题')
    await dialog().get('form').trigger('submit')
    await flushPromises()
    expect(dialog().text()).not.toContain('今日新建 0 / 1')
    expect(dialog().get('button[type=submit]').attributes('disabled')).toBeDefined()
    await dialog().get('.btn-secondary').trigger('click')
    await flushPromises()
    expect(view.get('.ticket-entry').attributes('href')).toBe('/tickets/1')
    expect(view.get('.ticket-quota').text()).toContain('可回复已有工单')
  })

  it('refreshes at the server reset time and stops when leaving the list', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] })
    try {
      const reset = Date.now() + 1000
      api.get.mockResolvedValueOnce(withQuota(2, 2, reset)).mockResolvedValueOnce(withQuota(2, 0, reset + 1000))
        .mockResolvedValueOnce({ data: ticket() })
      const { view, router } = await open('/tickets')
      expect(view.get('.ticket-quota').text()).toContain('可回复已有工单')
      await vi.advanceTimersByTimeAsync(1000)
      expect(view.get('.ticket-quota').text()).toBe('今日新建 0 / 2')
      await router.push('/tickets/1')
      await flushPromises()
      await vi.advanceTimersByTimeAsync(1000)
      expect(api.get).toHaveBeenCalledTimes(3)
    } finally {
      vi.useRealTimers()
    }
  })

  it('validates, trims and prevents duplicate submissions, then opens the returned ticket', async () => {
    let done!: (value: { data: TicketDetail }) => void
    api.post.mockReturnValueOnce(new Promise(resolve => { done = resolve }))
    api.get.mockResolvedValueOnce(withQuota(1, 0)).mockResolvedValue({ data: ticket() })
    const { dialog, router, field, choose } = await open('/tickets/new')
    await dialog().get('input').setValue(' Title ')
    await dialog().get('textarea').setValue(' Description ')
    expect(field('问题分类').text()).toBe('请选择问题分类')
    await dialog().get('form').trigger('submit')
    expect(api.post).not.toHaveBeenCalled()
    await choose('问题分类', '其他问题')
    await dialog().get('button[type=submit]').trigger('click')
    expect(field('问题分类').attributes('disabled')).toBeDefined()
    await dialog().get('form').trigger('submit')
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith('/tickets', {
      title: 'Title', body: 'Description', category: 'other'
    })
    done({ data: ticket() })
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/tickets/1')
    expect(document.querySelector('[role="dialog"]')).toBeNull()
    expect(api.get).toHaveBeenCalledWith('/tickets/1', expect.anything())
  })

  it('never renders internal messages on user routes and preserves the draft on failure', async () => {
    api.get.mockResolvedValue({ data: ticket({ unread: true }) })
    api.post.mockRejectedValueOnce(new Error()).mockRejectedValueOnce(new Error())
    const { view } = await open('/tickets/1')
    expect(view.text()).toContain('Public text')
    expect(view.text()).not.toContain('Private text')
    expect(notify.showWarning).toHaveBeenCalled()
    await view.get('textarea').setValue('Retry me')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.get('textarea').element.value).toBe('Retry me')
    expect(api.post).toHaveBeenLastCalledWith('/tickets/1/messages', { body: 'Retry me' })
    expect(notify.showError).toHaveBeenCalled()
  })

  it('isolates drafts and avoids a second message if the status change fails', async () => {
    api.get.mockResolvedValue({ data: ticket() })
    const { view, choose } = await open('/admin/tickets/1')
    await view.get('textarea').setValue('Reply')
    const [conversation, notes] = view.findAll('.ticket-tabs button')
    await notes.trigger('click')
    expect(view.text()).not.toContain('Public text')
    expect(view.text()).toContain('Private text')
    expect(view.get('textarea').element.value).toBe('')
    await view.get('textarea').setValue('Note')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/admin/tickets/1/messages', { body: 'Note', internal: true })
    expect(api.patch).not.toHaveBeenCalled()
    await conversation.trigger('click')
    expect(view.get('textarea').element.value).toBe('Reply')
    api.patch.mockRejectedValueOnce(new Error())
    await choose('回复后', '标为已解决')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(2)
    expect(api.post).toHaveBeenLastCalledWith('/admin/tickets/1/messages', { body: 'Reply', internal: false })
    expect(api.patch).toHaveBeenCalledWith('/admin/tickets/1', { status: 'resolved' })
    expect(notify.showWarning).toHaveBeenCalled()
    expect(view.get('textarea').element.value).toBe('')
    expect(api.get).toHaveBeenCalledTimes(3)
  })

  it('uses the default staff reply transition and changes status separately through the side panel', async () => {
    api.get.mockResolvedValueOnce({ data: ticket() }).mockResolvedValueOnce({ data: ticket({ status: 'waiting' }) })
      .mockResolvedValueOnce({ data: ticket({ status: 'active' }) })
    const { view, field, choose } = await open('/admin/tickets/1')
    await view.get('textarea').setValue('Reply')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.patch).not.toHaveBeenCalled()
    expect(field('状态').text()).toBe('等待用户')
    await choose('状态', '处理中')
    await flushPromises()
    expect(api.patch).toHaveBeenCalledWith('/admin/tickets/1', { status: 'active' })
    expect(field('状态').text()).toBe('处理中')
  })

  it('keeps the confirmed status on a failed change and ignores the current option', async () => {
    api.get.mockResolvedValue({ data: ticket() })
    api.patch.mockRejectedValueOnce(new Error())
    const { field, choose } = await open('/admin/tickets/1')
    await choose('状态', '待处理')
    expect(api.patch).not.toHaveBeenCalled()
    await choose('状态', '已解决')
    await flushPromises()
    expect(notify.showError).toHaveBeenCalled()
    expect(field('状态').text()).toBe('待处理')
  })

  it('assigns to the current staff member, unassigns with zero and closes the ticket', async () => {
    api.get.mockResolvedValueOnce({ data: ticket() }).mockResolvedValueOnce({ data: ticket({ assignee_id: 2 }) })
      .mockResolvedValueOnce({ data: ticket() }).mockResolvedValueOnce({ data: ticket({ status: 'closed' }) })
      .mockResolvedValueOnce({ data: ticket() })
    const { view } = await open('/admin/tickets/1')
    await view.get('aside button:not([aria-haspopup])').trigger('click')
    await flushPromises()
    expect(api.patch).toHaveBeenLastCalledWith('/admin/tickets/1', { assignee_id: 2 })
    await view.get('aside button:not([aria-haspopup])').trigger('click')
    await flushPromises()
    expect(api.patch).toHaveBeenLastCalledWith('/admin/tickets/1', { assignee_id: 0 })
    await view.get('.ticket-heading button').trigger('click')
    await flushPromises()
    expect(api.patch).toHaveBeenLastCalledWith('/admin/tickets/1', { status: 'closed' })
    expect(view.find('textarea').exists()).toBe(false)
    expect(view.find('[aria-haspopup="listbox"]').exists()).toBe(false)
    await view.get('.ticket-heading button').trigger('click')
    await flushPromises()
    expect(api.patch).toHaveBeenLastCalledWith('/admin/tickets/1', { status: 'open' })
  })

  it('drops stale detail responses, resets private mode on navigation and rejects invalid IDs', async () => {
    let finish!: (value: { data: TicketDetail }) => void
    api.get.mockResolvedValueOnce({ data: ticket() }).mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ data: ticket({ id: 3, title: 'Latest' }) })
    const { view, router } = await open('/admin/tickets/1')
    await view.findAll('.ticket-tabs button')[1].trigger('click')
    await view.get('textarea').setValue('Draft')
    await router.push('/admin/tickets/2')
    await flushPromises()
    expect(view.find('[aria-busy=true]').exists()).toBe(true)
    await router.push('/tickets/3')
    await flushPromises()
    finish({ data: ticket({ unread: true }) })
    await flushPromises()
    expect(view.get('h1').text()).toBe('Latest')
    expect(view.get('textarea').element.value).toBe('')
    expect(view.text()).not.toContain('Private text')
    expect(api.post).not.toHaveBeenCalled()
    await router.push('/tickets/invalid')
    await flushPromises()
    expect(view.find('[role=alert]').exists()).toBe(true)
    expect(api.get).toHaveBeenCalledTimes(3)
  })
})

describe('ticket forms with images', () => {
  beforeEach(() => {
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = () => 'blob:preview'
      static revokeObjectURL = vi.fn()
    })
  })
  it('still accepts image replies and status changes on an existing paused ticket', async () => {
    notify.cachedPublicSettings.ticket_mode = 'paused'
    api.get.mockResolvedValue({ data: ticket() })
    const { view } = await open('/tickets/1')
    await view.get('textarea').setValue('Reply')
    await transfer(view.get('textarea').element, 'paste', screenshot())
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(lastUpload()).toMatchObject({ url: '/tickets/1/messages', payload: { body: 'Reply' } })
    expect(lastUpload().files).toHaveLength(1)
    await view.get('.ticket-heading button').trigger('click')
    expect(api.patch).toHaveBeenCalledWith('/tickets/1', { status: 'closed' })
  })

  it('shows file feedback across nested fields without accepting text drags or leaving a stale overlay', async () => {
    api.get.mockResolvedValue(withQuota(1, 0))
    const { dialog } = await open('/tickets/new')
    const form = dialog().get('form')
    const title = form.get('[name=title]')
    const files = { dataTransfer: { types: ['Files'], files: [], items: [{ kind: 'file', type: 'image/png' }] } }
    await title.trigger('dragenter', { dataTransfer: { types: ['text/plain'] } })
    expect(form.find('.ticket-drop').exists()).toBe(false)
    await form.trigger('dragenter', files)
    expect(form.get('.ticket-drop').text()).toContain('松开以添加图片')
    await title.trigger('dragenter', files)
    await form.trigger('dragleave')
    expect(form.find('.ticket-drop').exists()).toBe(true)
    await title.trigger('dragleave')
    expect(form.find('.ticket-drop').exists()).toBe(false)

    await title.trigger('dragover', files)
    expect(form.find('.ticket-drop').exists()).toBe(true)
    await transfer(title.element, 'drop', screenshot(), screenshot('b'))
    expect(form.find('.ticket-drop').exists()).toBe(false)
    expect(form.findAll('img')).toHaveLength(2)
    await title.trigger('dragenter', { dataTransfer: { items: [{ kind: 'file', type: 'application/pdf' }] } })
    expect(form.find('.ticket-drop-blocked').exists()).toBe(true)
    window.dispatchEvent(new Event('blur'))
    await flushPromises()
    expect(form.find('.ticket-drop').exists()).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
  })

  it('offers a drop target only for public replies and warns when full', async () => {
    api.get.mockResolvedValue({ data: ticket() })
    const { view } = await open('/admin/tickets/1')
    const drag = { dataTransfer: { types: ['Files'] } }
    await view.get('textarea').trigger('dragenter', drag)
    expect(view.find('.ticket-drop').exists()).toBe(true)
    await transfer(view.get('textarea').element, 'drop', ...Array.from({ length: 4 }, () => screenshot()))
    await view.get('textarea').trigger('dragenter', drag)
    expect(view.get('.ticket-drop-blocked').text()).toContain('已添加 4 张图片')
    await view.findAll('.ticket-tabs button')[1].trigger('click')
    await view.get('textarea').trigger('dragenter', drag)
    expect(view.find('.ticket-drop').exists()).toBe(false)
  })

  it('forwards paste and drop, reports progress and retries only an identical multipart submission with the same ID', async () => {
    api.get.mockResolvedValue(withQuota(1, 0))
    let reject!: (reason: unknown) => void
    api.post.mockReturnValueOnce(new Promise((_, fail) => { reject = fail })).mockRejectedValue(new Error())
    const { dialog, choose } = await open('/tickets/new')
    await dialog().get('[name=title]').setValue('Title')
    await choose('问题分类', '接口与模型')
    const body = dialog().get('textarea')
    await body.setValue('Description')
    expect(await transfer(body.element, 'paste')).toBe(false)
    expect(await transfer(body.element, 'paste', screenshot())).toBe(true)
    expect(await transfer(dialog().get('[name=title]').element, 'drop', screenshot('b'))).toBe(true)
    const form = dialog().get('form')
    await form.trigger('submit')
    const first = lastUpload()
    expect(first.url).toBe('/tickets')
    expect(first.payload).toMatchObject({ category: 'api', title: 'Title', body: 'Description' })
    expect(first.files).toHaveLength(2)
    first.config.onUploadProgress({ progress: 0.42 })
    await flushPromises()
    expect(dialog().get('progress').attributes('value')).toBe('42')
    await form.trigger('submit')
    expect(api.post).toHaveBeenCalledOnce()
    reject({ status: 503, reason: 'TICKET_STORAGE_UNAVAILABLE' })
    await flushPromises()
    expect(dialog().get('[role=alert]').text()).toContain('图片服务暂不可用')
    expect(dialog().get('button[type=submit]').text()).toContain('重试')
    expect(dialog().findAll('img')).toHaveLength(2)
    expect(dialog().find('progress').exists()).toBe(false)
    expect(body.element.value).toBe('Description')
    await form.trigger('submit')
    await flushPromises()
    expect(lastUpload().payload.client_id).toBe(first.payload.client_id)
    await dialog().get('[name=model]').setValue('test-model')
    expect(dialog().find('[role=alert]').exists()).toBe(false)
    await form.trigger('submit')
    await flushPromises()
    const changed = lastUpload()
    expect(changed.payload.model).toBe('test-model')
    expect(changed.payload.client_id).not.toBe(first.payload.client_id)
    await dialog().get('[aria-label="移除图片 2"]').trigger('click')
    await transfer(body.element, 'paste', screenshot('c'))
    await form.trigger('submit')
    await flushPromises()
    expect(lastUpload().payload.client_id).not.toBe(changed.payload.client_id)
    await dialog().get('[aria-label="移除图片 2"]').trigger('click')
    await dialog().get('[aria-label="移除图片 1"]').trigger('click')
    await form.trigger('submit')
    expect(api.post).toHaveBeenLastCalledWith('/tickets', {
      category: 'api', title: 'Title', body: 'Description', model: 'test-model'
    })
  })

  it('requires reply text, retains attachments on failure and clears both after success', async () => {
    api.get.mockResolvedValue({ data: ticket() })
    api.post.mockRejectedValueOnce({ status: 413, reason: 'TICKET_IMAGE_LIMIT' })
      .mockRejectedValueOnce({ status: 400, reason: 'TICKET_IMAGE_INVALID' })
      .mockRejectedValueOnce({ status: 409, reason: 'TICKET_SUBMISSION_CONFLICT' })
    const { view } = await open('/tickets/1')
    const form = view.get('form')
    const body = view.get('textarea')
    expect(body.attributes('maxlength')).toBe('2000')
    expect(await transfer(body.element, 'drop', screenshot())).toBe(true)
    await body.setValue('  ')
    await form.trigger('submit')
    await body.setValue('文'.repeat(2001))
    await form.trigger('submit')
    expect(api.post).not.toHaveBeenCalled()
    await body.setValue(' Reply ')
    await form.trigger('submit')
    await flushPromises()
    const first = lastUpload()
    expect(first.url).toBe('/tickets/1/messages')
    expect(first.payload).toEqual({ body: 'Reply', client_id: expect.any(String) })
    expect(view.get('[role=alert]').text()).toContain('5 MiB')
    expect(view.find('form img').exists()).toBe(true)
    await form.trigger('submit')
    await flushPromises()
    expect(lastUpload().payload.client_id).toBe(first.payload.client_id)
    expect(view.get('[role=alert]').text()).toContain('图片无效')
    await body.setValue('Updated reply')
    await form.trigger('submit')
    await flushPromises()
    expect(lastUpload().payload.client_id).not.toBe(first.payload.client_id)
    expect(view.get('[role=alert]').text()).toContain('不一致')
    await body.setValue('文'.repeat(2000))
    await form.trigger('submit')
    await flushPromises()
    expect(lastUpload().payload.body).toHaveLength(2000)
    expect(body.element.value).toBe('')
    expect(view.find('form img').exists()).toBe(false)
    expect(view.find('[role=alert]').exists()).toBe(false)
  })

  it('keeps public images out of notes and clears the saved reply even if updating the status fails', async () => {
    api.get.mockResolvedValue({ data: ticket() })
    api.patch.mockRejectedValueOnce(new Error())
    const { view, choose } = await open('/admin/tickets/1')
    await view.get('textarea').setValue('Public')
    await transfer(view.get('textarea').element, 'paste', screenshot())
    const [conversation, notes] = view.findAll('.ticket-tabs button')
    await notes.trigger('click')
    expect(view.find('[type=file]').exists()).toBe(false)
    expect(await transfer(view.get('textarea').element, 'paste')).toBe(false)
    expect(await transfer(view.get('textarea').element, 'drop', screenshot('private'))).toBe(true)
    await view.get('textarea').setValue('Note')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenLastCalledWith('/admin/tickets/1/messages', { body: 'Note', internal: true })
    await conversation.trigger('click')
    expect(view.get('textarea').element.value).toBe('Public')
    expect(view.findAll('form img')).toHaveLength(1)
    await choose('回复后', '标为已解决')
    await view.get('form').trigger('submit')
    await flushPromises()
    const { payload, files, url } = lastUpload()
    expect(url).toBe('/admin/tickets/1/messages')
    expect(payload).toMatchObject({ body: 'Public', internal: false })
    expect(files).toHaveLength(1)
    expect(notify.showWarning).toHaveBeenCalledWith(expect.stringContaining('回复已发送'))
    expect(view.get('textarea').element.value).toBe('')
    expect(view.find('form img').exists()).toBe(false)
    expect(api.post).toHaveBeenCalledTimes(2)
  })

  it('aborts an upload on navigation and ignores progress and failures from the previous ticket', async () => {
    let reject!: (error: unknown) => void
    api.post.mockReturnValueOnce(new Promise((_, fail) => { reject = fail }))
    api.get.mockResolvedValueOnce({ data: ticket() }).mockResolvedValueOnce({ data: ticket({ id: 2 }) })
    const { view, router } = await open('/tickets/1')
    await view.get('textarea').setValue('Previous reply')
    await transfer(view.get('textarea').element, 'paste', screenshot())
    await view.get('form').trigger('submit')
    const { config } = lastUpload()
    await router.push('/tickets/2')
    await flushPromises()
    expect(config.signal.aborted).toBe(true)
    config.onUploadProgress({ progress: 1 })
    reject(new Error())
    await flushPromises()
    expect(view.get('textarea').element.value).toBe('')
    expect(view.find('form img, progress, [role=alert]').exists()).toBe(false)
    expect(notify.showError).not.toHaveBeenCalled()
  })

  it.each([true, false])('shows only relevant detail fields and public galleries for admin=%s', async admin => {
    const data = ticket({
      contact: 'contact', occurred_at: '2026-01-01T00:01', model: 'test-model', request_id: 'request',
      error_code: 'timeout', order_no: 'hidden-order'
    })
    data.messages[0].body = '长'.repeat(10000)
    data.messages[0].attachments = [{ id: 5, size: 1, content_type: 'image/png' }]
    data.messages[1].attachments = [{ id: 6, size: 1, content_type: 'image/png' }]
    api.get.mockResolvedValue({ data })
    const { view } = await open(admin ? '/admin/tickets/1' : '/tickets/1')
    const context = view.get('.ticket-context').text()
    for (const value of ['contact', '2026-01-01 00:01', '北京时间', 'test-model', 'request', 'timeout']) {
      expect(context).toContain(value)
    }
    expect(context).not.toContain('hidden-order')
    expect(view.get('article p').text()).toBe(data.messages[0].body)
    const expand = view.get('.ticket-expand')
    expect(expand.attributes('aria-expanded')).toBe('false')
    await expand.trigger('click')
    expect(expand.attributes('aria-expanded')).toBe('true')
    expect(view.get('article p').classes()).not.toContain('line-clamp-10')
    expect(view.findAllComponents(TicketGallery)).toHaveLength(1)
    expect(view.getComponent(TicketGallery).props()).toMatchObject({
      admin, ticketId: 1, attachments: data.messages[0].attachments
    })
    if (admin) {
      await view.findAll('.ticket-tabs button')[1].trigger('click')
      expect(view.findComponent(TicketGallery).exists()).toBe(false)
    }
  })
})
