import { enableAutoUnmount, flushPromises, RouterLinkStub, shallowMount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import DataTable from '@/components/common/DataTable.vue'
import Select from '@/components/common/Select.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import messages from '@/i18n/locales/en/upstreamBalances'
import type { AdminGroup } from '@/types'
import UpstreamBalancesView from '../UpstreamBalancesView.vue'
import { walletChannelMetricsAPI } from '../channelMetrics'
import {
  balanceOverviewAPI,
  coveragePercent,
  hasFreshWalletBalance,
  hoursText,
  matchesOverviewGroups,
  normalizeExcludedGroups,
  overviewBalanceSummary,
  overviewSiteURL,
  normalizeTargetHours,
  primaryGroup,
  rateText,
  rowEnabled,
  rowGroupIDs,
  rowSchedulable,
  severityOf,
  shortfallFor,
  sortRowsByGroup,
  walletNoObservedDebit,
  walletRateUnit,
  walletRateUnitMismatch,
  type WalletOverviewBalance,
  type WalletOverviewMember,
  type WalletOverviewRow
} from '../overview'

enableAutoUnmount(afterEach)

function group(id: number, sortOrder: number, status: 'active' | 'inactive' = 'active'): AdminGroup {
  return { id, name: `G${id}`, sort_order: sortOrder, status } as AdminGroup
}

function member(accountID: number, fields: Partial<WalletOverviewMember> = {}): WalletOverviewMember {
  return {
    account_id: accountID,
    name: `account-${accountID}`,
    status: 'active',
    platform: 'anthropic',
    type: 'oauth',
    representative: false,
    schedulable: true,
    ...fields
  }
}

function row(key: string, fields: Partial<WalletOverviewRow> = {}): WalletOverviewRow {
  return {
    key,
    name: key,
    kind: 'account',
    ip_only: false,
    members: [member(1)],
    balance: { remaining: '10', unit: 'CNY', status: 'ok', stale: false, source: 'automatic' },
    cost_1h: 0,
    cost_6h: 0,
    cost_24h: 0,
    cost_72h: 0,
    requests_24h: 0,
    rate_source: 'none',
    below_threshold: false,
    needs_attention: false,
    ...fields
  }
}

describe('overview group helpers', () => {
  it('unions row and member groups, drops invalid ids and sorts the result', () => {
    const value = row('a', {
      group_ids: [7, 0],
      members: [member(1, { group_ids: [3, 7] }), member(2, { group_ids: [-4, 9] })]
    })
    expect(rowGroupIDs(value)).toEqual([3, 7, 9])
  })

  it('picks the group with the earliest sort order, then the smaller id', () => {
    const byID = new Map<number, AdminGroup>([
      [1, group(1, 30)],
      [2, group(2, 10)],
      [3, group(3, 10)]
    ])
    expect(primaryGroup(row('a', { group_ids: [1, 3, 2] }), byID)?.id).toBe(2)
    expect(primaryGroup(row('b', { group_ids: [1] }), byID)?.id).toBe(1)
    expect(primaryGroup(row('c'), byID)).toBeNull()
    expect(primaryGroup(row('d', { group_ids: [99] }), byID)).toBeNull()
  })

  it('orders rows by group sort order and keeps ungrouped rows last', () => {
    const byID = new Map<number, AdminGroup>([
      [1, group(1, 20)],
      [2, group(2, 10)]
    ])
    const rows = [
      row('ungrouped'),
      row('late', { group_ids: [1] }),
      row('early-b', { group_ids: [2] }),
      row('early-a', { group_ids: [2] })
    ]
    expect(sortRowsByGroup(rows, byID).map((item) => item.key))
      .toEqual(['early-b', 'early-a', 'late', 'ungrouped'])
  })

  it('treats a row as enabled and schedulable when any member is', () => {
    expect(rowEnabled(row('a', { members: [member(1, { status: 'inactive' })] }))).toBe(false)
    expect(rowEnabled(row('b', { members: [member(1, { status: 'inactive' }), member(2)] }))).toBe(true)
    expect(rowSchedulable(row('c', { members: [member(1, { schedulable: false })] }))).toBe(false)
    expect(rowSchedulable(row('d', { members: [member(1, { schedulable: false }), member(2)] }))).toBe(true)
  })
})

const AS_OF = Date.parse('2026-01-01T00:15:00Z')
const freshBalance: WalletOverviewBalance = {
  remaining: '10', unit: 'CNY', checked_at: '2026-01-01T00:10:00Z', status: 'ok', stale: false, source: 'portal'
}

function measuredRow(fields: Partial<WalletOverviewRow> = {}): WalletOverviewRow {
  return row('measured', { balance: freshBalance, rate_source: 'measured', rate_per_hour: 2, rate_unit: 'CNY', hours_remaining: 5, ...fields })
}

describe('overview estimates', () => {
  it('normalizes targets: positive, bounded, deduplicated and sorted', () => {
    expect(normalizeTargetHours([48, 6, 6, 0, -2, 721, 12])).toEqual([6, 12, 48])
    expect(normalizeTargetHours([0.256, 0.5])).toEqual([0.26, 0.5])
    expect(normalizeTargetHours([0.001, 0.01, 0.249, 0.25])).toEqual([0.25])
  })

  it.each(['ready', 'ok', 'low'])('derives runway and shortfall with a fresh %s balance and a measured debit', (status) => {
    const value = measuredRow({ balance: { ...freshBalance, status } })
    expect(hoursText(value, AS_OF)).toBe('5.0')
    expect(shortfallFor(value, 24, AS_OF)).toBe(38)
    expect(shortfallFor(value, 5, AS_OF)).toBe(0)
    expect(coveragePercent(value, 10, AS_OF)).toBe(50)
    expect(coveragePercent(value, 1, AS_OF)).toBe(100)
  })

  it.each(['estimated', 'low_sample'] as const)('keeps the %s cost rate visible without treating even same-unit costs as a wallet debit', (rate_source) => {
    const value = measuredRow({ rate_source, rate_unit: undefined, balance: { ...freshBalance, unit: 'USD' } })
    expect(rateText(value)).toBe('2.00')
    expect(walletRateUnit(value)).toBe('USD')
    expect(walletRateUnitMismatch(value)).toBe(false)
    expect(hoursText(value, AS_OF)).toBeNull()
    expect(coveragePercent(value, 24, AS_OF)).toBe(0)
    expect(shortfallFor(value, 24, AS_OF)).toBeNull()
    expect(severityOf(value, AS_OF)).toBe('healthy')
  })

  it.each<[string, Partial<WalletOverviewRow>]>([
    ['expired flag', { balance: { ...freshBalance, stale: true } }],
    ['query failure', { balance: { ...freshBalance, status: 'error' } }],
    ['query error with retained balance', { balance: { ...freshBalance, error: 'query_failed' } }],
    ['pending query', { balance: { ...freshBalance, status: 'pending' } }],
    ['wallet identity change', { balance: { ...freshBalance, status: 'rebind_required' } }],
    ['missing checked time', { balance: { ...freshBalance, checked_at: undefined } }],
    ['future checked time', { balance: { ...freshBalance, checked_at: '2026-01-01T00:16:00Z' } }],
    ['invalid decimal', { balance: { ...freshBalance, remaining: '0x42' } }],
    ['blank balance', { balance: { ...freshBalance, remaining: '  ' } }],
    ['missing balance unit', { balance: { ...freshBalance, unit: undefined } }],
    ['different rate unit', { rate_unit: 'USD' }],
    ['missing rate unit', { rate_unit: undefined }],
    ['negative debit', { rate_per_hour: -2 }],
    ['invalid debit', { rate_per_hour: Number.NaN }],
    ['missing runway', { hours_remaining: undefined }],
    ['invalid runway', { hours_remaining: Number.POSITIVE_INFINITY }],
    ['unconfirmed shared wallet', { kind: 'candidate' }],
  ])('does not display a forecast for %s', (_name, fields) => {
    const value = measuredRow(fields)
    expect(hoursText(value, AS_OF)).toBeNull()
    expect(coveragePercent(value, 24, AS_OF)).toBe(0)
    expect(shortfallFor(value, 24, AS_OF)).toBeNull()
    expect(severityOf(value, AS_OF)).not.toBe('critical')
  })

  it('stops deriving runway from a retained snapshot when the fresh balance expires', () => {
    const value = measuredRow()
    const boundary = Date.parse(freshBalance.checked_at!) + 15 * 60 * 1000
    expect(hasFreshWalletBalance(value, boundary)).toBe(true)
    expect(hoursText(value, boundary)).toBe('5.0')
    expect(hasFreshWalletBalance(value, boundary + 1)).toBe(false)
    expect(hoursText(value, boundary + 1)).toBeNull()
    expect(shortfallFor(value, 24, boundary + 1)).toBeNull()
    expect(severityOf({ ...value, below_threshold: true }, boundary + 1)).toBe('unknown')
  })

  it('displays a measured zero as no debit observed rather than unlimited runway or coverage', () => {
    const value = measuredRow({ rate_per_hour: 0, hours_remaining: undefined })
    expect(rateText(value)).toBe('0')
    expect(walletNoObservedDebit(value, AS_OF)).toBe(true)
    expect(hoursText(value, AS_OF)).toBeNull()
    expect(coveragePercent(value, 24, AS_OF)).toBe(0)
    expect(shortfallFor(value, 24, AS_OF)).toBeNull()
    expect(severityOf(value, AS_OF)).toBe('healthy')
  })

  it('reports hours with a one-hour floor and days beyond three days', () => {
    expect(hoursText(measuredRow({ hours_remaining: 0.4 }), AS_OF)).toBe('<1')
    expect(hoursText(measuredRow({ hours_remaining: 9.94 }), AS_OF)).toBe('9.9')
    expect(hoursText(measuredRow({ hours_remaining: 90 }), AS_OF)).toBe('3.8d')
  })

  it('keeps a genuine low-balance threshold independent of the runway estimate', () => {
    expect(severityOf(measuredRow(), AS_OF)).toBe('critical')
    expect(severityOf(measuredRow({ below_threshold: true, rate_source: 'estimated', hours_remaining: undefined }), AS_OF)).toBe('critical')
    expect(severityOf(measuredRow({ hours_remaining: 30 }), AS_OF)).toBe('warning')
    expect(severityOf(measuredRow({ hours_remaining: 60 }), AS_OF)).toBe('healthy')
    expect(severityOf(measuredRow({ below_threshold: true, balance: { ...freshBalance, stale: true } }), AS_OF)).toBe('unknown')
  })
})

it('never shows local cost as an upstream rate and labels how much of the window was sampled', async () => {
  vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
  vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue({
    generated_at: new Date(AS_OF).toISOString(), refresh_every_seconds: 300, window_hours: 72,
    summary: { total: 3, wallet: 0, candidate: 0, urgent: 1, attention: 1, unknown: 0 },
    rows: [
      { ...measuredRow(), key: 'reference', rate_source: 'estimated', rate_unit: 'USD', rate_window: '72h', balance: { ...freshBalance, unit: 'USD' }, reasons: ['recharge_within_24h'], needs_attention: true },
      { ...measuredRow(), key: 'zero', rate_per_hour: 0, hours_remaining: undefined, reasons: ['no_consumption'] },
      { ...measuredRow(), key: 'trusted', rate_window: '72h', sample_hours: 9, reasons: ['recharge_within_24h'] },
    ]
  })
  try {
    const view = shallowMount(UpstreamBalancesView, {
      global: {
        plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: messages }, missingWarn: false })],
        renderStubDefaultSlot: true,
        stubs: {
          RouterLink: RouterLinkStub,
          DataTable: {
            props: ['data'],
            template: `<div><section v-for="row in data" :key="row.key" :data-row="row.key">
              <div data-cell="rate"><slot name="cell-rate" :row="row" /></div>
              <div data-cell="hours"><slot name="cell-hours" :row="row" /></div>
              <div data-cell="shortfall"><slot name="cell-shortfall" :row="row" /></div>
            </section></div>`
          }
        }
      }
    })
    await flushPromises()
    const reference = view.get('[data-row="reference"]')
    expect(reference.get('[data-cell="rate"]').text()).toBe('—Awaiting measurements')
    expect(reference.get('[data-cell="hours"]').text()).toBe('Awaiting measurements')
    expect(reference.get('[data-cell="shortfall"]').text()).not.toContain('+')
    expect(reference.get('[data-cell="shortfall"]').text()).not.toContain('Top up within 24 hours')
    const zero = view.get('[data-row="zero"]')
    expect(zero.get('[data-cell="rate"]').text()).toContain('0 CNY/h')
    expect(zero.get('[data-cell="rate"]').text()).toContain('No debit observed')
    expect(zero.get('[data-cell="hours"]').text()).toBe('—')
    expect(zero.get('[data-cell="shortfall"]').text()).not.toContain('✓')
    expect(view.get('[data-row="trusted"] [data-cell="rate"]').text()).toContain('72h · 9h sampled')
    expect(view.get('[data-row="trusted"] [data-cell="shortfall"]').text()).toContain('Top up within 24 hours')
    await view.findAll('button').find(button => button.text().startsWith('Within 24h'))!.trigger('click')
    expect(view.findAll('[data-row]').map(section => section.attributes('data-row'))).toEqual(['trusted'])
  } finally {
    vi.restoreAllMocks()
  }
})

describe('persistent group exclusions', () => {
  it('migrates a single selection and cleans malformed multi-selections', () => {
    expect(normalizeExcludedGroups(3)).toEqual([3])
    expect(normalizeExcludedGroups(0)).toEqual([])
    expect(normalizeExcludedGroups([3, 3, -1, 0, -4, 1.5, '7', null, 9])).toEqual([-1, 3, 9])
    expect(normalizeExcludedGroups({ excluded: [3] })).toEqual([])
  })

  it('excludes every selected group while keeping the rest together', () => {
    const list = [row('pool-a', { group_ids: [1] }), row('pool-b', { group_ids: [2] }), row('external', { group_ids: [3] }), row('ungrouped')]
    expect(list.filter(value => matchesOverviewGroups(value, 0, [1, 2])).map(value => value.key)).toEqual(['external', 'ungrouped'])
    expect(list.filter(value => matchesOverviewGroups(value, 3, [1, 2])).map(value => value.key)).toEqual(['external'])
  })

  it('keeps a shared wallet when any group remains visible', () => {
    const shared = row('shared', { members: [member(1, { group_ids: [1] }), member(2, { group_ids: [3] })] })
    expect(matchesOverviewGroups(shared, 3, [1])).toBe(true)
    expect(matchesOverviewGroups(shared, 3, [2])).toBe(true)
    expect(matchesOverviewGroups(shared, 1, [1])).toBe(false)
  })

  it('keeps multi-group channels and hides them only when all groups are excluded', () => {
    const shared = row('shared', { members: [member(1, { group_ids: [1, 3] })] })
    expect(matchesOverviewGroups(shared, 0, [1])).toBe(true)
    expect(matchesOverviewGroups(shared, 3, [1])).toBe(true)
    expect(matchesOverviewGroups(shared, 0, [1, 3])).toBe(false)
    const groups = new Map([[1, group(1, 1)], [2, group(2, 2)], [3, group(3, 3)]])
    expect(primaryGroup(shared, groups, [1])?.id).toBe(3)
    expect(sortRowsByGroup([shared, row('other', { group_ids: [2] })], groups, [1]).map(r => r.key)).toEqual(['other', 'shared'])
  })

  it('supports ungrouped inclusion and exclusion without affecting grouped wallets', () => {
    expect(matchesOverviewGroups(row('none'), 0, [-1])).toBe(false)
    expect(matchesOverviewGroups(row('none'), -1, [2])).toBe(true)
    expect(matchesOverviewGroups(row('grouped', { group_ids: [2] }), 0, [-1])).toBe(true)
  })
})

describe('overview configuration shortcuts', () => {
  it('adapts the published balance and representative for the native balance cell', () => {
    const value = row('shared', {
      kind: 'wallet',
      members: [member(1), member(2, { representative: true })],
      balance: { remaining: '12.345678', unit: 'USD', status: 'ok', stale: true, source: 'automatic', checked_at: '2026-01-01T00:00:00Z' },
      below_threshold: true
    })
    expect(overviewBalanceSummary(value)).toMatchObject({ account_id: 2, status: 'ready', stale: true, shared_count: 2, balance: { remaining: '12.345678' } })
    expect(overviewBalanceSummary(row('candidate', { kind: 'candidate', members: [member(1), member(2)] })).shared_count).toBe(1)
    expect(overviewBalanceSummary(row('unknown', { balance: null }))).toMatchObject({ status: 'pending', balance: null })
  })

  it('links only to a configured safe query URL and never guesses from API hosts', () => {
    expect(overviewSiteURL(row('configured', { query_url: 'https://wallet.example' }))).toBe('https://wallet.example/')
    expect(overviewSiteURL(row('api-only', { members: [member(1, { base_host: 'api.example' })] }))).toBeNull()
    for (const query_url of ['javascript:alert(1)', 'https://user:secret@wallet.example', 'https://wallet.example?token=secret', '/relative']) {
      expect(overviewSiteURL(row('unsafe', { query_url }))).toBeNull()
    }
  })
})

describe('overview coverage preference', () => {
  const targetsKey = 'sources.walletOverview.targets'
  const coverageKey = 'sources.walletOverview.coverageTarget'
  const coverageButton = 'button[aria-label="Runway coverage target"]'
  const mountOverview = () => shallowMount(UpstreamBalancesView, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: messages }, missingWarn: false })],
      renderStubDefaultSlot: true,
      stubs: {
        BaseDialog: { props: ['show'], template: '<section v-if="show"><slot /></section>' },
        RouterLink: RouterLinkStub,
        Select: false
      }
    }
  })

  afterEach(() => {
    localStorage.removeItem(targetsKey)
    localStorage.removeItem(coverageKey)
    vi.restoreAllMocks()
  })

  it.each([
    { targets: [6, 36], remaining: [6] },
    { targets: [36], remaining: [24] }
  ])('falls back immediately when removing the selected custom target from $targets', async ({ targets, remaining }) => {
    localStorage.setItem(targetsKey, JSON.stringify(targets))
    localStorage.setItem(coverageKey, '36')
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue({
      generated_at: '2026-01-01T00:00:00Z', refresh_every_seconds: 300, window_hours: 24,
      summary: { total: 0, wallet: 0, candidate: 0, urgent: 0, attention: 0, unknown: 0 }, rows: []
    })
    const view = mountOverview()
    await flushPromises()
    expect(view.get(coverageButton).text()).toBe('Target: 36h')
    await view.get(`button[title="${targets.map(hours => `${hours}h`).join(' / ')}"]`).trigger('click')
    await view.get('button[title="Remove 36h target"]').trigger('click')

    expect(view.get(coverageButton).text()).toBe('Target: 24h')
    const coverage = view.findAllComponents(Select).find(select => select.props('ariaLabel') === 'Runway coverage target')
    expect(coverage?.props('options').map(({ value }) => value)).toEqual([6, 12, 24, 48])
    expect(localStorage.getItem(targetsKey)).toBe(JSON.stringify(remaining))
    expect(localStorage.getItem(coverageKey)).toBe('24')
    const refreshed = mountOverview()
    await flushPromises()
    expect(refreshed.get(coverageButton).text()).toBe('Target: 24h')
  })
})


describe('overview group preferences', () => {
  const filtersKey = 'sources.walletOverview.filters'
  const includeButton = 'button[aria-label="Include group"]'

  function mountGroupedOverview(rows: WalletOverviewRow[]) {
    const generated = '2026-01-01T00:00:00Z'
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue({
      generated_at: generated, refresh_every_seconds: 300, window_hours: 24,
      summary: { total: rows.length, wallet: 0, candidate: 0, urgent: 0, attention: 0, unknown: 0 }, rows
    })
    vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValue({
      generated_at: generated, window_start: generated, window_end: generated, timezone: 'UTC', channels: []
    })
    return shallowMount(UpstreamBalancesView, {
      global: {
        plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: messages }, missingWarn: false })],
        renderStubDefaultSlot: true,
        stubs: { RouterLink: RouterLinkStub, Select: false, SearchInput: false }
      }
    })
  }

  afterEach(() => {
    localStorage.removeItem(filtersKey)
    vi.restoreAllMocks()
  })

  it('recovers group names on manual refresh without dropping exclusions after an initial read error', async () => {
    const preferences = { include: 0, exclude: [2], status: 'all' }
    localStorage.setItem(filtersKey, JSON.stringify(preferences))
    const groups = vi.spyOn(adminAPI.groups, 'getAllIncludingInactive')
      .mockRejectedValueOnce(new Error('Group request unavailable'))
      .mockResolvedValue([group(1, 1), group(2, 2)])
    const view = mountGroupedOverview([
      row('visible', { members: [member(1, { group_ids: [1] })] }),
      row('hidden', { members: [member(2, { group_ids: [2] })] })
    ])
    await flushPromises()
    const table = view.getComponent(DataTable)
    expect(table.props('data').map(row => row.key)).toEqual(['visible'])
    expect(JSON.parse(localStorage.getItem(filtersKey)!)).toEqual(preferences)
    expect(view.findAll('button').find(button => button.text().startsWith('Exclude group'))?.attributes('title')).toBe('')
    expect(groups).toHaveBeenCalledTimes(1)

    await view.findAll('button').find(button => button.text() === 'Refresh')!.trigger('click')
    await flushPromises()
    expect(groups).toHaveBeenCalledTimes(2)
    expect(view.findAll('button').find(button => button.text().startsWith('Exclude group'))?.attributes('title')).toBe('G2')
    expect(table.props('data').map(row => row.key)).toEqual(['visible'])
    expect(JSON.parse(localStorage.getItem(filtersKey)!)).toEqual(preferences)
  })

  it('places a multi-group wallet under a remaining group without duplicating its balance', async () => {
    localStorage.setItem(filtersKey, JSON.stringify({ include: 0, exclude: [1], status: 'all' }))
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([group(1, 1), group(2, 2), group(3, 3)])
    const view = mountGroupedOverview([
      row('shared', { kind: 'wallet', members: [member(1, { group_ids: [1, 3] }), member(2, { group_ids: [3] })] }),
      row('other', { members: [member(3, { group_ids: [2] })] }),
      row('hidden', { members: [member(4, { group_ids: [1] })] })
    ])
    await flushPromises()
    const table = view.getComponent(DataTable)
    const data = table.props('data')
    expect(data.map(r => r.key)).toEqual(['other', 'shared', 'shared'])
    expect(data.map(r => r.group_label)).toEqual(['G2', 'G3', 'G3'])
    expect(data.map(r => r.group_first)).toEqual([true, true, false])
    const balance = { key: 'balance' }
    expect(data.map(r => table.props('cellRowspan')(r, balance))).toEqual([1, 2, 0])
  })

  it.each([[2, 'G2'], [-1, 'Ungrouped']])('labels saved inclusion %s when its group has no wallets', async (include, label) => {
    const preferences = { include, exclude: [], status: 'all' }
    localStorage.setItem(filtersKey, JSON.stringify(preferences))
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([group(1, 1), group(2, 2)])
    const view = mountGroupedOverview([row('elsewhere', { members: [member(1, { group_ids: [1] })] })])
    await flushPromises()

    expect(view.getComponent(DataTable).props('data')).toHaveLength(0)
    expect(view.get(includeButton).text()).toBe(label)
    expect(JSON.parse(localStorage.getItem(filtersKey)!)).toEqual(preferences)
  })

  it('debounces filtering and ignores pending search text after clearing filters', async () => {
    vi.useFakeTimers()
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    const view = mountGroupedOverview([row('alpha'), row('bravo')])
    try {
      await flushPromises()
      const table = view.getComponent(DataTable)
      const input = view.getComponent(SearchInput).get('input')
      await input.setValue('alpha')
      expect(table.props('data')).toHaveLength(2)
      await vi.advanceTimersByTimeAsync(299)
      expect(table.props('data')).toHaveLength(2)
      await vi.advanceTimersByTimeAsync(1)
      expect(table.props('data').map(row => row.key)).toEqual(['alpha'])
      await input.setValue('bravo')
      await view.findAll('button').find(button => button.text() === messages.upstreamBalances.resetFilters)!.trigger('click')
      await vi.advanceTimersByTimeAsync(300)
      expect(input.element.value).toBe('')
      expect(table.props('data')).toHaveLength(2)
    } finally {
      view.unmount()
      vi.useRealTimers()
    }
  })

  it('sorts balances within currency groups instead of comparing unrelated units', async () => {
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    const view = mountGroupedOverview([
      row('usd-high', { balance: { ...freshBalance, remaining: '20', unit: 'USD' } }),
      row('cny-low', { balance: { ...freshBalance, remaining: '2', unit: 'CNY' } }),
      row('usd-low', { balance: { ...freshBalance, remaining: '1', unit: 'USD' } }),
      row('cny-high', { balance: { ...freshBalance, remaining: '10', unit: 'CNY' } })
    ])
    await flushPromises()
    const table = view.getComponent(DataTable)
    table.vm.$emit('sort', 'balance', 'desc')
    await flushPromises()
    expect(table.props('data').map(row => row.key)).toEqual(['cny-high', 'cny-low', 'usd-high', 'usd-low'])
  })

})
