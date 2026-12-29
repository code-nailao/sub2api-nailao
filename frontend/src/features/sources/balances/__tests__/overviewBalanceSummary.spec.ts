import { describe, expect, it } from 'vitest'
import { overviewBalanceSummary, type WalletOverviewBalance, type WalletOverviewRow } from '../overview'

const checkedAt = '2026-01-01T00:00:00Z'
const checkedTime = Date.parse(checkedAt)
const retainedAmount = '0.12345678'

function wallet(balanceFields: Partial<WalletOverviewBalance> = {}): WalletOverviewRow {
  return {
    key: 'fixture-wallet', name: 'Fixture wallet', kind: 'wallet', ip_only: false,
    members: [{ account_id: 1, name: 'Fixture channel', status: 'active', platform: 'openai', type: 'apikey', representative: true, schedulable: true }],
    balance: { remaining: retainedAmount, unit: 'USD', checked_at: checkedAt, status: 'ready', stale: false, source: 'automatic', ...balanceFields },
    cost_1h: 0, cost_6h: 0, cost_24h: 0, cost_72h: 0, requests_24h: 0,
    rate_source: 'none', below_threshold: true, needs_attention: true
  }
}

describe('overview balance snapshot freshness', () => {
  it('preserves a retained amount but drops the obsolete low badge after it expires', () => {
    const snapshot = wallet()
    const expiration = checkedTime + 15 * 60_000
    expect(overviewBalanceSummary(snapshot, expiration)).toMatchObject({ status: 'low', stale: false })
    expect(overviewBalanceSummary(snapshot, expiration + 1)).toMatchObject({
      status: 'ready', stale: true, balance: { remaining: retainedAmount, checked_at: checkedAt }
    })
    expect(snapshot.balance?.stale).toBe(false)
  })

  it('distinguishes an active probe from an expired balance', () => {
    const row = wallet({ status: 'querying' })
    expect(overviewBalanceSummary(row, checkedTime)).toMatchObject({ querying: true, stale: false })
    expect(overviewBalanceSummary(row, checkedTime + 16 * 60_000)).toMatchObject({ querying: true, stale: true })
  })

  it('honors the stale flag even before the clock reaches the expiry', () => {
    expect(overviewBalanceSummary(wallet({ stale: true }), checkedTime)).toMatchObject({
      status: 'ready', stale: true, balance: { remaining: retainedAmount }
    })
  })

  it('passes through lookup errors rather than replacing them with a local status', () => {
    const summary = overviewBalanceSummary(wallet({ status: 'error', error: 'upstream_timeout' }), checkedTime + 16 * 60_000)
    expect(summary).toMatchObject({
      status: 'error', error: 'upstream_timeout', stale: true, balance: { remaining: retainedAmount }
    })
  })

  it('treats a successful portal low reading as ready unless the wallet threshold was hit', () => {
    const snapshot = wallet({ status: 'low', source: 'portal' })
    expect(overviewBalanceSummary(snapshot, checkedTime)).toMatchObject({ status: 'low', stale: false })
    expect(overviewBalanceSummary({ ...snapshot, below_threshold: false }, checkedTime)).toMatchObject({ status: 'ready', stale: false })
  })
})
