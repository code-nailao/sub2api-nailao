import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import AccountsView from '../AccountsView.vue'
import type { Account } from '@/types'

const { listAccounts, updateAccount, showError } = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  updateAccount: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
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
      <template v-if="columns.some(column => column.key === 'load_factor')">
        <slot v-for="row in data" :key="row.id" name="cell-load_factor" :row="row" />
      </template>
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
        EditAccountModal: true,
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

describe('admin AccountsView scheduling column preferences', () => {
  beforeEach(() => {
    localStorage.clear()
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
    const account = { id: 7, name: 'Example', platform: 'openai', type: 'apikey',
      status: 'active', schedulable: true, concurrency: 8, load_factor: 4, priority: 3,
      group_ids: [], extra: {} } as Account
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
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
})
