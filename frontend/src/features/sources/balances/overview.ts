import { apiClient } from '@/api/client'

// Read-only aggregation returned by GET /admin/accounts/wallet-overview. The
// server never triggers an upstream query for this call.
export type WalletOverviewKind = 'wallet' | 'candidate' | 'account'
export type WalletOverviewRateSource = 'measured' | 'estimated' | 'low_sample' | 'none'

export interface WalletOverviewBalance {
  remaining?: string
  unit?: string
  checked_at?: string
  status: string
  stale: boolean
  error?: string
  source: 'automatic' | 'portal' | 'none'
}

export interface WalletOverviewMember {
  account_id: number
  name: string
  status: string
  platform: string
  type: string
  base_host?: string
  representative: boolean
}

export interface WalletOverviewRow {
  key: string
  name: string
  suggested_name?: string
  name_stale?: boolean
  kind: WalletOverviewKind
  wallet_id?: string
  provider?: string
  ip_only: boolean
  members: WalletOverviewMember[]
  balance: WalletOverviewBalance | null
  cost_1h: number
  cost_6h: number
  cost_24h: number
  cost_72h: number
  requests_24h: number
  rate_per_hour?: number
  rate_source: WalletOverviewRateSource
  rate_window?: string
  sample_hours?: number
  hours_remaining?: number
  alert_threshold?: string
  alert_unit?: string
  below_threshold: boolean
  needs_attention: boolean
  reasons?: string[]
}

export interface WalletOverview {
  generated_at: string
  refresh_every_seconds: number
  window_hours: number
  summary: {
    total: number
    wallet: number
    candidate: number
    urgent: number
    attention: number
    unknown: number
  }
  rows: WalletOverviewRow[]
}

export const balanceOverviewAPI = {
  async overview(signal?: AbortSignal): Promise<WalletOverview> {
    const { data } = await apiClient.get<WalletOverview>('/admin/accounts/wallet-overview', { signal, timeout: 20000 })
    return data
  }
}

export type OverviewSeverity = 'critical' | 'warning' | 'healthy' | 'unknown'

/** One glance should answer “who do I recharge now?”; thresholds mirror the rows. */
export function severityOf(row: WalletOverviewRow): OverviewSeverity {
  if (row.hours_remaining !== undefined && row.hours_remaining < 24) return 'critical'
  if (row.below_threshold) return 'critical'
  if (row.balance?.status && ['error', 'pending', 'rebind_required'].includes(row.balance.status)) return 'unknown'
  if (!row.balance || row.balance.stale) return 'unknown'
  if (row.hours_remaining !== undefined && row.hours_remaining < 48) return 'warning'
  return 'healthy'
}

export function balanceAmount(row: WalletOverviewRow): string {
  return row.balance?.remaining ?? ''
}

export function hoursText(row: WalletOverviewRow): string | null {
  if (row.hours_remaining === undefined) return null
  if (row.hours_remaining < 1) return '<1'
  if (row.hours_remaining < 72) return row.hours_remaining.toFixed(row.hours_remaining < 10 ? 1 : 0)
  return (row.hours_remaining / 24).toFixed(1) + 'd'
}

/** 0–100 for a target bar; comfortable rows stay pinned at 100. */
export function coveragePercent(row: WalletOverviewRow, targetHours: number): number {
  if (row.hours_remaining === undefined || targetHours <= 0) return 0
  return Math.max(0, Math.min(100, Math.round((row.hours_remaining / targetHours) * 100)))
}

/** Default shortfall targets; the page lets the operator pick any hour count. */
export const DEFAULT_TARGET_HOURS = [6, 12, 24, 48]
export const MAX_TARGET_HOURS = 24 * 30

/**
 * Amount still needed for the balance to last `hours` at the current burn rate.
 * Returns null when the estimate cannot be made; 0 means the target is covered.
 */
export function shortfallFor(row: WalletOverviewRow, hours: number): number | null {
  const rate = row.rate_per_hour
  const remaining = row.balance?.remaining
  if (rate === undefined || !(rate > 0) || !remaining) return null
  const amount = Number(remaining)
  if (!Number.isFinite(amount) || !(hours > 0)) return null
  return Math.max(0, rate * hours - amount)
}

/** Short, locale-neutral money text for estimates (exact balance stays a string). */
export function estimateText(value: number): string {
  if (!Number.isFinite(value)) return '—'
  if (value >= 1000) return value.toLocaleString(undefined, { maximumFractionDigits: 0 })
  if (value >= 10) return value.toFixed(1)
  return value.toFixed(2)
}

export function targetHoursLabel(hours: number): string {
  return `${Number.isInteger(hours) ? hours : Number(hours.toFixed(2))}h`
}

/** Sorted, deduplicated, positive hours; ignores anything outside 1 minute–30 days. */
export function normalizeTargetHours(values: number[]): number[] {
  const seen = new Set<number>()
  for (const value of values) {
    if (!Number.isFinite(value) || value <= 0 || value > MAX_TARGET_HOURS) continue
    seen.add(Number(value.toFixed(2)))
  }
  return [...seen].sort((a, b) => a - b)
}

export function rateText(row: WalletOverviewRow): string | null {
  if (row.rate_per_hour === undefined || row.rate_per_hour <= 0) return null
  const value = row.rate_per_hour < 0.01 ? row.rate_per_hour.toFixed(4) : row.rate_per_hour.toFixed(2)
  return value
}

export function relativeTime(iso: string | undefined, now = Date.now()): string | null {
  if (!iso) return null
  const at = new Date(iso).getTime()
  if (!Number.isFinite(at)) return null
  const seconds = Math.max(0, Math.round((now - at) / 1000))
  if (seconds < 60) return `${seconds}s`
  if (seconds < 3600) return `${Math.round(seconds / 60)}m`
  if (seconds < 86400) return `${Math.round(seconds / 3600)}h`
  return `${Math.round(seconds / 86400)}d`
}

export function memberHosts(row: WalletOverviewRow): string[] {
  const hosts = new Set<string>()
  for (const member of row.members) {
    if (member.base_host) hosts.add(member.base_host)
  }
  return [...hosts]
}
