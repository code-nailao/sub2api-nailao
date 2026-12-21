import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import AdminRequesterCard from '@/features/sources/console/AdminRequesterCard.vue'
import TicketsView from '../TicketsView.vue'

const { client, auth, copy } = vi.hoisted(() => ({
  client: { get: vi.fn(), post: vi.fn() },
  auth: { isAdmin: true, user: { id: 1 } },
  copy: vi.fn()
}))
vi.mock('@/api/client', () => ({ apiClient: client }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: { ticket_mode: 'enabled' } }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/composables/useClipboard', async () => {
  const { ref } = await import('vue')
  return { useClipboard: () => ({ copied: ref(false), copyToClipboard: copy }) }
})

const user = { id: 7, username: 'Sample', email: 'sample@example.invalid', total_recharged: 16.8 }
const row = {
  id: 1, user_id: user.id, status: 'open', category: 'other', title: 'Sample request',
  created_at: new Date(0).toISOString(), updated_at: new Date(0).toISOString(), unread: false
}
const spend = (id: number, amount: number) => ({
  data: { as_of: row.created_at, covered_days: 0, cumulative_actual_cost: { [id]: amount } }
})
function pending<T>() {
  let finish!: (data: T) => void
  const promise = new Promise<T>(resolve => { finish = resolve })
  return { promise, finish }
}

async function open(path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/admin/tickets', '/admin/tickets/:id', '/tickets', '/tickets/:id', '/admin/users']
      .map(path => ({ path, component: TicketsView }))
  })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh' })
  const view = mount(TicketsView, {
    global: { plugins: [router, i18n], stubs: { Pagination: true } }
  })
  await flushPromises()
  return { view, router, i18n }
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  auth.isAdmin = true
  client.get.mockImplementation(async path => {
    if (path.endsWith('/tickets')) {
      return { data: { items: [{ ...row, requester: user }, { ...row, id: 2, user_id: 9 }], total: 2 } }
    }
    if (path.endsWith('/tickets/1')) return { data: { ...row, messages: [], contact: 'alternate contact' } }
    if (path === '/admin/users/7') return { data: user }
    throw new Error('Unexpected URL')
  })
  client.post.mockResolvedValue(spend(user.id, 3.5))
})

describe('ticket requester visibility and lookup', () => {
  it.each(['/tickets', '/tickets/1', '/admin/tickets', '/admin/tickets/1'])(
    'never shows or requests administrator identity data for an ordinary session on %s', async path => {
      auth.isAdmin = false
      const { view } = await open(path)
      expect(view.text()).not.toContain(user.email)
      expect(view.find('.ticket-requester, .ticket-requester-cell, .requester-copy').exists()).toBe(false)
      expect(client.get).toHaveBeenCalledTimes(1)
      expect(client.post).not.toHaveBeenCalled()
    }
  )

  it('keeps a signed-in administrator’s personal ticket view free of staff controls', async () => {
    const { view } = await open('/tickets/1')
    expect(view.findComponent(AdminRequesterCard).exists()).toBe(false)
    expect(client.get).toHaveBeenCalledTimes(1)
    expect(client.post).not.toHaveBeenCalled()
  })

  it('uses only list data, keeps the ticket link separate, and copies without marking read', async () => {
    const { view, router } = await open('/admin/tickets')
    const [first, missing] = view.findAll('.ticket-record')
    expect(first.get('.ticket-entry').attributes('href')).toBe('/admin/tickets/1')
    expect(first.get('.requester-name').attributes('href')).toBe('/admin/users?user_id=7')
    expect(first.get('.requester-name').attributes('target')).toBe('_blank')
    expect(first.get('.requester-name').text()).toContain('Sample')
    expect(first.text()).toContain(user.email)
    expect(first.text()).toContain('#7')
    expect(first.find('a button, a a').exists()).toBe(false)
    expect(missing.get('.ticket-requester-cell').text()).toBe('#9')
    expect(missing.find('.requester-copy').exists()).toBe(false)
    await first.get('.requester-copy').trigger('click')
    expect(copy).toHaveBeenCalledWith(user.email, '邮箱已复制')
    expect(router.currentRoute.value.path).toBe('/admin/tickets')
    expect(client.get).toHaveBeenCalledTimes(1)
    expect(client.post).not.toHaveBeenCalled()
    expect(view.get('input').attributes('placeholder')).toContain('邮箱')
  })

  it('loads both figures for the requester, never the assignee, and copies the account address', async () => {
    const { view, i18n } = await open('/admin/tickets/1')
    const card = view.get('.ticket-requester')
    expect(client.get).toHaveBeenCalledWith('/admin/users/7', { signal: expect.any(AbortSignal) })
    expect(client.post).toHaveBeenCalledWith('/admin/dashboard/users-usage',
      { user_ids: [user.id], cumulative_only: true }, { signal: expect.any(AbortSignal) })
    expect(card.text()).toContain(user.username)
    expect(card.text()).toContain('#7')
    expect(card.text()).not.toContain('alternate contact')
    expect(card.findAll('dd').map(cell => cell.text())).toEqual(['$16.80', '$3.50'])
    expect(card.get('a').attributes('href')).toBe('/admin/users?user_id=7')
    await card.get('button[aria-label="复制邮箱"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(user.email, '邮箱已复制')
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(card.text()).toContain('Total spent')
    expect(card.find('button[aria-label="Copy email"]').exists()).toBe(true)
    expect(client.get).toHaveBeenCalledTimes(2)
  })

  it('keeps the contact and draft when spending is late, retries only the failed read, and accepts zero', async () => {
    const delayed = pending<unknown>()
    client.post.mockReturnValueOnce(delayed.promise).mockResolvedValueOnce(spend(user.id, 0))
    const { view } = await open('/admin/tickets/1')
    expect(view.get('.ticket-requester').text()).toContain(user.email)
    await view.get('textarea').setValue('Draft')
    delayed.finish({ data: { covered_days: 1, cumulative_actual_cost: { [user.id]: 5 } } })
    await flushPromises()
    const card = view.get('.ticket-requester')
    expect(card.text()).not.toContain('$5.00')
    await card.get('button[title="累计实际消费加载失败"]').trigger('click')
    await flushPromises()
    expect(card.text()).toContain('$0.00')
    expect(view.get('textarea').element.value).toBe('Draft')
    expect(client.get).toHaveBeenCalledTimes(2)
    expect(client.post).toHaveBeenCalledTimes(2)
  })

  it('does not show mismatched identity, deleted accounts, or missing totals as zero', async () => {
    client.get.mockResolvedValueOnce({ data: { ...row, messages: [] } })
      .mockResolvedValueOnce({ data: { ...user, id: 8 } })
      .mockRejectedValueOnce({ status: 404 })
    client.post.mockResolvedValueOnce({ data: { as_of: row.created_at, cumulative_actual_cost: {} } })
    const { view } = await open('/admin/tickets/1')
    const card = view.get('.ticket-requester')
    expect(card.text()).not.toContain(user.email)
    expect(card.text()).not.toContain('$0.00')
    await card.get('.requester-email button').trigger('click')
    await flushPromises()
    expect(card.text()).toContain('未找到用户')
    expect(card.find('a, button').exists()).toBe(false)
    expect(card.text()).toContain('#7')
  })

  it('aborts both pending reads and discards late data when switching tickets', async () => {
    const profile = pending<unknown>()
    const amount = pending<unknown>()
    client.get.mockResolvedValueOnce({ data: { ...row, messages: [] } })
      .mockReturnValueOnce(profile.promise)
      .mockResolvedValueOnce({ data: { ...row, id: 2, user_id: 8, messages: [] } })
      .mockResolvedValueOnce({ data: { id: 8, email: 'other@example.invalid', username: '', total_recharged: 0 } })
    client.post.mockReturnValueOnce(amount.promise).mockResolvedValueOnce(spend(8, 0.001))
    const { view, router } = await open('/admin/tickets/1')
    const firstRead = client.get.mock.calls[1][1].signal
    const firstSpend = client.post.mock.calls[0][2].signal
    await router.push('/admin/tickets/2')
    await flushPromises()
    expect(firstRead.aborted && firstSpend.aborted).toBe(true)
    profile.finish({ data: user })
    amount.finish(spend(user.id, 5))
    await flushPromises()
    const card = view.get('.ticket-requester')
    expect(card.text()).toContain('未设置用户名')
    expect(card.text()).toContain('other@example.invalid')
    expect(card.text()).not.toContain(user.email)
    expect(card.findAll('dd').map(cell => cell.text())).toEqual(['$0.00', '<$0.01'])
  })
})
