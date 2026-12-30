import { apiClient } from '@/api/client'
import { parseUsageSearch, usageRequestLookupId } from './query'

export interface InflightQuery {
  request_id?: string
  request_prefix?: string
  api_key_id?: number
  model?: string
  timezone?: string
}

export interface AdminInflightQuery extends InflightQuery {
  user_id?: number
  account_id?: number
  group_id?: number
}

export interface InflightUsage {
  live_id: string
  request_id?: string
  api_key_id: number
  model: string
  started_at: string
  updated_at: string
  stage: 'waiting' | 'streaming' | 'settling'
  stream: boolean
  group_id?: number
  group_name?: string
  first_token_ms?: number
  input_tokens?: number
  output_tokens?: number
  turn?: number
}

export interface AdminInflightUsage extends InflightUsage {
  user_id?: number
  user_email?: string
  account_id?: number
  account_name?: string
  attempt_count?: number
}

export interface InflightSnapshot<T extends InflightUsage = InflightUsage> {
  available: boolean
  as_of: string
  items: T[]
  truncated: boolean
}

export function positiveID(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value > 0
}

function label(value: unknown): value is string {
  return typeof value === 'string' && !!value.trim() && value.length <= 256
    && !/[\p{Cc}\p{Cf}]/u.test(value) && !/(?:^|\s)(?:bearer\s|sk[-_]|api[_-]?key[=:]|authorization[=:])/i.test(value)
}

function timestamp(value: unknown): value is string {
  return typeof value === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(value)
    && Number.isFinite(Date.parse(value))
}

function validTimeZone(value: unknown) {
  if (typeof value !== 'string' || value.length > 64 || value === 'Local' || !/^[A-Za-z][A-Za-z0-9_+/-]*$/.test(value)) return false
  try {
    return !!Intl.DateTimeFormat(undefined, { timeZone: value }).resolvedOptions().timeZone
  } catch {
    return false
  }
}

// Fail closed even if called directly (outside the view's filter adapter).
export function validInflightQuery(params: AdminInflightQuery, admin: boolean) {
  if (params.request_id !== undefined && params.request_prefix !== undefined) return false
  return Object.entries(params).every(([key, value]) => {
    switch (key) {
      case 'request_id': return !!usageRequestLookupId(value)
      case 'request_prefix': return !!usageRequestLookupId(value) && !parseUsageSearch(value, 'prefix').error
      case 'model': return label(value) && value === value.trim()
      case 'timezone': return validTimeZone(value)
      case 'api_key_id': return positiveID(value)
      case 'user_id':
      case 'account_id':
      case 'group_id': return admin && positiveID(value)
      default: return false
    }
  })
}

// Project only the permitted fields. Never retain raw provider payloads, keys,
// arbitrary labels from unknown fields, or admin metadata in the personal view.
function projectItem(raw: AdminInflightUsage, admin: boolean): AdminInflightUsage | undefined {
  if (!raw || !label(raw.live_id) || !positiveID(raw.api_key_id) || !label(raw.model)
    || !timestamp(raw.started_at) || !timestamp(raw.updated_at) || typeof raw.stream !== 'boolean'
    || !['waiting', 'streaming', 'settling'].includes(raw.stage)) return
  const item: AdminInflightUsage = {
    live_id: raw.live_id, api_key_id: raw.api_key_id, model: raw.model,
    started_at: raw.started_at, updated_at: raw.updated_at, stream: raw.stream, stage: raw.stage,
  }
  const id = usageRequestLookupId(raw.request_id)
  if (id) item.request_id = id
  if (positiveID(raw.group_id)) item.group_id = raw.group_id
  if (label(raw.group_name)) item.group_name = raw.group_name
  for (const key of ['first_token_ms', 'input_tokens', 'output_tokens', 'turn', 'attempt_count'] as const) {
    if (key === 'attempt_count' && !admin) continue
    const n = raw[key]
    if (typeof n === 'number' && Number.isSafeInteger(n) && n >= 0) item[key] = n
  }
  if (admin) {
    if (positiveID(raw.user_id)) item.user_id = raw.user_id
    if (label(raw.user_email)) item.user_email = raw.user_email
    if (positiveID(raw.account_id)) item.account_id = raw.account_id
    if (label(raw.account_name)) item.account_name = raw.account_name
  }
  return item
}

function matches(item: AdminInflightUsage, params: AdminInflightQuery) {
  for (const key of ['user_id', 'account_id', 'group_id', 'api_key_id', 'model'] as const) {
    if (params[key] !== undefined && params[key] !== item[key]) return false
  }
  const id = params.request_id ?? params.request_prefix
  if (!id) return true
  const candidates = /^(client|local):/.test(id) ? [id] : [id, 'client:' + id, 'local:' + id]
  return candidates.some(value => params.request_prefix ? item.request_id?.startsWith(value) : item.request_id === value)
}

export async function readInflight(
  admin: boolean, params: AdminInflightQuery, signal?: AbortSignal,
): Promise<InflightSnapshot<AdminInflightUsage>> {
  if (!validInflightQuery(params, admin)) throw new TypeError('Invalid live usage filters')
  // Preserve an explicitly supplied zone, without injecting the browser default
  // from the shared GET interceptor into an otherwise zone-independent query.
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) query.set(key, String(value))
  const { data } = await apiClient.get<InflightSnapshot<AdminInflightUsage>>(
    admin ? '/admin/usage/inflight' : '/usage/inflight',
    { params, paramsSerializer: { serialize: () => query.toString() }, signal, timeout: 8000 },
  )
  if (!data || typeof data.available !== 'boolean' || typeof data.truncated !== 'boolean'
    || !timestamp(data.as_of) || !Array.isArray(data.items)) throw new TypeError('Invalid live usage response')
  const items: AdminInflightUsage[] = []
  let truncated = data.truncated
  if (data.available) {
    for (const raw of data.items) {
      const item = projectItem(raw, admin)
      if (!item) truncated = true
      else if (matches(item, params)) items.push(item)
    }
  }
  return { available: data.available, as_of: data.as_of, items, truncated }
}
