import { describe, expect, it } from 'vitest'
import type { AdminGroup } from '@/types'
import {
  coveragePercent,
  hoursText,
  matchesOverviewGroups,
  normalizeExcludedGroups,
  overviewBalanceSummary,
  overviewSiteURL,
  normalizeTargetHours,
  primaryGroup,
  rowEnabled,
  rowGroupIDs,
  rowSchedulable,
  severityOf,
  shortfallFor,
  sortRowsByGroup,
  walletRateUnit,
  walletRateUnitMismatch,
  type WalletOverviewMember,
  type WalletOverviewRow
} from '../overview'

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

describe('overview estimates', () => {
  it('normalizes targets: positive, bounded, deduplicated and sorted', () => {
    expect(normalizeTargetHours([48, 6, 6, 0, -2, 721, 12])).toEqual([6, 12, 48])
    expect(normalizeTargetHours([0.256, 0.5])).toEqual([0.26, 0.5])
  })

  it('computes the amount still missing for a target', () => {
    const value = row('a', { balance: { remaining: '10', unit: 'CNY', status: 'ok', stale: false, source: 'portal' }, rate_per_hour: 2, rate_unit: 'CNY', rate_source: 'measured' })
    expect(shortfallFor(value, 24)).toBe(38)
    expect(shortfallFor(value, 5)).toBe(0)
    expect(shortfallFor(row('b'), 24)).toBeNull()
    expect(shortfallFor(row('c', { rate_per_hour: 0 }), 24)).toBeNull()
    expect(shortfallFor(row('d', { rate_per_hour: 2, balance: null }), 24)).toBeNull()
  })

  it('keeps USD usage estimates visible without comparing them to CNY balances', () => {
    const value = row('currency', { rate_per_hour: 2, rate_source: 'estimated', rate_unit: 'USD', hours_remaining: 5 })
    expect(walletRateUnit(value)).toBe('USD')
    expect(walletRateUnitMismatch(value)).toBe(true)
    expect(hoursText(value)).toBeNull()
    expect(coveragePercent(value, 24)).toBe(0)
    expect(shortfallFor(value, 24)).toBeNull()
    expect(shortfallFor({ ...value, rate_unit: undefined }, 24)).toBeNull()
    expect(shortfallFor({ ...value, balance: { ...value.balance!, unit: 'USD' } }, 24)).toBe(38)
    expect(shortfallFor({ ...value, balance: { ...value.balance!, unit: undefined } }, 24)).toBeNull()
  })

  it('reports hours with a one-hour floor and days beyond three days', () => {
    expect(hoursText(row('a'))).toBeNull()
    expect(hoursText(row('b', { hours_remaining: 0.4 }))).toBe('<1')
    expect(hoursText(row('c', { hours_remaining: 9.94 }))).toBe('9.9')
    expect(hoursText(row('d', { hours_remaining: 90 }))).toBe('3.8d')
  })

  it('grades a row by the most urgent fact first', () => {
    expect(severityOf(row('a', { hours_remaining: 6 }))).toBe('critical')
    expect(severityOf(row('b', { below_threshold: true, hours_remaining: 40 }))).toBe('critical')
    expect(severityOf(row('c', { balance: { status: 'error', stale: false, source: 'none' } }))).toBe('unknown')
    expect(severityOf(row('d', { hours_remaining: 30 }))).toBe('warning')
    expect(severityOf(row('e', { hours_remaining: 60 }))).toBe('healthy')
  })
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

  it('excludes an entire shared wallet on any member match and gives exclusion priority', () => {
    const shared = row('shared', { members: [member(1, { group_ids: [1] }), member(2, { group_ids: [3] })] })
    expect(matchesOverviewGroups(shared, 3, [1])).toBe(false)
    expect(matchesOverviewGroups(shared, 3, [2])).toBe(true)
    expect(matchesOverviewGroups(shared, 1, [1])).toBe(false)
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
    expect(overviewBalanceSummary(value)).toMatchObject({ account_id: 2, status: 'low', stale: true, shared_count: 2, balance: { remaining: '12.345678' } })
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
