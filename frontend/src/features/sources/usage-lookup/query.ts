import type { LocationQuery } from 'vue-router'
import type { AdminUsageQueryParams } from '@/api/admin/usage'
import { diagnosticRequestId } from '@/features/sources/diagnostics/requestId'

const lookupKeys = ['request_lookup', 'usage_log_id', 'request_id', 'request_prefix'] as const
type LookupParams = Pick<AdminUsageQueryParams, 'request_lookup' | 'usage_log_id'>
type LookupRoute =
  | { mode: 'browse' }
  | { mode: 'invalid'; message: 'invalidRequestId' | 'invalidUsageLogId' }
  | { mode: 'lookup'; params: LookupParams }

export function usageRequestLookupId(value: unknown): string {
  const id = diagnosticRequestId(value)
  return id !== value || id === 'client:' || id === 'local:' ? '' : id
}

function isUsageLogId(value: unknown): value is string {
  if (typeof value !== 'string' || !/^[0-9]{1,19}$/.test(value)) return false
  const id = BigInt(value)
  return id > 0n && id <= 9223372036854775807n
}

export function readUsageLookup(query: LocationQuery): LookupRoute {
  const { request_lookup, request_id, usage_log_id } = query
  // Prefix is an in-page filter. Never discard a conflicting URL condition.
  if (query.request_prefix !== undefined || (request_lookup !== undefined && request_id !== undefined)) {
    return { mode: 'invalid', message: 'invalidRequestId' }
  }
  const requestLookup = usageRequestLookupId(request_lookup)
  const legacyRequestId = usageRequestLookupId(request_id)
  if ((request_lookup !== undefined && !requestLookup) || (request_id !== undefined && !legacyRequestId)) {
    return { mode: 'invalid', message: 'invalidRequestId' }
  }
  if (usage_log_id !== undefined && !isUsageLogId(usage_log_id)) {
    return { mode: 'invalid', message: 'invalidUsageLogId' }
  }

  const params: LookupParams = {}
  const id = requestLookup || legacyRequestId
  if (id) params.request_lookup = id
  if (usage_log_id !== undefined) params.usage_log_id = usage_log_id
  return id || usage_log_id !== undefined ? { mode: 'lookup', params } : { mode: 'browse' }
}

export function withoutUsageLookup(query: LocationQuery): LocationQuery {
  const rest = { ...query }
  for (const key of lookupKeys) delete rest[key]
  return rest
}

export function usageDiagnosticsLink(value?: string) {
  const id = usageRequestLookupId(value)
  return { path: '/admin/connections', query: id ? { request_id: id } : {} }
}

export function parseUsageSearch(value: string, mode: 'exact' | 'prefix' = 'exact') {
  const input = value.trim()
  const prefix = input.startsWith('^') || (!input.startsWith('=') && mode === 'prefix')
  const id = usageRequestLookupId(input.replace(/^[=^]/, ''))
  if (!id) return { error: 'invalidRequestId' } as const
  if (prefix && id.replace(/^(client|local):/, '').length < 8) {
    return { error: 'shortPrefix' } as const
  }
  return { id, prefix } as const
}

export function validPrefixRange(start: string, end: string) {
  const days = (Date.parse(end) - Date.parse(start)) / 86400000
  return days >= 0 && days < 7
}

export function isBroadRequestSearch(error: unknown) {
  return (error as { reason?: string } | null)?.reason === 'USAGE_REQUEST_TOO_BROAD'
}
