import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'

import { createMemoryHistory, createRouter, type Router } from 'vue-router'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import type { AdminUser } from '@/types'
import UsersView from '../UsersView.vue'

const {
  listUsers,
  toggleStatus,
  deleteUser,
  batchUpdateLimits,
  showError,
  showSuccess,
  getAllGroups,
  getBatchUsersUsage,
  getBatchUserCumulativeSpend,
  listEnabledDefinitions,
  getBatchUserAttributes
} = vi.hoisted(() => ({
  listUsers: vi.fn(),
  toggleStatus: vi.fn(),
  deleteUser: vi.fn(),
  batchUpdateLimits: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  getAllGroups: vi.fn(),
  getBatchUsersUsage: vi.fn(),
  getBatchUserCumulativeSpend: vi.fn(),
  listEnabledDefinitions: vi.fn(),
  getBatchUserAttributes: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: {
      list: listUsers,
      toggleStatus,
      delete: deleteUser,
      batchUpdateLimits
    },
    groups: {
      getAll: getAllGroups,
      getAllIncludingInactive: getAllGroups
    },
    dashboard: {
      getBatchUserCumulativeSpend,
      getBatchUsersUsage
    },
    userAttributes: {
      listEnabledDefinitions,
      getBatchUserAttributes
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { count?: number }) => {
        if (key === 'admin.users.spendCoverage') return JSON.stringify(params)
        return params?.count === undefined ? key : `${key}:${params.count}`
      }
    })
  }
})

const createAdminUser = (overrides: Partial<AdminUser> = {}): AdminUser => ({
  id: 42,
  username: 'scoped-user',
  email: 'scoped@example.com',
  role: 'user',
  balance: 0,
  concurrency: 1,
  status: 'active',
  allowed_groups: [],
  balance_notify_enabled: false,
  balance_notify_threshold: null,
  balance_notify_extra_emails: [],
  created_at: '2026-04-17T00:00:00Z',
  updated_at: '2026-04-17T00:00:00Z',
  notes: '',
  last_active_at: '2026-04-16T02:00:00Z',
  last_used_at: '2026-04-17T02:00:00Z',
  current_concurrency: 0,
  ...overrides
})

const DataTableStub = {
  props: ['columns', 'data', 'selectedKeys'],
  emits: ['sort', 'update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map(col => col.key).join(',') }}</div>
      <div data-test="row-order">{{ data.map(row => row.email).join(',') }}</div>
      <div data-test="row-state">{{ data.map(row => [row.id, row.status, row.current_concurrency].join(':')).join(',') }}</div>
      <div data-test="selected-keys">{{ (selectedKeys || []).join(',') }}</div>
      <button data-test="sort-last-used" @click="$emit('sort', 'last_used_at', 'desc')">sort</button>
      <button
        v-for="row in data"
        :key="'select-' + row.id"
        :data-test="'select-' + row.id"
        @click="$emit('update:selectedKeys', Array.from(new Set([...(selectedKeys || []), row.id])))"
      >
        select
      </button>
      <template v-for="col in columns" :key="col.key">
        <slot :name="'header-' + col.key" :column="col" />
      </template>
      <div v-for="row in data" :key="row.id">
        <slot name="cell-username" :value="row.username" :row="row" />
        <div v-if="columns.some(c => c.key === 'total_recharged')" data-test="recharged">
          <slot name="cell-total_recharged" :value="row.total_recharged" :row="row" />
        </div>
        <div v-if="columns.some(c => c.key === 'total_spent')" data-test="spent">
          <slot name="cell-total_spent" :row="row" />
        </div>
        <slot name="cell-last_used_at" :value="row.last_used_at" :row="row" />
        <div :data-test="'actions-' + row.id"><slot name="cell-actions" :row="row" /></div>
      </div>
    </div>
  `
}

const PaginationStub = {
  emits: ['update:page'],
  template: '<button data-test="next-page" @click="$emit(\'update:page\', 2)">next</button>'
}

const BulkEditUserModalStub = {
  props: ['show', 'selectedIds'],
  emits: ['close', 'success'],
  template: `
    <div v-if="show" data-test="bulk-modal">
      <span data-test="bulk-modal-ids">{{ selectedIds.join(',') }}</span>
      <button data-test="bulk-success" @click="$emit('success', selectedIds.length)">success</button>
    </div>
  `
}

let router: Router
const mountBulkDeleteView = () => mount(UsersView, {
  attachTo: document.body,
  global: {
    plugins: [router],
    stubs: {
      RouterLink: RouterLinkStub,
      AppLayout: { template: '<div><slot /></div>' },
      TablePageLayout: {
        template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
      },
      DataTable: DataTableStub,
      Pagination: PaginationStub,
      ConfirmDialog: {
        props: ['show', 'message'],
        emits: ['confirm', 'cancel'],
        template: `<div v-if="show" data-test="delete-dialog">
          <span>{{ message }}</span>
          <button data-test="confirm-delete" @click="$emit('confirm')">confirm</button>
          <button data-test="cancel-delete" @click="$emit('cancel')">cancel</button>
        </div>`
      },
      EmptyState: true,
      GroupBadge: true,
      Select: true,
      UserAttributesConfigModal: true,
      UserConcurrencyCell: true,
      UserCreateModal: true,
      UserEditModal: true,
      BaseDialog: {
        props: ['show'],
        template: '<div v-if="show"><slot /><slot name="footer" /></div>'
      },
      UserPlatformQuotaModal: true,
      UserApiKeysModal: true,
      UserAllowedGroupsModal: true,
      UserBalanceModal: true,
      UserBalanceHistoryModal: true,
      GroupReplaceModal: true,
      Icon: true,
      Teleport: true
    }
  }
})

const getToggleStatusButton = (wrapper: ReturnType<typeof mountBulkDeleteView>, id: number) => {
  const button = wrapper
    .get(`[data-test="actions-${id}"]`)
    .findAll('button')
    .find((candidate) => /admin\.users\.(disable|enable)$/.test(candidate.text()))
  if (!button) throw new Error(`toggle status button not found for user ${id}`)
  return button
}

describe('admin UsersView', () => {
  beforeEach(async () => {
    vi.useRealTimers()
    localStorage.clear()
    router = createRouter({
      history: createMemoryHistory(),
      routes: [{ name: 'AdminUsers', path: '/admin/users', component: UsersView }]
    })
    await router.push('/admin/users')

    listUsers.mockReset()
    toggleStatus.mockReset()
    deleteUser.mockReset()
    batchUpdateLimits.mockReset().mockResolvedValue({ affected: 1 })
    showError.mockReset()
    showSuccess.mockReset()
    getAllGroups.mockReset()
    getBatchUsersUsage.mockReset()
    getBatchUserCumulativeSpend.mockReset().mockResolvedValue({ zone: 'UTC', covered_days: 0, cumulative_actual_cost: {} })
    listEnabledDefinitions.mockReset()
    getBatchUserAttributes.mockReset()

    listUsers.mockResolvedValue({
      items: [createAdminUser()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getAllGroups.mockResolvedValue([])
    getBatchUsersUsage.mockResolvedValue({ stats: {} })
    listEnabledDefinitions.mockResolvedValue([])
    getBatchUserAttributes.mockResolvedValue({ values: {} })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('scopes the first list and refresh by ID, then restores saved filters without writing them', async () => {
    const visible = JSON.stringify(['role', 'status', 'group', 'apiKeyGroup', 'attr_7'])
    const filters = { role: 'admin', status: 'disabled', group: 'fixture', apiKeyGroup: 3, attributes: { 7: 'sample' } }
    localStorage.setItem('user-visible-filters', visible)
    localStorage.setItem('user-filter-values', JSON.stringify(filters))
    localStorage.setItem('admin-users-table-sort', JSON.stringify({ key: 'total_spent', order: 'asc' }))
    await router.replace({ query: { user_id: '42', other: 'keep' }, hash: '#details' })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    const clear = wrapper.get('button[title="common.clear"]')
    expect(clear.text()).toContain('ID #42')
    expect(wrapper.find('input').exists()).toBe(false)
    expect(wrapper.find('select-stub').exists()).toBe(false)
    expect(wrapper.find('button[title="admin.users.filterSettings"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="actions-42"]').text()).toContain('common.edit')
    expect(listUsers).toHaveBeenCalledTimes(1)
    await wrapper.get('button[title="common.refresh"]').trigger('click')
    await flushPromises()
    expect(listUsers.mock.calls.map(([page, , params]) => [page, params])).toEqual([
      [1, { user_id: 42, include_subscriptions: true }],
      [1, { user_id: 42, include_subscriptions: true }]
    ])
    expect(localStorage.getItem('user-filter-values')).toBe(JSON.stringify(filters))
    expect(localStorage.getItem('user-visible-filters')).toBe(visible)
    expect(localStorage.getItem('user-column-settings-version')).toBeNull()

    // A different tab can update preferences while the ticket tab is open.
    const latest = JSON.stringify({ ...filters, role: 'user' })
    localStorage.setItem('user-filter-values', latest)
    await clear.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query).toEqual({ other: 'keep' })
    expect(router.currentRoute.value.hash).toBe('#details')
    expect(wrapper.find('input[placeholder="admin.users.searchUsers"]').exists()).toBe(true)
    expect(wrapper.find('button[title="admin.users.filterSettings"]').exists()).toBe(true)
    expect(listUsers).toHaveBeenCalledTimes(3)
    expect(listUsers.mock.lastCall?.[2]).toMatchObject({
      role: 'user', status: 'disabled', group_name: 'fixture', api_key_group_id: 3,
      attributes: { 7: 'sample' }, sort_by: 'total_spent', sort_order: 'asc'
    })
    expect(listUsers.mock.lastCall?.[2].user_id).toBeUndefined()
    expect(localStorage.getItem('user-filter-values')).toBe(latest)
    wrapper.unmount()
  })

  it('uses only the latest ID when the route changes during initialization', async () => {
    let finish!: () => void
    listEnabledDefinitions.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve([]) }))
    await router.replace({ query: { user_id: '8' } })
    const wrapper = mountBulkDeleteView()
    await router.push({ query: { user_id: '42' } })
    expect(listUsers).not.toHaveBeenCalled()
    finish()
    await flushPromises()
    expect(listUsers).toHaveBeenCalledTimes(1)
    expect(listUsers.mock.lastCall?.[2].user_id).toBe(42)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:active:0')
    wrapper.unmount()
  })

  it('does not coerce invalid, repeated or unsafe query values into a user ID', async () => {
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    for (const user_id of ['0', '-1', '1.5', '1e2', '9007199254740993', ['8', '9']]) {
      await router.replace({ query: { user_id } })
      expect(wrapper.find('button[title="common.clear"]').exists()).toBe(false)
    }
    expect(listUsers).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('never renders or fetches details for other accounts when the server ignores user_id', async () => {
    vi.useFakeTimers()
    localStorage.setItem('user-hidden-columns', JSON.stringify(['balance_platform_quota']))
    await router.replace({ query: { user_id: '42' } })
    const other = createAdminUser({ id: 420 })
    listUsers.mockResolvedValueOnce({ items: [other], total: 50, pages: 3 })
      .mockResolvedValueOnce({ items: [other, createAdminUser()], total: 50, pages: 3 })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('')
    expect(wrapper.find('[data-test="next-page"]').exists()).toBe(false)
    expect(getBatchUsersUsage).not.toHaveBeenCalled()
    expect(getBatchUserCumulativeSpend).not.toHaveBeenCalled()
    await wrapper.get('button[title="common.refresh"]').trigger('click')
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:active:0')
    expect(getBatchUsersUsage).toHaveBeenCalledWith([42])
    expect(getBatchUserCumulativeSpend).toHaveBeenCalledWith([42], expect.any(AbortSignal))
    wrapper.unmount()
  })

  it('drops prior rows, pending actions and late responses when changing or clearing the ID', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    listUsers.mockResolvedValueOnce({ items: [createAdminUser()], total: 2, pages: 2 })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await wrapper.get('input[placeholder="admin.users.searchUsers"]').setValue('fixture')
    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    expect(listUsers.mock.lastCall?.[0]).toBe(2)
    await wrapper.get('[data-test="select-42"]').trigger('click')
    await wrapper.get('[data-test="bulk-delete-users"]').trigger('click')
    const confirm = wrapper.get('[data-test="confirm-delete"]')
    let finish!: (value: unknown) => void
    listUsers.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await router.push({ query: { user_id: '8' } })
    await flushPromises()
    expect(listUsers.mock.lastCall?.[0]).toBe(1)
    expect(listUsers.mock.lastCall?.[2]).toEqual({ user_id: 8, include_subscriptions: true })
    const signal = listUsers.mock.lastCall?.[3].signal
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
    expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
    listUsers.mockResolvedValueOnce({ items: [createAdminUser({ id: 9 })], total: 1, pages: 1 })
    await router.push({ query: { user_id: '9' } })
    await flushPromises()
    expect(signal.aborted).toBe(true)
    finish({ items: [createAdminUser({ id: 8 })], total: 1, pages: 1 })
    wrapper.getComponent(DataTableStub).vm.$emit('update:selectedKeys', [42, 9])
    await flushPromises()
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('9:active:0')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('9')
    await confirm.trigger('click')
    expect(deleteUser).not.toHaveBeenCalled()
    await wrapper.get('[data-test="bulk-edit-limits"]').trigger('click')
    await router.push({ query: {} })
    await flushPromises()
    expect(listUsers.mock.lastCall?.[2].search).toBe('fixture')
    expect(wrapper.get<HTMLInputElement>('input[placeholder="admin.users.searchUsers"]').element.value).toBe('fixture')
    expect(wrapper.find('#bulk-edit-user-limits-form').exists()).toBe(false)
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:active:0')
    wrapper.unmount()
  })

  it('links names and unnamed users to their own usage without putting labels in the URL', async () => {
    const rows = [createAdminUser(), createAdminUser({ id: 8, username: '  ' })]
    listUsers.mockResolvedValueOnce({ items: rows, total: rows.length, pages: 1 })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    const links = wrapper.findAllComponents(RouterLinkStub)
    expect(links.map(link => link.text())).toEqual([rows[0].username, '#8'])
    expect(links.map(link => link.props('to'))).toEqual(rows.map(row => ({
      path: '/admin/usage', query: { user_id: String(row.id) }
    })))
    wrapper.unmount()
  })

  it('shows unaggregated usage even with no published days, without inserting a banner', async () => {
    listUsers.mockResolvedValueOnce({ items: [createAdminUser(), createAdminUser({ id: 8 }), createAdminUser({ id: 9 })], total: 3, pages: 1 })
    getBatchUserCumulativeSpend.mockResolvedValueOnce({
      as_of: '2025-02-01T10:12:43Z', zone: 'UTC', covered_days: 0,
      cumulative_actual_cost: { 42: 0.125, 8: 0 }
    })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    expect(wrapper.findAll('[data-test="spent"]').map(cell => cell.text())).toEqual(['$0.13', '$0.00', '—'])
    expect(wrapper.get('[data-test="spent"] span').attributes('title')).toBe('admin.users.spendAllAvailable')
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows native recharge and published spend next to balance by default, without local sorting', async () => {
    const rows = [
      { ...createAdminUser(), total_recharged: 1.25 },
      { ...createAdminUser({ id: 8 }), total_recharged: 0 },
      createAdminUser({ id: 9 })
    ]
    listUsers.mockResolvedValueOnce({ items: rows, total: rows.length, pages: 1 })
    getBatchUserCumulativeSpend.mockResolvedValueOnce({
      start_date: '2025-02-01', end_date: '2025-02-01', zone: 'UTC', covered_days: 1,
      cumulative_actual_cost: { 42: 0.125, 8: 0, 9: 0.001 }
    })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    const columns = wrapper.getComponent(DataTableStub).props('columns')
    const balance = columns.findIndex((col: { key: string }) => col.key === 'balance')
    expect(columns.slice(balance + 1, balance + 3)).toEqual([
      { key: 'total_recharged', label: 'admin.users.totalRecharged', sortable: true },
      { key: 'total_spent', label: 'admin.users.columns.totalSpent', sortable: true }
    ])
    expect(wrapper.findAll('[data-test="recharged"]').map(cell => cell.text())).toEqual(['$1.25', '$0.00', '—'])
    expect(wrapper.findAll('[data-test="spent"]').map(cell => cell.text())).toEqual(['$0.13', '$0.00', '<$0.01'])
    expect(listUsers).toHaveBeenCalledTimes(1)
    expect(getBatchUserCumulativeSpend).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it.each(['total_recharged', 'total_spent'])('restores and pages by %s on the server, resetting the page when direction changes', async key => {
    localStorage.setItem('admin-users-table-sort', JSON.stringify({ key, order: 'desc' }))
    listUsers.mockResolvedValue({ items: [createAdminUser()], total: 45, page: 1, page_size: 20, pages: 3 })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    const sorted = (page: number, order: string) => expect(listUsers).toHaveBeenLastCalledWith(
      page, 20, expect.objectContaining({ sort_by: key, sort_order: order }), expect.any(Object)
    )
    sorted(1, 'desc')
    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    sorted(2, 'desc')
    wrapper.getComponent(DataTableStub).vm.$emit('sort', key, 'asc')
    await flushPromises()
    sorted(1, 'asc')
    wrapper.unmount()
  })

  it('ignores a hidden amount column when restoring sorting', async () => {
    localStorage.setItem('admin-users-table-sort', JSON.stringify({ key: 'total_spent', order: 'asc' }))
    localStorage.setItem('user-hidden-columns', JSON.stringify(['total_spent']))
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({
      sort_by: 'created_at', sort_order: 'desc'
    }), expect.any(Object))
    expect(getBatchUserCumulativeSpend).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('shows both totals on upgrade without changing existing column preferences', async () => {
    vi.useFakeTimers()
    const hidden = ['status', 'usage', 'usage_anthropic', 'usage_openai', 'usage_gemini', 'usage_antigravity', 'balance_platform_quota']
    localStorage.setItem('user-column-settings-version', '3')
    localStorage.setItem('user-hidden-columns', JSON.stringify(hidden))
    const rows = [createAdminUser(), createAdminUser({ id: 8 }), createAdminUser({ id: 9 })]
    listUsers.mockResolvedValue({ items: rows, total: rows.length, pages: 1 })
    getBatchUserCumulativeSpend.mockResolvedValue({
      start_date: '2025-02-01', end_date: '2025-04-01', zone: 'UTC', covered_days: 3,
      cumulative_actual_cost: { 42: 0.125, 8: 0 }
    })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60)
    await flushPromises()
    expect(getBatchUserCumulativeSpend).toHaveBeenCalledTimes(1)
    expect(getBatchUserCumulativeSpend).toHaveBeenCalledWith(rows.map(row => row.id), expect.any(AbortSignal))
    expect(getBatchUsersUsage).not.toHaveBeenCalled()
    expect(wrapper.find('[data-test="recharged"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-test="spent"]').map(cell => cell.text())).toEqual(['$0.13', '$0.00', '—'])
    expect(JSON.parse(wrapper.get('[role="status"]').text())).toEqual({
      start: '2025-02-01', end: '2025-04-01', zone: 'UTC', days: 3
    })
    expect(JSON.parse(localStorage.getItem('user-hidden-columns')!)).toEqual(hidden)
    wrapper.unmount()
    const restored = mountBulkDeleteView()
    await flushPromises()
    expect(restored.get('[data-test="spent"]').text()).toBe('$0.13')
    expect(restored.get('[data-test="columns"]').text().split(',')).not.toContain('status')
    restored.unmount()
  })

  it('remembers each explicit hide and only requests cumulative spend when it becomes visible', async () => {
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    for (const label of ['admin.users.totalRecharged', 'admin.users.columns.totalSpent']) {
      await wrapper.findAll('button').find(button => button.text() === label)!.trigger('click')
    }
    expect(JSON.parse(localStorage.getItem('user-hidden-columns')!)).toEqual(
      expect.arrayContaining(['total_recharged', 'total_spent'])
    )
    wrapper.unmount()

    getBatchUserCumulativeSpend.mockClear()
    const restored = mountBulkDeleteView()
    await flushPromises()
    expect(restored.find('[data-test="recharged"]').exists()).toBe(false)
    expect(restored.find('[data-test="spent"]').exists()).toBe(false)
    await restored.get('button[title="admin.users.columnSettings"]').trigger('click')
    await restored.findAll('button').find(button => button.text() === 'admin.users.totalRecharged')!.trigger('click')
    expect(restored.find('[data-test="recharged"]').exists()).toBe(true)
    expect(getBatchUserCumulativeSpend).not.toHaveBeenCalled()
    await restored.findAll('button').find(button => button.text() === 'admin.users.columns.totalSpent')!.trigger('click')
    expect(getBatchUserCumulativeSpend).toHaveBeenCalledTimes(1)
    restored.unmount()
  })

  it('does not treat missing coverage, a late page or a failed read as zero', async () => {
    let finish!: (value: unknown) => void
    getBatchUserCumulativeSpend.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      .mockRejectedValueOnce(new Error('unavailable'))
      .mockResolvedValueOnce({ zone: 'UTC', covered_days: 0, cumulative_actual_cost: {} })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    expect(wrapper.get('[data-test="spent"]').text()).toBe('—')
    const signal = getBatchUserCumulativeSpend.mock.calls[0][1]
    listUsers.mockResolvedValueOnce({ items: [createAdminUser({ id: 9 })], total: 2, pages: 2 })
    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    expect(signal.aborted).toBe(true)
    expect(getBatchUserCumulativeSpend).toHaveBeenLastCalledWith([9], expect.any(AbortSignal))
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.users.spendLoadFailed')
    await wrapper.getComponent(SourcesAdminLoadError).get('button').trigger('click')
    finish({ covered_days: 1, cumulative_actual_cost: { 9: 1 } })
    await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toBe('admin.users.spendUnavailable')
    expect(wrapper.get('[data-test="spent"]').text()).toBe('—')
    expect(listUsers).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('keeps the normal toolbar mounted and inactive until the user clears the selection', async () => {
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    const settings = wrapper.get('button[title="admin.users.columnSettings"]')
    const toolbar = settings.element.parentElement!.parentElement!
    expect(toolbar.hasAttribute('inert')).toBe(false)
    await wrapper.get('[data-test="select-42"]').trigger('click')
    expect(toolbar.hasAttribute('inert')).toBe(true)
    expect(wrapper.get('[data-test="bulk-delete-users"]').attributes('aria-label')).toBe('admin.users.bulkDelete.action:1')
    await wrapper.get('[data-test="clear-user-selection"]').trigger('click')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
    expect(toolbar.hasAttribute('inert')).toBe(false)
    expect(wrapper.find('[data-test="bulk-delete-users"]').exists()).toBe(false)
    expect(deleteUser).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  describe('bulk actions when a user search fails', () => {
    let wrapper: ReturnType<typeof mountBulkDeleteView>
    const search = () => wrapper.get<HTMLInputElement>('input[placeholder="admin.users.searchUsers"]')
    const retry = () => wrapper.getComponent(SourcesAdminLoadError).get<HTMLButtonElement>('button')
    const remove = () => wrapper.get<HTMLButtonElement>('[data-test="bulk-delete-users"]')
    const edit = () => wrapper.get<HTMLButtonElement>('[data-test="bulk-edit-limits"]')

    beforeEach(async () => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      wrapper = mountBulkDeleteView()
      await flushPromises()
      await wrapper.get('[data-test="select-42"]').trigger('click')
      listUsers.mockRejectedValueOnce(new Error('unavailable'))
    })

    afterEach(() => {
      wrapper.unmount()
      vi.restoreAllMocks()
    })

    async function finishFailedSearch() {
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
      expect(wrapper.get('[role="alert"]').text()).toBe('admin.users.failedToLoad')
      expect(wrapper.get('[data-test="select-42"]').isVisible()).toBe(false)
    }

    it('blocks clicks and keyboard focus through retry, then restores the selection', async () => {
      await search().setValue('changed')
      await finishFailedSearch()
      const retryButton = retry().element
      retryButton.focus()
      for (const button of [remove().element, edit().element]) {
        expect(button.disabled).toBe(true)
        button.focus()
        expect(document.activeElement).toBe(retryButton)
        // Also cover a queued activation delivered after the button was disabled.
        button.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 0 }))
      }
      await wrapper.vm.$nextTick()
      expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
      expect(wrapper.find('#bulk-edit-user-limits-form').exists()).toBe(false)
      expect(deleteUser).not.toHaveBeenCalled()
      expect(batchUpdateLimits).not.toHaveBeenCalled()

      let finish!: () => void
      listUsers.mockReturnValueOnce(new Promise(resolve => {
        finish = () => resolve({
          items: [createAdminUser(), createAdminUser({ id: 43, role: 'admin' })], total: 2, pages: 1
        })
      }))
      await retry().trigger('click')
      expect(listUsers.mock.lastCall?.[2].search).toBe('changed')
      expect(remove().element.disabled).toBe(true)
      expect(edit().element.disabled).toBe(true)
      finish()
      await flushPromises()
      expect(wrapper.get('[data-test="select-42"]').isVisible()).toBe(true)
      expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')
      expect(wrapper.get('[data-test="actions-43"]').text()).not.toContain('admin.users.disable')
      expect(remove().element.disabled).toBe(false)
      expect(edit().element.disabled).toBe(false)
      await remove().trigger('click')
      expect(wrapper.get('[data-test="delete-dialog"]').text()).toContain('admin.users.bulkDelete.confirm:1')
      expect(deleteUser).not.toHaveBeenCalled()
    })

    it('invalidates an open delete confirmation and keeps clear and retry accessible', async () => {
      await search().setValue('changed')
      await remove().trigger('click')
      const pendingConfirm = wrapper.get('[data-test="confirm-delete"]')
      await finishFailedSearch()
      expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
      await pendingConfirm.trigger('click')
      await flushPromises()
      expect(deleteUser).not.toHaveBeenCalled()
      expect(listUsers).toHaveBeenCalledTimes(2)
      await wrapper.get('[data-test="clear-user-selection"]').trigger('click')
      expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
      expect(wrapper.find('[data-test="bulk-delete-users"]').exists()).toBe(false)
      await retry().trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
      expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
    })

    it('prevents a pending limits form submission and does not reopen the form on retry', async () => {
      const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
      await search().setValue('changed')
      await edit().trigger('click')
      const form = wrapper.get('#bulk-edit-user-limits-form')
      await form.get('[data-test="enable-concurrency"]').trigger('click')
      await form.get('[data-test="concurrency-input"]').setValue('3')
      expect(wrapper.get('[data-test="submit"]').attributes('disabled')).toBeUndefined()
      await finishFailedSearch()
      await form.trigger('submit')
      expect(batchUpdateLimits).not.toHaveBeenCalled()
      expect(confirm).not.toHaveBeenCalled()
      expect(wrapper.find('#bulk-edit-user-limits-form').exists()).toBe(false)
      await retry().trigger('click')
      await flushPromises()
      expect(wrapper.find('#bulk-edit-user-limits-form').exists()).toBe(false)
      expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')
    })

    it('does not unlock the selection on stale or canceled retry responses', async () => {
      await search().setValue('first')
      await finishFailedSearch()
      let finish!: () => void
      listUsers.mockReturnValueOnce(new Promise(resolve => {
        finish = () => resolve({ items: [createAdminUser()], total: 1, pages: 1 })
      }))
      await retry().trigger('click')
      const signal = listUsers.mock.lastCall?.[3].signal
      listUsers.mockRejectedValueOnce(new Error('still unavailable'))
      await search().setValue('second')
      await finishFailedSearch()
      expect(signal.aborted).toBe(true)
      finish()
      await flushPromises()
      expect(remove().element.disabled).toBe(true)
      listUsers.mockRejectedValueOnce({ code: 'ERR_CANCELED' })
      await retry().trigger('click')
      await flushPromises()
      expect(retry().element.disabled).toBe(false)
      expect(remove().element.disabled).toBe(true)
      expect(edit().element.disabled).toBe(true)
      expect(showError).toHaveBeenCalledTimes(2)
    })

    it('searches only committed IME text and does not treat candidate confirmation as an action', async () => {
      const input = search().element
      input.focus()
      input.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
      input.value = 'xin'
      input.dispatchEvent(new InputEvent('input', { bubbles: true, isComposing: true }))
      await vi.advanceTimersByTimeAsync(350)
      expect(listUsers).toHaveBeenCalledTimes(1)
      input.value = '新'
      input.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true }))
      input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', keyCode: 229, bubbles: true }))
      input.dispatchEvent(new InputEvent('input', { bubbles: true }))
      await finishFailedSearch()
      expect(document.activeElement).toBe(input)
      expect(listUsers).toHaveBeenCalledTimes(2)
      expect(listUsers.mock.lastCall?.[2].search).toBe('新')
      expect(remove().element.disabled).toBe(true)
      expect(edit().element.disabled).toBe(true)
      expect(deleteUser).not.toHaveBeenCalled()
      expect(batchUpdateLimits).not.toHaveBeenCalled()
    })
  })

  it('cancels bulk deletion without deleting or clearing selected users', async () => {
    const wrapper = mountBulkDeleteView()
    await flushPromises()

    expect(wrapper.find('[data-test="bulk-delete-users"]').exists()).toBe(false)
    await wrapper.get('[data-test="select-42"]').trigger('click')
    await wrapper.get('[data-test="bulk-delete-users"]').trigger('click')
    expect(wrapper.get('[data-test="delete-dialog"]').text()).toContain('admin.users.bulkDelete.confirm:1')
    expect(deleteUser).not.toHaveBeenCalled()

    await wrapper.get('[data-test="cancel-delete"]').trigger('click')
    expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
    expect(deleteUser).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')
    wrapper.unmount()
  })

  it.each([
    { failedIds: [], remaining: '', deleted: 2 },
    { failedIds: [43], remaining: '43', deleted: 1 },
    { failedIds: [42, 43], remaining: '42,43', deleted: 0 }
  ])('deletes across pages and retains failures: $remaining', async ({ failedIds, remaining, deleted }) => {
    listUsers.mockImplementation(async (page: number) => ({
      items: [createAdminUser({ id: page === 2 ? 43 : 42 })],
      total: 2, page, page_size: 20, pages: 2
    }))
    deleteUser.mockImplementation(async (id: number) => {
      if (failedIds.includes(id)) throw new Error('Cannot delete user')
    })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await wrapper.get('[data-test="select-42"]').trigger('click')
    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-test="select-43"]').trigger('click')
    await wrapper.get('[data-test="bulk-delete-users"]').trigger('click')
    expect(deleteUser).not.toHaveBeenCalled()

    await wrapper.get('[data-test="confirm-delete"]').trigger('click')
    await flushPromises()

    expect(deleteUser.mock.calls).toEqual([[42], [43]])
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe(remaining)
    expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
    if (deleted) {
      expect(showSuccess).toHaveBeenCalledWith(`admin.users.bulkDelete.success:${deleted}`)
      expect(listUsers.mock.lastCall?.[0]).toBe(1)
    } else {
      expect(showSuccess).not.toHaveBeenCalled()
    }
    if (failedIds.length) expect(showError).toHaveBeenCalledWith(`admin.users.bulkDelete.failed:${failedIds.length}`)
    else expect(showError).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('deletes the confirmed selection while preserving users selected during deletion', async () => {
    listUsers.mockResolvedValue({
      items: [createAdminUser({ id: 42 }), createAdminUser({ id: 43 })],
      total: 2, page: 1, page_size: 20, pages: 1
    })
    let finishDelete!: () => void
    deleteUser.mockImplementation(() => new Promise<void>(resolve => { finishDelete = resolve }))
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await wrapper.get('[data-test="select-42"]').trigger('click')
    await wrapper.get('[data-test="bulk-delete-users"]').trigger('click')
    await wrapper.get('[data-test="confirm-delete"]').trigger('click')
    expect(wrapper.get('[data-test="bulk-delete-users"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="select-43"]').trigger('click')
    finishDelete()
    await flushPromises()

    expect(deleteUser.mock.calls).toEqual([[42]])
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('43')
    wrapper.unmount()
  })

  it('updates only the toggled row in place without reloading the list', async () => {
    listUsers.mockResolvedValue({
      items: [createAdminUser({ id: 42, current_concurrency: 3 }), createAdminUser({ id: 43 })],
      total: 2, page: 1, page_size: 20, pages: 1
    })
    toggleStatus.mockResolvedValue(
      createAdminUser({ id: 42, status: 'disabled', current_concurrency: undefined })
    )
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:active:3,43:active:0')

    await getToggleStatusButton(wrapper, 42).trigger('click')
    await flushPromises()

    expect(toggleStatus.mock.calls).toEqual([[42, 'disabled']])
    expect(listUsers).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:disabled:3,43:active:0')
    expect(getToggleStatusButton(wrapper, 42).text()).toBe('admin.users.enable')
    expect(showSuccess).toHaveBeenCalledWith('admin.users.userDisabled')
    wrapper.unmount()
  })

  it('keeps the row untouched when toggling status fails', async () => {
    toggleStatus.mockRejectedValue(new Error('boom'))
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountBulkDeleteView()
    await flushPromises()

    await getToggleStatusButton(wrapper, 42).trigger('click')
    await flushPromises()

    expect(listUsers).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:active:0')
    expect(showError).toHaveBeenCalledWith('admin.users.failedToToggle')
    expect(showSuccess).not.toHaveBeenCalled()
    errorSpy.mockRestore()
    wrapper.unmount()
  })

  it('reloads the list when a list request is in flight as the toggle resolves', async () => {
    let finishToggle!: (user: AdminUser) => void
    toggleStatus.mockImplementation(() => new Promise<AdminUser>(resolve => { finishToggle = resolve }))
    const wrapper = mountBulkDeleteView()
    await flushPromises()

    await getToggleStatusButton(wrapper, 42).trigger('click')
    listUsers.mockImplementationOnce(() => new Promise(() => {}))
    await wrapper.get('[data-test="sort-last-used"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenCalledTimes(2)

    listUsers.mockResolvedValue({
      items: [createAdminUser({ status: 'disabled' })],
      total: 1, page: 1, page_size: 20, pages: 1
    })
    finishToggle(createAdminUser({ status: 'disabled' }))
    await flushPromises()

    expect(listUsers).toHaveBeenCalledTimes(3)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:disabled:0')
    wrapper.unmount()
  })

  it('shows active, used, and created activity columns in order and requests last_used_at sort', async () => {
    const wrapper = mount(UsersView, {
      global: {
        plugins: [router],
        stubs: {
          RouterLink: RouterLinkStub,
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: {
            template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
          },
          DataTable: DataTableStub,
          Pagination: true,
          ConfirmDialog: true,
          EmptyState: true,
          GroupBadge: true,
          Select: true,
          UserAttributesConfigModal: true,
          UserConcurrencyCell: true,
          UserCreateModal: true,
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()

    const columns = wrapper.get('[data-test="columns"]').text()
    const visibleColumns = columns.split(',')
    expect(visibleColumns.slice(-4, -1)).toEqual(['last_active_at', 'last_used_at', 'created_at'])
    expect(visibleColumns).not.toContain('last_login_at')

    await wrapper.get('[data-test="sort-last-used"]').trigger('click')
    await flushPromises()

    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({
        sort_by: 'last_used_at',
        sort_order: 'desc'
      }),
      expect.any(Object)
    )
  })

  it('requests global usage sorting and clears it when switching to last_used_at', async () => {
    vi.useFakeTimers()
    localStorage.setItem('user-column-settings-version', '3')
    localStorage.setItem(
      'user-hidden-columns',
      JSON.stringify([
        'notes',
        'groups',
        'subscriptions',
        'concurrency',
        'usage_anthropic',
        'usage_openai',
        'usage_gemini',
        'usage_antigravity',
        'balance_platform_quota'
      ])
    )

    listUsers.mockResolvedValue({
      items: [
        createAdminUser({ id: 1, email: 'last-used-first@example.com' }),
        createAdminUser({ id: 2, email: 'usage-first@example.com' })
      ],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getBatchUsersUsage.mockResolvedValue({
      stats: {
        1: { user_id: 1, today_actual_cost: 1, total_actual_cost: 1, by_platform: [] },
        2: { user_id: 2, today_actual_cost: 9, total_actual_cost: 9, by_platform: [] }
      }
    })

    const wrapper = mount(UsersView, {
      global: {
        plugins: [router],
        stubs: {
          RouterLink: RouterLinkStub,
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: {
            template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
          },
          DataTable: DataTableStub,
          Pagination: true,
          ConfirmDialog: true,
          EmptyState: true,
          GroupBadge: true,
          Select: true,
          UserAttributesConfigModal: true,
          UserConcurrencyCell: true,
          UserCreateModal: true,
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()
    await vi.advanceTimersByTimeAsync(50)
    await flushPromises()

    expect(wrapper.get('[data-test="row-order"]').text()).toBe('last-used-first@example.com,usage-first@example.com')

    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()

    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_today', sort_order: 'desc' }), expect.any(Object))
    // Keep server order even when the asynchronously loaded page costs disagree.
    await vi.advanceTimersByTimeAsync(50)
    await flushPromises()
    expect(wrapper.get('[data-test="row-order"]').text()).toBe('last-used-first@example.com,usage-first@example.com')
    expect(localStorage.getItem('admin-users-usage-sort')).toContain('"key":"usage"')

    await wrapper.get('[data-test="sort-last-used"]').trigger('click')
    await flushPromises()

    expect(localStorage.getItem('admin-users-usage-sort')).toBeNull()
    expect(wrapper.get('[data-test="row-order"]').text()).toBe('last-used-first@example.com,usage-first@example.com')
    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({
        sort_by: 'last_used_at',
        sort_order: 'desc'
      }),
      expect.any(Object)
    )
  })

  it('retains restored platform usage sorting across pages and resets the page on sort changes', async () => {
    localStorage.setItem('user-column-settings-version', '3')
    localStorage.setItem('user-hidden-columns', JSON.stringify(['balance_platform_quota', 'usage_anthropic', 'usage_openai', 'usage_gemini', 'usage_antigravity']))
    localStorage.setItem('admin-users-usage-sort', JSON.stringify({ key: 'usage_openai', metric: 'total', order: 'asc' }))
    listUsers.mockResolvedValue({ items: [createAdminUser()], total: 45, page: 1, page_size: 20, pages: 3 })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_openai_total', sort_order: 'asc' }), expect.any(Object))
    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(2, 20, expect.objectContaining({ sort_by: 'usage_openai_total', sort_order: 'asc' }), expect.any(Object))
    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_today', sort_order: 'desc' }), expect.any(Object))
    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_today', sort_order: 'asc' }), expect.any(Object))
    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'created_at', sort_order: 'desc' }), expect.any(Object))
    expect(localStorage.getItem('admin-users-usage-sort')).toBeNull()
    wrapper.unmount()
  })

  it('keeps selected user IDs across pages and clears them after a successful bulk update', async () => {
    let refreshed = false
    listUsers.mockImplementation(async (page: number) => {
      const user = page === 2
        ? createAdminUser({
            id: 43,
            email: refreshed ? 'refreshed-page-two@example.com' : 'page-two@example.com'
          })
        : createAdminUser({ id: 42, email: 'page-one@example.com' })
      return {
        items: [user],
        total: 2,
        page,
        page_size: 20,
        pages: 2
      }
    })

    const wrapper = mount(UsersView, {
      global: {
        plugins: [router],
        stubs: {
          RouterLink: RouterLinkStub,
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: {
            template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
          },
          DataTable: DataTableStub,
          Pagination: PaginationStub,
          ConfirmDialog: true,
          EmptyState: true,
          GroupBadge: true,
          Select: true,
          UserAttributesConfigModal: true,
          UserConcurrencyCell: true,
          UserCreateModal: true,
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()

    expect(wrapper.find('[data-test="bulk-edit-limits"]').exists()).toBe(false)
    await wrapper.get('[data-test="select-42"]').trigger('click')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')
    expect(wrapper.find('[data-test="bulk-edit-limits"]').exists()).toBe(true)

    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')

    await wrapper.get('[data-test="select-43"]').trigger('click')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42,43')

    await wrapper.get('[data-test="bulk-edit-limits"]').trigger('click')
    expect(wrapper.get('[data-test="bulk-modal-ids"]').text()).toBe('42,43')

    const callsBeforeSuccess = listUsers.mock.calls.length
    refreshed = true
    await wrapper.get('[data-test="bulk-success"]').trigger('click')
    await flushPromises()

    expect(listUsers.mock.calls.length).toBeGreaterThan(callsBeforeSuccess)
    expect(wrapper.get('[data-test="row-order"]').text()).toBe('refreshed-page-two@example.com')
    expect(wrapper.find('[data-test="bulk-edit-limits"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
  })
})
