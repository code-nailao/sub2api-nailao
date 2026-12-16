import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { TicketDetail } from '@/api/tickets'
import TicketsView from '../TicketsView.vue'

const { api, notify } = vi.hoisted(() => ({
  api: { get: vi.fn(), post: vi.fn(), patch: vi.fn() },
  notify: { showError: vi.fn(), showWarning: vi.fn(), showSuccess: vi.fn() }
}))

vi.mock('@/api/client', () => ({ apiClient: api }))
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
const routes = ['/tickets', '/tickets/new', '/tickets/:id', '/admin/tickets', '/admin/tickets/:id']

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
  return { view, router, i18n }
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  api.post.mockResolvedValue(undefined)
  api.patch.mockResolvedValue(undefined)
})

describe('ticket list', () => {
  it('keeps rows while filtering, resets pagination and ignores late responses', async () => {
    api.get.mockResolvedValue(page())
    const { view } = await open('/admin/tickets')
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
    await view.get('select[name=category]').setValue('usage')
    await flushPromises()
    expect(old.signal.aborted).toBe(true)
    complete(page(ticket({ title: 'Stale' })))
    await flushPromises()
    expect(view.get('.ticket-entry').text()).toContain('Current')
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ category: 'usage', scope: 'mine' })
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
    const { view } = await open('/admin/tickets')
    const tabs = view.findAll('.ticket-tabs button')
    await tabs[2].trigger('click')
    await tabs[3].trigger('click')
    await flushPromises()
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ scope: 'all', status: 'closed' })
    await tabs[1].trigger('click')
    await flushPromises()
    expect(api.get.mock.lastCall?.[1].params).toMatchObject({ scope: 'unassigned', status: '' })
  })

  it('recovers from a failed initial load and clears filters from an empty page', async () => {
    api.get.mockRejectedValueOnce(new Error()).mockResolvedValueOnce(page())
      .mockResolvedValueOnce({ data: { items: [], total: 0 } }).mockResolvedValueOnce(page())
    const { view } = await open('/tickets')
    expect(view.text()).toContain('工单加载失败')
    await view.get('.empty-state button').trigger('click')
    await flushPromises()
    await view.get('select').setValue('api')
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
    const { view, router } = await open('/tickets')
    await view.get('select[name=category]').setValue('other')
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
  it('validates, trims and prevents duplicate submissions, then opens the returned ticket', async () => {
    let done!: (value: { data: TicketDetail }) => void
    api.post.mockReturnValueOnce(new Promise(resolve => { done = resolve }))
    api.get.mockResolvedValue({ data: ticket() })
    const { view, router } = await open('/tickets/new')
    await view.get('form').trigger('submit')
    expect(api.post).not.toHaveBeenCalled()
    await view.get('select').setValue('other')
    await view.get('input').setValue(' Title ')
    await view.get('textarea').setValue(' Description ')
    await view.get('form').trigger('submit')
    await view.get('form').trigger('submit')
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith('/tickets', {
      title: 'Title', body: 'Description', category: 'other'
    })
    done({ data: ticket() })
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/tickets/1')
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
    const { view } = await open('/admin/tickets/1')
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
    await view.get('select[name=after]').setValue('resolved')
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
    const { view } = await open('/admin/tickets/1')
    await view.get('textarea').setValue('Reply')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(api.patch).not.toHaveBeenCalled()
    expect(view.get('select[name=status]').element.value).toBe('waiting')
    await view.get('select[name=status]').setValue('active')
    await flushPromises()
    expect(api.patch).toHaveBeenCalledWith('/admin/tickets/1', { status: 'active' })
    expect(view.get('select[name=status]').element.value).toBe('active')
  })

  it('assigns to the current staff member, unassigns with zero and closes the ticket', async () => {
    api.get.mockResolvedValueOnce({ data: ticket() }).mockResolvedValueOnce({ data: ticket({ assignee_id: 2 }) })
      .mockResolvedValueOnce({ data: ticket() }).mockResolvedValueOnce({ data: ticket({ status: 'closed' }) })
      .mockResolvedValueOnce({ data: ticket() })
    const { view } = await open('/admin/tickets/1')
    await view.get('aside button').trigger('click')
    await flushPromises()
    expect(api.patch).toHaveBeenLastCalledWith('/admin/tickets/1', { assignee_id: 2 })
    await view.get('aside button').trigger('click')
    await flushPromises()
    expect(api.patch).toHaveBeenLastCalledWith('/admin/tickets/1', { assignee_id: 0 })
    await view.get('.ticket-heading button').trigger('click')
    await flushPromises()
    expect(api.patch).toHaveBeenLastCalledWith('/admin/tickets/1', { status: 'closed' })
    expect(view.find('textarea').exists()).toBe(false)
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
