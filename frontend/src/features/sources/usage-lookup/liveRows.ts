import type { UsageLog, UsageQueryParams } from '@/types'
import { positiveID, validInflightQuery, type AdminInflightQuery, type AdminInflightUsage } from './inflight'
import { usageRequestLookupId, validPrefixRange } from './query'

export type LiveListParams = UsageQueryParams & { usage_log_id?: string; request_lookup?: string }
type Scope = { reason: 'firstPage' | 'today' | 'incompatible' } | { reason?: never; query: AdminInflightQuery }

export function localDay(date: Date) {
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, '0'), String(date.getDate()).padStart(2, '0')].join('-')
}

// Project the *committed* historical query. An unsupported condition must stop
// polling rather than disappear from the smaller live endpoint's query.
export function liveScope(params: LiveListParams, admin: boolean, today: string): Scope {
  const { page, page_size, sort_by, sort_order, start_date, end_date, request_lookup, ...rest } = params
  if (page !== 1 || sort_by !== 'created_at' || sort_order !== 'desc') return { reason: 'firstPage' }
  if (!positiveID(page_size)) return { reason: 'incompatible' }
  if (request_lookup !== undefined) {
    if (!admin || rest.request_id !== undefined || start_date != null || end_date != null) return { reason: 'incompatible' }
    rest.request_id = request_lookup
  } else {
    if (!start_date || !end_date || start_date > today || end_date < today) return { reason: 'today' }
    if (![start_date, end_date].every(day => localDay(new Date(day + 'T00:00:00')) === day)) return { reason: 'incompatible' }
    if (rest.request_prefix && !validPrefixRange(start_date, end_date)) return { reason: 'incompatible' }
  }
  const query = Object.fromEntries(Object.entries(rest).filter(([key, value]) =>
    key !== 'exact_total' && value != null
  ))
  return validInflightQuery(query, admin) ? { query } : { reason: 'incompatible' }
}

export function liveKey(item: AdminInflightUsage) {
  return JSON.stringify([item.user_id, item.api_key_id, item.live_id, item.turn])
}

// Only a complete, unambiguous billing identity can retire a settling row.
// Never compare search aliases, upstream IDs, diagnostic IDs or time proximity.
export function outstandingRows(
  items: AdminInflightUsage[], history: UsageLog[], admin: boolean, viewer: number | null, truncated: boolean,
) {
  if (truncated || !history.length) return items
  const key = (user: number | null | undefined, apiKey: number, id?: string) =>
    positiveID(user) && positiveID(apiKey) && usageRequestLookupId(id) && !id?.includes('...')
      ? JSON.stringify([user, apiKey, id]) : undefined
  const pending = new Map<string, number>()
  const posted = new Map<string, UsageLog | null>()
  const uncertain = new Set<string>()
  const keys = items.map(item => key(admin ? item.user_id : viewer, item.api_key_id, item.request_id))
  keys.forEach((k, i) => {
    const id = items[i].request_id
    if (k) pending.set(k, (pending.get(k) ?? 0) + 1)
    else if (id) uncertain.add(id)
  })
  for (const row of history) {
    const k = key(row.user_id, row.api_key_id, row.request_id)
    if (k) posted.set(k, posted.has(k) ? null : row)
    else if (row.request_id) uncertain.add(row.request_id)
  }
  return items.filter((item, index) => {
    const k = keys[index]
    if (item.stage !== 'settling' || !k || pending.get(k) !== 1) return true
    const row = posted.get(k)
    if (!row || uncertain.has(row.request_id)) return true
    if (item.account_id != null && row.account_id != null && item.account_id !== row.account_id) return true
    // A reused ID from an older call must never hide a new one.
    return !(Date.parse(row.created_at) >= Date.parse(item.started_at))
  })
}

// The list has no cursor. Use the server's authoritative first-page order and
// totals, retaining unchanged rows (and the array on a no-op refresh).
export function reconcileHistory<T extends UsageLog>(current: T[], incoming: T[]) {
  const previous = new Map(current.map(row => [row.id, row]))
  const next = incoming.map(row => {
    const old = previous.get(row.id)
    return old && positiveID(row.id) && old.user_id === row.user_id && old.api_key_id === row.api_key_id
      && JSON.stringify(old) === JSON.stringify(row) ? old : row
  })
  return next.length === current.length && next.every((row, i) => row === current[i]) ? current : next
}
