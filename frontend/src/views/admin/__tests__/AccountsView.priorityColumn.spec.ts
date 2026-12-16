import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import AccountsView from '../AccountsView.vue'
import { enqueueAccountUpdate } from '@/features/sources/accounts/accountUpdateQueue'
import type { Account } from '@/types'

const { listAccounts, getAccount, updateAccount, showError } = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  getAccount: vi.fn(),
  updateAccount: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      getById: getAccount,
      update: updateAccount,
      listWithEtag: vi.fn(),
      getBatchTodayStats: vi.fn().mockResolvedValue({ stats: {} }),
      getUpstreamBillingProbeSettings: vi.fn().mockResolvedValue({ enabled: true, interval_minutes: 30 }),
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn()
    },
    proxies: { getAllWithCount: vi.fn().mockResolvedValue([]) },
    groups: { getAll: vi.fn().mockResolvedValue([]) }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showSuccess: vi.fn(), showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key })
  }
})

const DataTableStub = {
  props: ['columns', 'data'],
  emits: ['sort'],
  template: `
    <div data-test="data-table">
      <span v-for="column in columns" :key="column.key" :data-column="column.key">
        {{ column.sortable ? 'sortable' : 'fixed' }}
      </span>
      <button data-test="sort-priority" @click="$emit('sort', 'priority', 'desc')" />
      <div v-for="row in data" :key="row.id">
        <slot v-if="columns.some(column => column.key === 'load_factor')" name="cell-load_factor" :row="row" />
        <slot v-if="columns.some(column => column.key === 'priority')" name="cell-priority" :row="row" />
        <slot name="cell-actions" :row="row" />
      </div>
    </div>
  `
}

function mountView() {
  return mount(AccountsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: {
          template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
        },
        DataTable: DataTableStub,
        AccountTableActions: { template: '<div><slot name="after" /></div>' },
        AccountTableFilters: true,
        AccountBulkActionsBar: true,
        Pagination: true,
        ConfirmDialog: true,
        AccountActionMenu: true,
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: true,
        AccountStatsModal: true,
        ScheduledTestsPanel: true,
        SyncFromCrsModal: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true,
        CreateAccountModal: true,
        EditAccountModal: {
          props: ['show', 'account'],
          emits: ['close'],
          template: `
            <div v-if="show" data-test="edit-modal">
              <span data-test="edit-detail">{{ account.priority }}:{{ account.load_factor }}</span>
              <button data-test="close-edit" @click="$emit('close')" />
            </div>
          `
        },
        BulkEditAccountModal: true,
        PlatformTypeBadge: true,
        AccountCapacityCell: true,
        AccountStatusIndicator: true,
        AccountTodayStatsCell: true,
        AccountGroupsCell: true,
        AccountUsageCell: true,
        HelpTooltip: true,
        Icon: true,
        Teleport: true
      }
    }
  })
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: Error) => void
  const promise = new Promise<T>((ok, fail) => { resolve = ok; reject = fail })
  return { promise, resolve, reject }
}

function setUpAccount() {
  const account = { id: 7, name: 'Example', platform: 'openai', type: 'apikey',
    status: 'active', schedulable: true, concurrency: 8, load_factor: 4, priority: 3,
    group_ids: [], extra: {} } as Account
  listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
  getAccount.mockResolvedValue(account)
  return account
}

const editButton = (wrapper: ReturnType<typeof mountView>) =>
  wrapper.findAll('button').find(button => button.text() === 'common.edit')!

async function editDetail(wrapper: ReturnType<typeof mountView>) {
  await vi.dynamicImportSettled()
  return wrapper.get('[data-test="edit-detail"]').text()
}

describe('admin AccountsView scheduling column preferences', () => {
  beforeEach(() => {
    localStorage.clear()
    getAccount.mockReset()
    updateAccount.mockReset()
    showError.mockReset()
    listAccounts.mockReset().mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
      pages: 0
    })
  })

  it('shows priority as a sortable column for fresh preferences', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-column="priority"]').text()).toBe('sortable')
    expect(wrapper.get('[data-column="load_factor"]').text()).toBe('fixed')
    const keys = wrapper.findAll('[data-column]').map(column => column.attributes('data-column'))
    expect(keys.indexOf('load_factor')).toBe(keys.indexOf('priority') - 1)

    await wrapper.get('[data-test="sort-priority"]').trigger('click')
    await flushPromises()

    expect(listAccounts).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({ sort_by: 'priority', sort_order: 'desc' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  it('preserves an existing preference that explicitly hides priority', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['priority', 'today_stats']))
    localStorage.setItem('account-hidden-columns-version', 'scheduler-score-hidden-by-default')

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-column="priority"]').exists()).toBe(false)
    expect(wrapper.find('[data-column="load_factor"]').exists()).toBe(true)
    expect(JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')).toEqual([
      'priority',
      'today_stats'
    ])
  })

  it('keeps priority visible while migrating older saved preferences', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['today_stats']))

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-column="priority"]').text()).toBe('sortable')
    expect(wrapper.find('[data-column="load_factor"]').exists()).toBe(true)
    expect(JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')).toEqual(
      expect.arrayContaining(['today_stats', 'scheduler_score'])
    )
    expect(JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')).not.toContain('priority')
  })

  it('preserves an explicit hidden load factor preference without hiding priority', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['load_factor', 'today_stats']))
    localStorage.setItem('account-hidden-columns-version', 'scheduler-score-hidden-by-default')

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-column="load_factor"]').exists()).toBe(false)
    expect(wrapper.find('[data-column="priority"]').exists()).toBe(true)
    expect(JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')).toEqual([
      'load_factor',
      'today_stats'
    ])
    wrapper.unmount()
  })

  it.each([false, true])('keeps a pending load factor save owned by the page across column remounts (failure: %s)', async failure => {
    const account = setUpAccount()
    let resolve!: (value: Account) => void
    let reject!: (error: Error) => void
    updateAccount.mockReturnValue(new Promise<Account>((ok, fail) => { resolve = ok; reject = fail }))
    const wrapper = mountView()
    await flushPromises()

    try {
      await wrapper.get('[data-testid="account-load-factor-increment"]').trigger('click')
      expect(updateAccount).not.toHaveBeenCalled()
      await wrapper.get('button[title="admin.accounts.moreActions"]').trigger('click')
      const toggle = () => wrapper.findAll('button').find(button => button.text() === 'admin.accounts.loadFactor')!
      await toggle().trigger('click')
      expect(wrapper.find('[data-testid="account-load-factor-cell"]').exists()).toBe(false)
      expect(updateAccount).toHaveBeenCalledTimes(1)
      expect(updateAccount).toHaveBeenCalledWith(7, { load_factor: 5 })

      await toggle().trigger('click')
      for (const part of ['decrement', 'value', 'increment']) {
        const button = wrapper.get(`[data-testid="account-load-factor-${part}"]`)
        expect(button.attributes('disabled')).toBeDefined()
        await button.trigger('click')
      }
      expect(updateAccount).toHaveBeenCalledTimes(1)

      if (failure) reject(new Error('Save failed'))
      else resolve({ ...account, load_factor: 5 })
      await flushPromises()
      expect(wrapper.get('[data-testid="account-load-factor-value"]').text()).toBe(failure ? '4' : '5')
      expect(wrapper.get('[data-testid="account-load-factor-value"]').attributes('disabled')).toBeUndefined()
      expect(showError).toHaveBeenCalledTimes(failure ? 1 : 0)
      expect(updateAccount).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
    }
  })

  it('flushes both confirmed clicks and waits for both saves before reading fresh edit values', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const account = setUpAccount()
    const prioritySave = deferred<Account>()
    const loadFactorSave = deferred<Account>()
    const detail = deferred<Account>()
    updateAccount.mockImplementation((_id, updates) =>
      'priority' in updates ? prioritySave.promise : loadFactorSave.promise
    )
    getAccount.mockReturnValueOnce(detail.promise)
    const wrapper = mountView()
    await flushPromises()

    try {
      const priority = () => wrapper.get('[data-testid="account-priority-increment"]')
      const loadFactor = () => wrapper.get('[data-testid="account-load-factor-increment"]')
      await priority().trigger('click')
      await loadFactor().trigger('click')
      expect(updateAccount).not.toHaveBeenCalled()

      await editButton(wrapper).trigger('click')
      expect(updateAccount).toHaveBeenCalledTimes(2)
      expect(updateAccount).toHaveBeenCalledWith(7, { priority: 4 })
      expect(updateAccount).toHaveBeenCalledWith(7, { load_factor: 5 })
      expect(getAccount).not.toHaveBeenCalled()
      expect(editButton(wrapper).attributes('aria-busy')).toBe('true')
      expect(wrapper.find('[data-test="edit-modal"]').exists()).toBe(false)

      prioritySave.resolve({ ...account, priority: 4 })
      await flushPromises()
      expect(getAccount).not.toHaveBeenCalled()

      const saved = { ...account, priority: 4, load_factor: 5 }
      loadFactorSave.resolve(saved)
      await flushPromises()
      expect(getAccount).toHaveBeenCalledTimes(1)
      expect(getAccount).toHaveBeenCalledWith(7)
      expect(priority().attributes('disabled')).toBeDefined()
      expect(loadFactor().attributes('disabled')).toBeDefined()
      await priority().trigger('click')
      await editButton(wrapper).trigger('click')

      detail.resolve(saved)
      await flushPromises()
      expect(await editDetail(wrapper)).toBe('4:5')
      expect(priority().attributes('disabled')).toBeDefined()
      expect(loadFactor().attributes('disabled')).toBeDefined()
      await vi.advanceTimersByTimeAsync(450)
      expect(getAccount).toHaveBeenCalledTimes(1)
      expect(updateAccount).toHaveBeenCalledTimes(2)
      expect(showError).not.toHaveBeenCalled()
      await wrapper.get('[data-test="close-edit"]').trigger('click')
      expect(priority().attributes('disabled')).toBeUndefined()
      expect(loadFactor().attributes('disabled')).toBeUndefined()
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it.each([
    ['priority', 'admin.accounts.columns.priority', { priority: 4 }],
    ['load-factor', 'admin.accounts.loadFactor', { load_factor: 5 }]
  ] as const)('opens with server values after a detached %s save fails once', async (field, label, payload) => {
    setUpAccount()
    const request = deferred<Account>()
    updateAccount.mockReturnValueOnce(request.promise)
    const wrapper = mountView()
    await flushPromises()

    try {
      await wrapper.get(`[data-testid="account-${field}-increment"]`).trigger('click')
      await wrapper.get('button[title="admin.accounts.moreActions"]').trigger('click')
      await wrapper.findAll('button').find(button => button.text() === label)!.trigger('click')
      expect(wrapper.find(`[data-testid="account-${field}-cell"]`).exists()).toBe(false)
      expect(updateAccount).toHaveBeenCalledWith(7, payload)

      await editButton(wrapper).trigger('click')
      expect(getAccount).not.toHaveBeenCalled()
      request.reject(new Error('Save failed'))
      await flushPromises()
      expect(showError).toHaveBeenCalledTimes(1)
      expect(showError).toHaveBeenCalledWith('Save failed')
      expect(await editDetail(wrapper)).toBe('3:4')
      expect(updateAccount).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
    }
  })

  it.each(['priority', 'load-factor'])('does not submit unconfirmed %s text when opening the edit modal', async field => {
    setUpAccount()
    const wrapper = mountView()
    await flushPromises()

    try {
      await wrapper.get(`[data-testid="account-${field}-value"]`).trigger('click')
      await wrapper.get(`[data-testid="account-${field}-input"]`).setValue('99')
      const pointerDown = new Event('pointerdown', { bubbles: true, cancelable: true })
      expect(editButton(wrapper).element.dispatchEvent(pointerDown)).toBe(false)
      await editButton(wrapper).trigger('click')
      await flushPromises()
      expect(wrapper.find(`[data-testid="account-${field}-input"]`).exists()).toBe(false)
      expect(updateAccount).not.toHaveBeenCalled()
      expect(await editDetail(wrapper)).toBe('3:4')
    } finally {
      wrapper.unmount()
    }
  })

  it.each([
    ['priority', { priority: 4 }, '4:4'],
    ['load-factor', { load_factor: 5 }, '3:5']
  ] as const)('preserves the earlier %s click when taking unconfirmed text to the edit modal', async (field, payload, detail) => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const account = setUpAccount()
    const save = deferred<Account>()
    let saved = account
    updateAccount.mockImplementationOnce(async () => {
      saved = await save.promise
      return saved
    })
    getAccount.mockImplementation(async () => saved)
    const wrapper = mountView()
    await flushPromises()

    try {
      await wrapper.get(`[data-testid="account-${field}-increment"]`).trigger('click')
      await wrapper.get(`[data-testid="account-${field}-value"]`).trigger('click')
      await wrapper.get(`[data-testid="account-${field}-input"]`).setValue('99')
      expect(updateAccount).not.toHaveBeenCalled()

      await editButton(wrapper).trigger('click')
      expect(updateAccount).toHaveBeenCalledTimes(1)
      expect(updateAccount).toHaveBeenCalledWith(7, payload)
      expect(getAccount).not.toHaveBeenCalled()
      save.resolve({ ...account, ...payload })
      await flushPromises()

      expect(await editDetail(wrapper)).toBe(detail)
      await vi.advanceTimersByTimeAsync(450)
      expect(updateAccount).toHaveBeenCalledTimes(1)
    } finally {
      save.resolve(account)
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it('does not start a detail read after leaving the page while a quick save is pending', async () => {
    const account = setUpAccount()
    const request = deferred<Account>()
    updateAccount.mockReturnValueOnce(request.promise)
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('[data-testid="account-priority-increment"]').trigger('click')
    await editButton(wrapper).trigger('click')
    expect(getAccount).not.toHaveBeenCalled()
    wrapper.unmount()

    request.resolve({ ...account, priority: 4 })
    await flushPromises()
    expect(updateAccount).toHaveBeenCalledTimes(1)
    expect(getAccount).not.toHaveBeenCalled()
  })

  it('waits for same-account writes queued before this page mounted', async () => {
    const account = setUpAccount()
    const request = deferred<Account>()
    let saved = account
    const queued = enqueueAccountUpdate(account.id, async () => {
      saved = await request.promise
      return saved
    })
    getAccount.mockImplementation(async () => saved)
    const wrapper = mountView()
    await flushPromises()

    try {
      await editButton(wrapper).trigger('click')
      expect(getAccount).not.toHaveBeenCalled()
      request.resolve({ ...account, load_factor: 8 })
      await queued
      await flushPromises()
      expect(await editDetail(wrapper)).toBe('3:8')
      expect(updateAccount).not.toHaveBeenCalled()
    } finally {
      request.resolve(account)
      await queued
      wrapper.unmount()
    }
  })
})
