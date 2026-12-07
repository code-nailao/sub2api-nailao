import { describe, expect, it } from 'vitest'
import { shortfallFor, type WalletOverviewRow } from '../overview'

const checkedAt = '2026-01-01T00:00:00Z'
const now = Date.parse(checkedAt)

function measuredWallet(remaining: string, rate: number, hours: number, exactRate?: string): WalletOverviewRow {
  const row = {
    key: 'fixture', name: 'Fixture', kind: 'account' as const, ip_only: false, members: [],
    balance: { status: 'ready', source: 'automatic' as const, stale: false, remaining, unit: 'USD', checked_at: checkedAt },
    cost_1h: 0, cost_6h: 0, cost_24h: 0, cost_72h: 0, requests_24h: 0,
    rate_per_hour: rate, rate_per_hour_fraction: exactRate, rate_unit: 'USD', rate_source: 'measured' as const,
    hours_remaining: hours, below_threshold: false, needs_attention: false,
  }
  return row
}

describe('wallet shortfall precision', () => {
  it('does not invent a gap at the exact target with an older response', () => {
    expect(shortfallFor(measuredWallet('2.4', 0.1, 24), 24, now)).toBe(0)
  })

  it('uses the measured fraction when the rounded rate would create a gap', () => {
    expect(shortfallFor(measuredWallet('15', 15 / 29, 29, '15/29'), 29, now)).toBe(0)
  })

  it('compares a custom fractional target exactly', () => {
    expect(shortfallFor(measuredWallet('0.13', 0.1, 1.3, '1/10'), 1.3, now)).toBe(0)
  })

  it('retains a true deficit smaller than float precision at the wallet balance', () => {
    expect(shortfallFor(measuredWallet('2.39999999999999999999', 0.1, 24, '1/10'), 24, now)).toBe(1e-20)
  })

  it('also retains small deficits on balances beyond the safe integer range', () => {
    expect(shortfallFor(measuredWallet('9007199254740992', 9007199254740992, 1, '36028797018963969/4'), 1, now)).toBe(0.25)
  })

  it('includes debt rather than clamping the balance to zero in the gap', () => {
    expect(shortfallFor(measuredWallet('-0.03', 0.1, 0, '1/10'), 3, now)).toBe(0.33)
  })
})
