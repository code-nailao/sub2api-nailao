import { keysAPI } from '@/api'
import type { ApiKey, Group, RequestSpeedTier, UpdateApiKeyRequest } from '@/types'
import { hasRateLimits } from './keyLimits'
import { routingDraft, routingUpdate } from './keyRouting'

export interface KeyEditor {
  key: ApiKey | null
  groupId: number | null
}

export function localDateTime(date: Date) {
  const pad = (n: number) => n.toString().padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function editableStatus(status: ApiKey['status']): 'active' | 'inactive' {
  return status === 'active' ? 'active' : 'inactive'
}

export function keyDraft(editor: KeyEditor | null) {
  const key = editor?.key
  const tools: NonNullable<ApiKey['deepseek_tool_mode']> = key?.deepseek_tool_mode || 'inherit'
  const cache: NonNullable<ApiKey['anthropic_cache_ttl_mode']> = key?.anthropic_cache_ttl_mode || 'inherit'
  return {
    name: key?.name ?? '',
    routing: routingDraft(key ?? null, editor?.groupId ?? null),
    status: editableStatus(key?.status ?? 'active'),
    deepseek_tool_mode: tools,
    anthropic_cache_ttl_mode: cache,
    use_custom_key: false,
    custom_key: '',
    enable_ip_restriction: Boolean(key?.ip_whitelist?.length || key?.ip_blacklist?.length),
    ip_whitelist: (key?.ip_whitelist ?? []).join('\n'),
    ip_blacklist: (key?.ip_blacklist ?? []).join('\n'),
    quota: key && key.quota > 0 ? key.quota : null,
    enable_rate_limit: !!key && hasRateLimits(key),
    rate_limit_5h: key?.rate_limit_5h || null,
    rate_limit_1d: key?.rate_limit_1d || null,
    rate_limit_7d: key?.rate_limit_7d || null,
    enable_expiration: Boolean(key?.expires_at),
    expiration_preset: key ? 'custom' : '30',
    expiration_date: key?.expires_at ? localDateTime(new Date(key.expires_at)) : ''
  }
}

export type KeyDraft = ReturnType<typeof keyDraft>

export function hasAdvancedSettings(draft: KeyDraft, group?: Group) {
  return draft.enable_ip_restriction || draft.enable_expiration || Boolean(draft.quota) ||
    draft.enable_rate_limit ||
    (group?.platform === 'deepseek' && draft.deepseek_tool_mode !== 'inherit') ||
    (group?.platform === 'anthropic' && draft.anthropic_cache_ttl_mode !== 'inherit')
}

export function customKeyError(draft: KeyDraft, attempted: boolean) {
  if (!draft.use_custom_key) return ''
  const value = draft.custom_key
  if (!value) return attempted ? 'keys.customKeyRequired' : ''
  if (value.length < 16) return 'keys.customKeyTooShort'
  return /^[a-zA-Z0-9_-]+$/.test(value) ? '' : 'keys.customKeyInvalidChars'
}

export function initialTier(group: Group | undefined, key: ApiKey | null) {
  if (!group?.request_speed_selection_enabled) return null
  return key?.group_id === group.id
    ? key.request_speed_tier || 'ultrafast'
    : group.default_request_speed_tier || 'ultrafast'
}

// An unchanged tier remains valid for unrelated edits, even when no longer offered.
export function tierChanged(group: Group, key: ApiKey | null, tier: RequestSpeedTier | null) {
  return !key || key.group_id !== group.id || tier !== (key.request_speed_tier || 'ultrafast')
}

function parseIPs(text: string) {
  return text.split('\n').map(ip => ip.trim()).filter(Boolean)
}

function limit(value: number | null) {
  return value && value > 0 ? value : 0
}

export function saveKey(
  draft: KeyDraft,
  key: ApiKey | null,
  group: Group | undefined,
  tier: RequestSpeedTier | undefined
) {
  const whitelist = draft.enable_ip_restriction ? parseIPs(draft.ip_whitelist) : []
  const blacklist = draft.enable_ip_restriction ? parseIPs(draft.ip_blacklist) : []
  const limits = {
    rate_limit_5h: draft.enable_rate_limit ? limit(draft.rate_limit_5h) : 0,
    rate_limit_1d: draft.enable_rate_limit ? limit(draft.rate_limit_1d) : 0,
    rate_limit_7d: draft.enable_rate_limit ? limit(draft.rate_limit_7d) : 0
  }
  const expiry = draft.enable_expiration && draft.expiration_date ? new Date(draft.expiration_date) : null
  const tools = group?.platform === 'deepseek' ? draft.deepseek_tool_mode : undefined
  const cache = group?.platform === 'anthropic' ? draft.anthropic_cache_ttl_mode : undefined

  if (!key) {
    // Create takes whole days. The update endpoint takes a timestamp or an explicit clear.
    const days = expiry ? Math.max(1, Math.ceil((expiry.getTime() - Date.now()) / 86_400_000)) : undefined
    return keysAPI.create(
      draft.name, draft.routing.ids[0], draft.use_custom_key ? draft.custom_key : undefined,
      whitelist, blacklist, limit(draft.quota), days, limits, tools, tier, cache,
      ...(draft.routing.smart ? [draft.routing.ids] : [])
    )
  }

  const updates: UpdateApiKeyRequest = {
    name: draft.name,
    ...routingUpdate(draft.routing, key),
    ip_whitelist: whitelist,
    ip_blacklist: blacklist,
    quota: limit(draft.quota),
    expires_at: expiry ? expiry.toISOString() : '',
    ...limits
  }
  if (tools && tools !== (key.deepseek_tool_mode || 'inherit')) updates.deepseek_tool_mode = tools
  if (cache && cache !== (key.anthropic_cache_ttl_mode || 'inherit')) updates.anthropic_cache_ttl_mode = cache
  if (tier) updates.request_speed_tier = tier
  if (key.status === 'active' || key.status === 'inactive' || draft.status === 'active') {
    updates.status = draft.status
  }
  return keysAPI.update(key.id, updates)
}
