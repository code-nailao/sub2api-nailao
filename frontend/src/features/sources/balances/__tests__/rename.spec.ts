import { realUiControls } from '@/__tests__/uiPrimitives'
import { enableAutoUnmount, flushPromises, RouterLinkStub, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import Pagination from '@/components/common/Pagination.vue'
import common from '@/i18n/locales/en/common'
import sourcesBalance from '@/i18n/locales/en/sourcesBalance'
import messages from '@/i18n/locales/en/upstreamBalances'
import type { AdminGroup } from '@/types'
import AccountBalanceCell from '../AccountBalanceCell.vue'
import UpstreamBalancesView from '../UpstreamBalancesView.vue'
import WalletManagementDrawer from '../WalletManagementDrawer.vue'
import { walletChannelMetricsAPI } from '../channelMetrics'
import { balanceOverviewAPI, type WalletOverview, type WalletOverviewMember, type WalletOverviewRow } from '../overview'

enableAutoUnmount(afterEach)

function channel(id: number, name: string, fields: Partial<WalletOverviewMember> = {}): WalletOverviewMember {
  return {
    account_id: id, name, status: 'active', platform: 'openai', type: 'apikey',
    representative: false, schedulable: true, scheduling_enabled: true, ...fields
  }
}

beforeEach(() => {
  vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValue({
    generated_at: '2026-01-01T00:00:00Z', window_start: '2026-01-01T00:00:00Z',
    window_end: '2026-01-01T00:00:00Z', timezone: 'UTC', channels: []
  })
})
afterEach(() => vi.restoreAllMocks())

function fixture(): WalletOverview {
  const rows = ['first', 'second'].map<WalletOverviewRow>((key, index) => ({
    key, name: key, kind: 'account', ip_only: false, members: [channel(index + 1, `Channel ${index + 1}`)], balance: null,
    cost_1h: 0, cost_6h: 0, cost_24h: 0, cost_72h: 0, requests_24h: 0,
    rate_source: 'none', below_threshold: false, needs_attention: false
  }))
  return {
    generated_at: '2026-01-01T00:00:00Z', refresh_every_seconds: 300, window_hours: 24,
    summary: { total: 2, unknown: 2, wallet: 0, candidate: 0, urgent: 0, attention: 0 }, rows
  }
}

function mountOverview(renderTable = false) {
  return shallowMount(UpstreamBalancesView, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, ...sourcesBalance, ...messages } }, missingWarn: false })],
      renderStubDefaultSlot: true,
      stubs: {
        ...realUiControls,
        RouterLink: RouterLinkStub,
        BaseDialog: { props: ['show', 'title'], template: '<section v-if="show" role="dialog" :aria-label="title"><slot /><slot name="footer" /></section>' },
        DataTable: renderTable ? false : { props: ['data'], template: '<div><slot v-for="row in data" name="cell-name" :row="row" /></div>' },
        AccountBalanceCell: renderTable ? false : true,
        Pagination: renderTable ? false : true,
        SearchInput: renderTable ? false : true,
        Select: renderTable ? false : true,
        WalletGroupLabel: renderTable ? false : true,
        Teleport: true
      }
    }
  })
}

const dialog = '[role="dialog"][aria-label="Rename display label"]'
const renameButton = 'button[aria-label="Rename display label"]'

function pending<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

describe('overview rename dialog', () => {
  beforeEach(() => {
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
  })
  it('uses names only as site links and keeps unavailable sites as plain text', async () => {
    const data = fixture()
    data.rows[0].query_url = 'https://wallet.example'
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const view = mountOverview()
    await flushPromises()
    const link = view.get('a[href="https://wallet.example/"]')
    expect(link.text()).toBe('first')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toContain('noopener')
    expect(view.findAll('button').some(button => button.text() === 'second')).toBe(false)
    const name = view.get('span[title="second · No site available; click the balance to configure its source"]')
    expect(name.text()).toBe('second')
    expect(view.findAll(renameButton)).toHaveLength(2)
  })

  it('applies the saved name without waiting for statistics or accepting stale polling results', async () => {
    const save = pending<void>()
    const background = pending<WalletOverview>()
    const overview = vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValueOnce(fixture()).mockReturnValueOnce(background.promise)
    const rename = vi.spyOn(balanceOverviewAPI, 'rename').mockReturnValue(save.promise)
    const view = mountOverview()
    await flushPromises()
    await view.findAll('button').find(button => button.text() === 'Refresh')!.trigger('click')
    await view.findAll(renameButton)[0].trigger('click')
    await view.get(`${dialog} input`).setValue('  Renamed  ')
    await view.get(`${dialog} .btn-primary`).trigger('click')
    expect(rename).toHaveBeenCalledOnce()
    expect(rename).toHaveBeenCalledWith('first', 'Renamed')
    expect(view.get(`${dialog} [role="status"]`).text()).toBe('Saving...')

    save.resolve(undefined)
    await flushPromises()
    expect(view.find(dialog).exists()).toBe(false)
    expect(view.text()).toContain('Renamed')
    expect(overview).toHaveBeenCalledTimes(2)
    expect(overview.mock.calls[1][0]?.aborted).toBe(false)

    const refreshed = fixture()
    refreshed.rows[1].name = 'Refreshed second row'
    background.resolve(refreshed)
    await flushPromises()
    expect(view.text()).toContain('Renamed')
    expect(view.text()).toContain('Refreshed second row')
    await view.findAll(renameButton)[1].trigger('click')
    expect(view.get(`${dialog} .btn-primary`).attributes('disabled')).toBeUndefined()
  })

  it('allows closing a pending save without leaking its failure into a newly opened dialog', async () => {
    const save = pending<void>()
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(fixture())
    vi.spyOn(balanceOverviewAPI, 'rename').mockReturnValue(save.promise)
    const view = mountOverview()
    await flushPromises()
    await view.findAll(renameButton)[0].trigger('click')
    await view.get(`${dialog} input`).setValue('First rename')
    await view.get(`${dialog} .btn-primary`).trigger('click')
    expect(view.get(`${dialog} .btn-secondary`).text()).toBe('Close')
    await view.get(`${dialog} .btn-secondary`).trigger('click')
    expect(view.find(dialog).exists()).toBe(false)

    await view.findAll(renameButton)[1].trigger('click')
    await view.get(`${dialog} input`).setValue('Another draft')
    save.reject(new Error('request failed'))
    await flushPromises()
    expect(view.find(`${dialog} [role="alert"]`).exists()).toBe(false)
    expect((view.get(`${dialog} input`).element as HTMLInputElement).value).toBe('Another draft')
    expect(view.get(`${dialog} .btn-primary`).attributes('disabled')).toBeUndefined()
  })

  it('keeps the name and reports a failed save while the same dialog is open', async () => {
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(fixture())
    vi.spyOn(balanceOverviewAPI, 'rename').mockRejectedValue(new Error('request failed'))
    const view = mountOverview()
    await flushPromises()
    await view.findAll(renameButton)[0].trigger('click')
    await view.get(`${dialog} input`).setValue('Retry name')
    await view.get(`${dialog} .btn-primary`).trigger('click')
    await flushPromises()
    expect(view.get(`${dialog} [role="alert"]`).text()).toContain('Rename failed.')
    expect((view.get(`${dialog} input`).element as HTMLInputElement).value).toBe('Retry name')
    expect(view.get(`${dialog} .btn-primary`).attributes('disabled')).toBeUndefined()
  })
})


describe('overview channel table', () => {
  beforeEach(() => {
    vi.stubGlobal('matchMedia', vi.fn().mockImplementation((query: string) => ({
      matches: true, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn()
    })))
  })

  afterEach(() => {
    localStorage.removeItem('sources.walletOverview.viewMode')
    localStorage.removeItem('table-page-size')
    localStorage.removeItem('sources.walletOverview.filters')
    localStorage.removeItem('sources.walletOverview.rateHours')
    vi.unstubAllGlobals()
  })

  it.each([
    ['wallet', 'SAME_IP', false],
    ['candidate', 'SAME_IP', true],
    ['candidate', 'OTHER_IP', false]
  ] as const)('checks the full membership before showing legacy IP hints for %s with %s', async (kind, host, expected) => {
    const data = fixture()
    data.rows = [{
      ...data.rows[0], kind, ip_only: true, reasons: ['ip_linked_unverified'],
      members: [
        channel(1, 'Visible', { base_host: 'SAME_IP' }),
        channel(2, 'Hidden', { base_host: host, scheduling_enabled: false, schedulable: false })
      ]
    }]
    localStorage.setItem('sources.walletOverview.filters', JSON.stringify({ include: 0, exclude: [], status: 'enabled' }))
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const view = mountOverview(true)
    await flushPromises()
    const row = view.get('tbody tr[data-row-id]').text()
    expect(row).toContain('Showing 1/2 channels')
    expect(row.includes('IP-linked')).toBe(expected)
    expect(row.includes('Linked by IP, not verified')).toBe(expected)
  })

  it('keeps the fixed sampling window on failure and saves auto only after a successful retry', async () => {
    const data = fixture()
    data.rate_hours = 72
    data.rows[0].balance = { status: 'ok', remaining: '10', unit: 'USD', source: 'portal', stale: false, checked_at: data.generated_at }
    data.rows[0].rate_diagnostic = {
      reason: 'insufficient_coverage', window_hours: 72, sample_count: 20, required_samples: 8,
      sample_hours: 3.2, required_hours: 6, auto_window_hours: 1
    }
    const key = 'sources.walletOverview.rateHours'
    const shortcut = '[data-testid="wallet-rate-auto"]'
    const selector = 'button[aria-label="Consumption window"]'
    localStorage.setItem(key, '72')
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    const retry = pending<WalletOverview>()
    const overview = vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValueOnce(data)
      .mockRejectedValueOnce(new Error('unavailable')).mockReturnValueOnce(retry.promise)
    const view = mountOverview(true)
    await flushPromises()
    const row = view.get('tbody tr[data-row-id]')
    const diagnostic = row.get('[data-testid="wallet-rate-diagnostic"]').text()
    expect(diagnostic).toContain('Not enough coverage')
    expect(diagnostic).toContain('3.2h / 6h')
    expect(row.text()).toContain('Enough data for a 1h window')
    expect(overview.mock.calls.map(([, hours]) => hours)).toEqual([72])

    await row.get(shortcut).trigger('click')
    await flushPromises()
    expect(view.text()).toContain('Failed to load')
    expect(view.get(selector).text()).toContain('72h')
    expect(view.text()).toContain(diagnostic)
    expect(localStorage.getItem(key)).toBe('72')
    await view.get(shortcut).trigger('click')
    expect(localStorage.getItem(key)).toBe('72')
    retry.resolve({ ...fixture(), rate_hours: 0 })
    await flushPromises()
    expect(overview.mock.calls.map(([, hours]) => hours)).toEqual([72, 0, 0])
    expect(view.get(selector).text()).toContain('Window: auto')
    expect(localStorage.getItem(key)).toBe('0')
    expect(view.find(shortcut).exists()).toBe(false)
  })

  it('distinguishes interrupted sampling, unavailable history and stale balances', async () => {
    const data = fixture()
    const balance = { status: 'ok', remaining: '10', unit: 'USD', source: 'portal' as const, stale: false, checked_at: data.generated_at }
    const diagnostic = {
      reason: 'insufficient_samples', window_hours: 1, sample_count: 4, required_samples: 8,
      sample_hours: 0.74999, required_hours: 0.75, break_reason: 'gap'
    }
    data.rows = [
      { ...data.rows[0], balance, rate_diagnostic: diagnostic },
      { ...data.rows[1], balance, rate_diagnostic: { ...diagnostic, reason: 'history_unavailable', break_reason: undefined } },
      { ...data.rows[0], key: 'stale', balance: { ...balance, stale: true }, rate_diagnostic: diagnostic }
    ]
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const view = mountOverview(true)
    await flushPromises()
    const diagnostics = view.findAll('[data-testid="wallet-rate-diagnostic"]')
    expect(diagnostics).toHaveLength(2)
    expect(diagnostics[0].text()).toContain('0.74h / 0.75h')
    expect(diagnostics[0].text()).toContain('4 / 8 valid samples')
    expect(diagnostics[0].text()).toContain('Gap in sampling')
    expect(diagnostics[1].text()).toBe('Sample history unavailable')
    expect(view.find('[data-testid="wallet-rate-auto"]').exists()).toBe(false)
  })

  it('discards late sampling responses after the window changes again', async () => {
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    const late = pending<WalletOverview>()
    const overview = vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValueOnce(fixture())
      .mockReturnValueOnce(late.promise).mockResolvedValueOnce({ ...fixture(), rate_hours: 6 })
    const view = mountOverview(true)
    await flushPromises()
    for (const hours of [72, 6]) {
      await view.get('button[aria-label="Consumption window"]').trigger('click')
      await view.findAll('[role="option"]').find(option => option.text() === `Window: ${hours}h`)!.trigger('click')
      await flushPromises()
    }
    expect(overview.mock.calls[1][0]?.aborted).toBe(true)
    late.resolve({ ...fixture(), rate_hours: 72, rows: [] })
    await flushPromises()
    expect(view.get('tbody').text()).toContain('Channel 1')
    expect(view.get('button[aria-label="Consumption window"]').text()).toContain('Window: 6h')
    expect(localStorage.getItem('sources.walletOverview.rateHours')).toBe('6')
  })

  it('reports timeout and legacy failures while keeping previously read usage visible', async () => {
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    const data = fixture()
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const window = { generated_at: data.generated_at, window_start: data.generated_at, window_end: data.generated_at, timezone: 'UTC' }
    const channel = { concurrency: 10, current_concurrency: 2 }
    const unavailable = { ...channel, account_id: 2, usage: null, usage_error: true }
    vi.mocked(walletChannelMetricsAPI.list).mockResolvedValueOnce({ ...window, channels: [
      { ...channel, account_id: 1, usage: { requests: 0, tokens: 0, cost: 0, user_cost: 0 } }, unavailable
    ] }).mockResolvedValueOnce({ ...window, window_end: '2026-01-01T01:02:03Z', channels: [
      { ...unavailable, account_id: 1, usage_error_reason: 'timeout' },
      { ...channel, account_id: 2, usage: { requests: 1, tokens: 0, cost: 0, user_cost: 0 } }
    ] })
    const view = mountOverview(true)
    await flushPromises()
    const rows = view.findAll('tbody tr[data-row-id]')
    expect(rows[0].find('account-usage-stats-badges-stub').exists()).toBe(true)
    expect(rows[1].text()).toContain('Today’s usage is unavailable.')
    await view.findAll('button').find(button => button.text() === 'Refresh')!.trigger('click')
    await flushPromises()
    expect(rows[0].find('account-usage-stats-badges-stub').exists()).toBe(true)
    const tooltip = (index: number) => rows[index].get('account-usage-stats-badges-stub').element.parentElement!.title
    const time = new Intl.DateTimeFormat(undefined, { timeStyle: 'medium', timeZone: 'UTC' })
    const first = time.format(new Date(window.window_end))
    expect(tooltip(0)).toContain(first)
    expect(tooltip(1)).toContain(time.format(new Date('2026-01-01T01:02:03Z')))
    expect(view.get('thead').findAll('span').some(node => node.attributes('title') === messages.upstreamBalances.usageWindowHint)).toBe(true)
    expect(rows[0].text()).toContain(`Last known at ${first} · Today’s usage query timed out.`)
  })

  it('shows the native page size selector even when all wallets fit on one page', async () => {
    vi.stubGlobal('__APP_CONFIG__', { table_default_page_size: 50, table_page_size_options: [10, 50] })
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(fixture())
    const view = mountOverview(true)
    await flushPromises()

    expect(view.getComponent(Pagination).props()).toMatchObject({ page: 1, total: 2, pageSize: 50 })
    expect(view.get('.page-size-select button').text()).toBe('50')
  })

  it('uses the system default, keeps a wallet together, and reloads the first page after a size change', async () => {
    vi.stubGlobal('__APP_CONFIG__', { table_default_page_size: 10, table_page_size_options: [5, 10, 20] })
    localStorage.setItem('table-page-size', '20')
    localStorage.setItem('sources.walletOverview.filters', JSON.stringify({ include: 0, exclude: [], status: 'enabled' }))
    const data = fixture()
    data.rows = Array.from({ length: 12 }, (_, index) => ({
      ...data.rows[0], key: `wallet-${index}`, name: `Wallet ${index + 1}`,
      members: [channel(index + 1, `Channel ${index + 1}`)]
    }))
    data.rows[9].kind = 'wallet'
    data.rows[9].members.push(channel(13, 'Shared channel'), channel(14, 'Filtered channel', { scheduling_enabled: false, schedulable: false }))
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    const overview = vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValue({
      generated_at: data.generated_at, window_start: data.generated_at, window_end: data.generated_at,
      timezone: 'UTC', channels: []
    })
    const view = mountOverview(true)
    await flushPromises()

    const rows = view.findAll('tbody tr[data-row-id]')
    expect(rows).toHaveLength(11)
    const pagination = view.getComponent(Pagination)
    expect(pagination.props()).toMatchObject({ page: 1, pageSize: 10, total: 12 })
    expect(rows[9].text()).toContain('Channel 10')
    expect(rows[10].text()).toContain('Shared channel')
    expect(rows[10].find(renameButton).exists()).toBe(false)
    expect(rows[9].find('td[rowspan="2"] [data-testid="account-balance-cell"]').exists()).toBe(true)
    expect(rows[10].find('[data-testid="account-balance-cell"]').exists()).toBe(false)
    expect(list.mock.calls[0]?.slice(0, 2)).toEqual([[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 13], true])

    await view.get('nav[aria-label="Pagination"] button:last-child').trigger('click')
    await flushPromises()
    expect(pagination.props('page')).toBe(2)
    expect(view.findAll('tbody tr[data-row-id]')).toHaveLength(2)
    expect(view.get('tbody tr[data-row-id]').text()).toContain('Channel 11')
    expect(list.mock.calls.at(-1)?.slice(0, 2)).toEqual([[11, 12], true])

    await view.get('.page-size-select button').trigger('click')
    const options = view.findAll('[role="option"]')
    expect(options.map(option => option.text())).toEqual(['5', '10', '20'])
    await options[0].trigger('click')
    await flushPromises()
    expect(pagination.props()).toMatchObject({ page: 1, pageSize: 5, total: 12 })
    expect(view.findAll('tbody tr[data-row-id]')).toHaveLength(5)
    expect(view.get('tbody tr[data-row-id]').text()).toContain('Channel 1')
    expect(list.mock.calls.map(([ids]) => ids)).toEqual([[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 13], [11, 12], [1, 2, 3, 4, 5]])
    expect(overview).toHaveBeenCalledOnce()
    expect(localStorage.getItem('table-page-size')).toBe('5')
  })

  it.each(['wallet', 'group'])('only shows callable channels for enabled filter in %s view while preserving the hidden query channel', async (mode) => {
    localStorage.setItem('sources.walletOverview.viewMode', mode)
    vi.spyOn(adminAPI.groups, 'getCapacitySummary').mockResolvedValue([])
    vi.spyOn(adminAPI.groups, 'getUsageSummary').mockResolvedValue([])
    const data = fixture()
    data.rows = [{
      ...data.rows[0], kind: 'wallet', name: 'Shared wallet',
      balance: { remaining: '10', unit: 'USD', status: 'ready', checked_at: data.generated_at, stale: false, source: 'automatic' },
      members: [
        channel(1, 'Query channel', { representative: true, scheduling_enabled: false, schedulable: false }),
        channel(2, 'Callable channel'),
        channel(3, 'Cooling channel', { schedulable: false })
      ]
    }]
    localStorage.setItem('sources.walletOverview.filters', JSON.stringify({ include: 0, exclude: [], status: 'enabled' }))
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const list = vi.mocked(walletChannelMetricsAPI.list)
    const view = mountOverview(true)
    await flushPromises()

    expect(view.findAll('tbody tr[data-row-id]')).toHaveLength(1)
    if (mode === 'wallet') expect(view.get('tbody').text()).toContain('Showing 1/3 channels')
    expect(view.get('tbody').text()).not.toContain('Query channel')
    expect(view.get('tbody').text()).not.toContain('Cooling channel')
    const cell = view.getComponent(AccountBalanceCell)
    expect(cell.props('summary')).toMatchObject({ account_id: 1, shared_count: 3, balance: { remaining: '10' } })
    expect(cell.element.closest('td')?.getAttribute('rowspan') ?? '1').toBe('1')
    expect(list.mock.calls.map(([ids]) => ids)).toEqual([[2]])
    await cell.get('button').trigger('click')
    expect(view.getComponent(WalletManagementDrawer).props()).toMatchObject({ account: { id: 1 }, initialTab: 'query' })

    for (const [label, names, ids] of [
      ['Calling disabled', ['Query channel'], [1]],
      ['Schedulable', ['Callable channel'], [2]],
      ['Not schedulable', ['Query channel', 'Cooling channel'], [1, 3]]
    ] as const) {
      await view.get('button[aria-label="Any status"]').trigger('click')
      await view.findAll('[role="option"]').find(option => option.text() === label)!.trigger('click')
      await flushPromises()
      expect(view.findAll('tbody tr[data-row-id] a').map(link => link.text())).toEqual(names)
      expect(list.mock.lastCall?.[0]).toEqual(ids)
    }
  })

  it('requires inclusion and status on the same channel and keeps all original merge candidates', async () => {
    const data = fixture()
    data.rows = [{
      ...data.rows[0], kind: 'candidate', name: 'Shared site',
      members: [channel(1, 'First channel', { group_ids: [1], scheduling_enabled: false, schedulable: false }),
        channel(2, 'Second channel', { group_ids: [2] })]
    }]
    localStorage.setItem('sources.walletOverview.filters', JSON.stringify({ include: 1, exclude: [], status: 'enabled' }))
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([
      { id: 1, name: 'First group', sort_order: 1 }, { id: 2, name: 'Second group', sort_order: 2 }
    ] as AdminGroup[])
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const list = vi.mocked(walletChannelMetricsAPI.list)
    const view = mountOverview(true)
    await flushPromises()
    expect(view.findAll('tbody tr[data-row-id]')).toHaveLength(0)
    expect(view.findComponent(Pagination).exists()).toBe(false)
    expect(list).not.toHaveBeenCalled()

    await view.get('button[aria-label="Include group"]').trigger('click')
    await view.findAll('[role="option"]').find(option => option.text() === 'Second group')!.trigger('click')
    await flushPromises()
    expect(view.findAll('tbody tr[data-row-id] a').map(link => link.text())).toEqual(['Second channel'])
    expect(view.get('tbody').text()).toContain('Second group')
    expect(list.mock.lastCall?.[0]).toEqual([2])
    await view.findAll('tbody button').find(button => button.text() === 'Merge')!.trigger('click')
    expect(view.getComponent(WalletManagementDrawer).props()).toMatchObject({ account: { id: 1 }, initialTab: 'members', initialMemberIds: [1, 2] })
  })
})

describe('overview lifecycle', () => {
  it('does not restart polling when initial groups finish after leaving the page', async () => {
    vi.useFakeTimers()
    const groups = pending<[]>()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockReturnValue(groups.promise)
    const overview = vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(fixture())
    const view = mountOverview()
    try {
      await flushPromises()
      view.unmount()
      groups.resolve([])
      await flushPromises()
      await vi.advanceTimersByTimeAsync(300_000)
      expect(overview).toHaveBeenCalledTimes(1)
      expect(vi.getTimerCount()).toBe(0)
    } finally {
      vi.clearAllTimers()
      vi.useRealTimers()
      vi.restoreAllMocks()
    }
  })
})
