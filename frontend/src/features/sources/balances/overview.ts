import { apiClient } from '@/api/client'
import type { AdminGroup } from '@/types'
import type { AccountBalance } from './types'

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
  group_ids?: number[]
  schedulable: boolean
}

export interface WalletOverviewRow {
  key: string
  name: string
  query_url?: string
  suggested_name?: string
  name_stale?: boolean
  kind: WalletOverviewKind
  wallet_id?: string
  provider?: string
  ip_only: boolean
  group_ids?: number[]
  members: WalletOverviewMember[]
  balance: WalletOverviewBalance | null
  cost_1h: number
  cost_6h: number
  cost_24h: number
  cost_72h: number
  requests_24h: number
  rate_per_hour?: number
  rate_per_hour_fraction?: string
  rate_unit?: string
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
  rate_hours?: number
  cost_reference_included?: boolean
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
  async overview(signal?: AbortSignal, rateHours = 0): Promise<WalletOverview> {
    const { data } = await apiClient.get<WalletOverview>('/admin/accounts/wallet-overview', {
      signal, params: { rate_hours: rateHours, include_cost_reference: false }, timeout: 20000
    })
    return data
  },
  /** Renames only the overview label; membership, balances and alerts stay untouched. */
  async rename(key: string, name: string): Promise<void> {
    await apiClient.put('/admin/accounts/wallet-overview/name', { key, name }, { timeout: 30000 })
  }
}

export type OverviewSeverity = 'critical' | 'warning' | 'healthy' | 'unknown'

/** One glance should answer “who do I recharge now?”; thresholds are independent of runway. */
export function severityOf(row: WalletOverviewRow, now = Date.now()): OverviewSeverity {
  if (!hasFreshWalletBalance(row, now)) return 'unknown'
  const hours = walletRunwayHours(row, now)
  if (walletBelowThreshold(row, now) || (hours !== null && hours < 24)) return 'critical'
  if (hours !== null && hours < 48) return 'warning'
  return 'healthy'
}

export function balanceAmount(row: WalletOverviewRow): string {
  return row.balance?.remaining ?? ''
}

export function walletRateUnit(row: WalletOverviewRow): string | undefined {
  return row.rate_unit?.trim() || (row.rate_source === 'estimated' || row.rate_source === 'low_sample' ? 'USD' : undefined)
}

export function walletRateUnitMismatch(row: WalletOverviewRow): boolean {
  const unit = walletRateUnit(row)
  const balanceUnit = row.balance?.unit?.trim()
  return Boolean(unit && balanceUnit && unit !== balanceUnit)
}

const WALLET_BALANCE_MAX_AGE_MS = 15 * 60 * 1000

/** Match the server freshness gate, including while the page retains a failed refresh. */
function freshWalletAmount(row: WalletOverviewRow, now: number): string | null {
  const balance = row.balance
  if (!balance || balance.stale || balance.error || !balance.unit?.trim() ||
      !['ready', 'ok', 'low'].includes(balance.status)) return null
  const checkedAt = Date.parse(balance.checked_at ?? '')
  if (!Number.isFinite(checkedAt) || checkedAt > now || now - checkedAt > WALLET_BALANCE_MAX_AGE_MS) return null
  const raw = balance.remaining?.trim()
  if (!raw || !/^-?\d+(?:\.\d+)?$/.test(raw)) return null
  return Number.isFinite(Number(raw)) ? raw : null
}

export function hasFreshWalletBalance(row: WalletOverviewRow, now = Date.now()): boolean {
  return freshWalletAmount(row, now) !== null
}

export function walletBelowThreshold(row: WalletOverviewRow, now = Date.now()): boolean {
  return row.kind !== 'candidate' && row.below_threshold && hasFreshWalletBalance(row, now)
}

function observedWalletRate(row: WalletOverviewRow, now: number) {
  const rate = row.rate_per_hour
  if (row.kind === 'candidate' || row.rate_source !== 'measured' || rate === undefined || !Number.isFinite(rate) || rate < 0 ||
      !row.rate_unit?.trim() || row.rate_unit.trim() !== row.balance?.unit?.trim()) return null
  const amount = freshWalletAmount(row, now)
  return amount === null ? null : { amount, rate }
}

export function walletObservedRatePerHour(row: WalletOverviewRow, now = Date.now()): number | null {
  return observedWalletRate(row, now)?.rate ?? null
}

export function walletNoObservedDebit(row: WalletOverviewRow, now = Date.now()): boolean {
  return walletObservedRatePerHour(row, now) === 0
}

function walletRunway(row: WalletOverviewRow, now: number) {
  const observed = observedWalletRate(row, now)
  const hours = row.hours_remaining
  if (!observed || observed.rate === 0 || hours === undefined || !Number.isFinite(hours) || hours < 0) return null
  return { ...observed, hours }
}

export function walletRunwayHours(row: WalletOverviewRow, now = Date.now()): number | null {
  return walletRunway(row, now)?.hours ?? null
}

export function hoursText(row: WalletOverviewRow, now = Date.now()): string | null {
  const hours = walletRunwayHours(row, now)
  if (hours === null) return null
  if (hours < 1) return '<1'
  if (hours < 72) return hours.toFixed(hours < 10 ? 1 : 0)
  return (hours / 24).toFixed(1) + 'd'
}

/** 0–100 for a target bar; comfortable rows stay pinned at 100. */
export function coveragePercent(row: WalletOverviewRow, targetHours: number, now = Date.now()): number {
  const hours = walletRunwayHours(row, now)
  if (hours === null || !Number.isFinite(targetHours) || targetHours <= 0) return 0
  return Math.min(100, Math.round((hours / targetHours) * 100))
}

/** Default shortfall targets; the page lets the operator pick any hour count. */
export const DEFAULT_TARGET_HOURS = [6, 12, 24, 48]
export const MAX_TARGET_HOURS = 24 * 30

/**
 * Amount still needed for the balance to last `hours` at the current burn rate.
 * Returns null when the estimate cannot be made; 0 means the target is covered.
 */
export function shortfallFor(row: WalletOverviewRow, hours: number, now = Date.now()): number | null {
  const runway = walletRunway(row, now)
  if (!runway || !Number.isFinite(hours) || hours <= 0) return null
  const balance = decimalFraction(runway.amount)
  const target = decimalFraction(String(hours))
  const rate = row.rate_per_hour_fraction === undefined
    ? decimalFraction(String(runway.rate))
    : observedRateFraction(row.rate_per_hour_fraction)
  if (!balance || !target || !rate) return null
  const denominator = rate.denominator * target.denominator
  const gap = rate.numerator * target.numerator * balance.denominator - balance.numerator * denominator
  if (gap <= 0n) return 0
  return positiveFractionForDisplay(gap, denominator * balance.denominator)
}

type WalletFraction = { numerator: bigint; denominator: bigint }

function decimalFraction(value: string): WalletFraction | null {
  if (value.length > 128) return null
  const parts = /^(-?)(\d+)(?:\.(\d+))?(?:e([+-]?\d{1,3}))?$/i.exec(value)
  if (!parts) return null
  const fraction = parts[3] ?? ''
  const power = Number(parts[4] ?? 0) - fraction.length
  const scale = 10n ** BigInt(Math.abs(power))
  const numerator = BigInt(parts[1] + parts[2] + fraction)
  return power < 0 ? { numerator, denominator: scale } : { numerator: numerator * scale, denominator: 1n }
}

function observedRateFraction(value: string): WalletFraction | null {
  const parts = /^(\d{1,512})\/([1-9]\d{0,511})$/.exec(value)
  return parts ? { numerator: BigInt(parts[1]), denominator: BigInt(parts[2]) } : null
}

function positiveFractionForDisplay(numerator: bigint, denominator: bigint): number | null {
  // Convert after the exact comparison. Scaling the quotient first avoids
  // overflowing either operand when only their ratio is small.
  const power = 18 + String(denominator).length - String(numerator).length
  const digits = power >= 0
    ? (numerator * 10n ** BigInt(power)) / denominator
    : numerator / (denominator * 10n ** BigInt(-power))
  const result = Number(`${digits}e${-power}`)
  return Number.isFinite(result) ? Math.max(Number.MIN_VALUE, result) : null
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
    if (!Number.isFinite(value) || value < 0.25 || value > MAX_TARGET_HOURS) continue
    seen.add(Number(value.toFixed(2)))
  }
  return [...seen].sort((a, b) => a - b)
}

export function rateText(row: WalletOverviewRow): string | null {
  const rate = row.rate_per_hour
  if (rate === undefined || !Number.isFinite(rate) || rate < 0) return null
  if (rate === 0) return row.rate_source === 'measured' ? '0' : null
  return rate < 0.01 ? rate.toFixed(4) : rate.toFixed(2)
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

/** Union of the row and member groups; the overview API publishes both. */
export function rowGroupIDs(row: WalletOverviewRow): number[] {
  const seen = new Set<number>(row.group_ids ?? [])
  for (const member of row.members ?? []) {
    for (const id of member.group_ids ?? []) seen.add(id)
  }
  return [...seen].filter((id) => id > 0).sort((a, b) => a - b)
}

/** The group that decides where the row sits in the default grouped order. */
export function primaryGroup(row: WalletOverviewRow, byID: Map<number, AdminGroup>, excluded: number[] = [], include = 0): AdminGroup | null {
  let best: AdminGroup | null = null
  for (const id of rowGroupIDs(row)) {
    if (excluded.includes(id) || (include !== 0 && include !== id)) continue
    const group = byID.get(id)
    if (!group) continue
    if (!best || group.sort_order < best.sort_order || (group.sort_order === best.sort_order && group.id < best.id)) {
      best = group
    }
  }
  return best
}

/** A row counts as enabled while at least one member is active. */
export function rowEnabled(row: WalletOverviewRow): boolean {
  return row.members.some((member) => member.status === 'active')
}

/** A row counts as schedulable while at least one member can take traffic. */
export function rowSchedulable(row: WalletOverviewRow): boolean {
  return row.members.some((member) => member.schedulable)
}

/**
 * Default order: group sort order from 「分组管理」, then the backend's
 * urgency order inside each group. Rows without groups go last.
 */
export function sortRowsByGroup<T extends WalletOverviewRow>(rows: T[], byID: Map<number, AdminGroup>, excluded: number[] = [], include = 0): T[] {
  return rows
    .map((row, index) => ({ row, index, group: primaryGroup(row, byID, excluded, include) }))
    .sort((a, b) => {
      if (!a.group && !b.group) return a.index - b.index
      if (!a.group) return 1
      if (!b.group) return -1
      if (a.group.sort_order !== b.group.sort_order) return a.group.sort_order - b.group.sort_order
      if (a.group.id !== b.group.id) return a.group.id - b.group.id
      return a.index - b.index
    })
    .map((item) => item.row)
}

/** Accept the former single exclusion and the multi-group preference. */
export function normalizeExcludedGroups(value: unknown): number[] {
  const values = Array.isArray(value) ? value : [value]
  return [...new Set(values.filter((id): id is number =>
    typeof id === 'number' && Number.isSafeInteger(id) && (id > 0 || id === -1)
  ))].sort((a, b) => a - b)
}

/** Remove excluded group memberships, not wallets which still belong to visible groups. */
export function matchesOverviewGroups(row: WalletOverviewRow, include: number, excluded: number[]): boolean {
  const ids = rowGroupIDs(row)
  if (!ids.length) return !excluded.includes(-1) && (include === 0 || include === -1)
  const visible = ids.filter(id => !excluded.includes(id))
  return visible.length > 0 && (include === 0 || visible.includes(include))
}

/** Adapt the published overview snapshot for the existing account balance cell. */
export function overviewBalanceSummary(row: WalletOverviewRow, now = Date.now()): AccountBalance {
  const member = row.members.find(value => value.representative) ?? row.members[0]
  const value = row.balance
  const balance = value?.remaining !== undefined && value.unit && value.checked_at
    ? { account_id: member?.account_id ?? 0, remaining: value.remaining, used: '', unit: value.unit, checked_at: value.checked_at }
    : null
  const status = value?.status === 'ok' || value?.status === 'ready' || value?.status === 'low'
    ? walletBelowThreshold(row, now) ? 'low' : 'ready'
    : value?.status === 'error' || value?.status === 'rebind_required' || value?.status === 'unit_unconfirmed'
      ? value.status : 'pending'
  return {
    account_id: member?.account_id ?? 0,
    wallet_id: row.wallet_id,
    query_url: row.query_url,
    supported: true,
    status,
    binding_revision: 0,
    shared_count: row.kind === 'wallet' ? row.members.length : 1,
    balance,
    last_checked_at: value?.checked_at ?? null,
    stale: value?.stale === true || (balance !== null && !hasFreshWalletBalance(row, now)),
    error: value?.error
  }
}

export function overviewSiteURL(row: WalletOverviewRow): string | null {
  if (!row.query_url) return null
  try {
    const url = new URL(row.query_url)
    if (url.protocol !== 'https:' || url.username || url.password || url.search || url.hash) return null
    return url.href
  } catch { return null }
}
