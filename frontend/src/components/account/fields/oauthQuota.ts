import { ref } from 'vue'
import { adminAPI } from '@/api/admin'
import type { Account } from '@/types'

const DEFAULT_RESERVE = 10
const DEFAULT_IDLE_MINUTES = 5
const DEFAULT_BASE_RPM = 15

export interface OAuthQuota {
  windowCostEnabled: boolean
  windowCostLimit: number | null
  windowCostStickyReserve: number | null
  sessionLimitEnabled: boolean
  maxSessions: number | null
  sessionIdleTimeout: number | null
  rpmLimitEnabled: boolean
  baseRpm: number | null
  rpmStrategy: 'tiered' | 'sticky_exempt'
  rpmStickyBuffer: number | null
  userMsgQueueMode: string
  tlsFingerprintEnabled: boolean
  tlsFingerprintProfileId: number | null
  sessionIdMaskingEnabled: boolean
  cacheTTLOverrideEnabled: boolean
  cacheTTLOverrideTarget: string
  customBaseUrlEnabled: boolean
  customBaseUrl: string
}

export function supportsOAuthQuota(account: Account): boolean {
  return account.platform === 'anthropic' && (account.type === 'oauth' || account.type === 'setup-token')
}

// These settings are read from the account DTO, then written inside extra.
export function readOAuthQuota(account?: Account): OAuthQuota {
  const source = account && supportsOAuthQuota(account) ? account : undefined
  const windowCostEnabled = (source?.window_cost_limit ?? 0) > 0
  const sessionLimitEnabled = (source?.max_sessions ?? 0) > 0
  const rpmLimitEnabled = (source?.base_rpm ?? 0) > 0
  const cacheTTLOverrideEnabled = source?.cache_ttl_override_enabled === true
  const customBaseUrlEnabled = source?.custom_base_url_enabled === true
  return {
    windowCostEnabled,
    windowCostLimit: windowCostEnabled ? source?.window_cost_limit ?? null : null,
    windowCostStickyReserve: windowCostEnabled ? source?.window_cost_sticky_reserve ?? DEFAULT_RESERVE : null,
    sessionLimitEnabled,
    maxSessions: sessionLimitEnabled ? source?.max_sessions ?? null : null,
    sessionIdleTimeout: sessionLimitEnabled ? source?.session_idle_timeout_minutes ?? DEFAULT_IDLE_MINUTES : null,
    rpmLimitEnabled,
    baseRpm: rpmLimitEnabled ? source?.base_rpm ?? null : null,
    rpmStrategy: rpmLimitEnabled && source?.rpm_strategy ? source.rpm_strategy as OAuthQuota['rpmStrategy'] : 'tiered',
    rpmStickyBuffer: rpmLimitEnabled ? source?.rpm_sticky_buffer ?? null : null,
    userMsgQueueMode: source?.user_msg_queue_mode ?? '',
    tlsFingerprintEnabled: source?.enable_tls_fingerprint === true,
    tlsFingerprintProfileId: source?.tls_fingerprint_profile_id ?? null,
    sessionIdMaskingEnabled: source?.session_id_masking_enabled === true,
    cacheTTLOverrideEnabled,
    cacheTTLOverrideTarget: cacheTTLOverrideEnabled ? source.cache_ttl_override_target || '5m' : '5m',
    customBaseUrlEnabled,
    customBaseUrl: customBaseUrlEnabled ? source.custom_base_url || '' : ''
  }
}

export function writeOAuthQuota(
  state: OAuthQuota,
  extra: Record<string, unknown>,
  mode: 'create' | 'update'
) {
  // Creation augments the login metadata. Editing also removes disabled options.
  function set(key: string, value: unknown) {
    if (value != null) extra[key] = value
    else if (mode === 'update') delete extra[key]
  }

  const windowEnabled = state.windowCostEnabled && (state.windowCostLimit ?? 0) > 0
  set('window_cost_limit', windowEnabled ? state.windowCostLimit : null)
  set('window_cost_sticky_reserve', windowEnabled ? state.windowCostStickyReserve ?? DEFAULT_RESERVE : null)

  const sessionsEnabled = state.sessionLimitEnabled && (state.maxSessions ?? 0) > 0
  set('max_sessions', sessionsEnabled ? state.maxSessions : null)
  set('session_idle_timeout_minutes', sessionsEnabled ? state.sessionIdleTimeout ?? DEFAULT_IDLE_MINUTES : null)

  const rpm = state.baseRpm != null && state.baseRpm > 0 ? state.baseRpm : DEFAULT_BASE_RPM
  set('base_rpm', state.rpmLimitEnabled ? rpm : null)
  set('rpm_strategy', state.rpmLimitEnabled ? state.rpmStrategy : null)
  set('rpm_sticky_buffer', state.rpmLimitEnabled && (state.rpmStickyBuffer ?? 0) > 0 ? state.rpmStickyBuffer : null)

  // Queue mode is independent of the RPM switch.
  set('user_msg_queue_mode', state.userMsgQueueMode || null)
  if (mode === 'update') delete extra.user_msg_queue_enabled

  set('enable_tls_fingerprint', state.tlsFingerprintEnabled || null)
  set('tls_fingerprint_profile_id', state.tlsFingerprintEnabled ? state.tlsFingerprintProfileId || null : null)
  set('session_id_masking_enabled', state.sessionIdMaskingEnabled || null)
  set('cache_ttl_override_enabled', state.cacheTTLOverrideEnabled || null)
  set('cache_ttl_override_target', state.cacheTTLOverrideEnabled ? state.cacheTTLOverrideTarget : null)

  const baseUrl = state.customBaseUrlEnabled ? state.customBaseUrl.trim() : ''
  set('custom_base_url_enabled', baseUrl ? true : null)
  set('custom_base_url', baseUrl || null)
}

export function useOAuthQuota() {
  const oauthQuota = ref(readOAuthQuota())
  const tlsFingerprintProfiles = ref<{ id: number; name: string }[]>([])

  async function loadTLSProfiles() {
    try {
      const profiles = await adminAPI.tlsFingerprintProfiles.list()
      tlsFingerprintProfiles.value = profiles.map(({ id, name }) => ({ id, name }))
    } catch {
      tlsFingerprintProfiles.value = []
    }
  }

  return { oauthQuota, tlsFingerprintProfiles, loadTLSProfiles }
}
