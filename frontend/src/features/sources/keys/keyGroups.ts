import { shallowRef } from 'vue'
import { createSharedComposable } from '@vueuse/core'
import type { ApiKey, Group, RequestSpeedTier } from '@/types'

export function groupBadge(group: Group, rates: Record<number, number>) {
  return {
    name: group.name,
    platform: group.platform,
    modelHub: group.model_hub,
    subscriptionType: group.subscription_type,
    rateMultiplier: group.rate_multiplier,
    userRateMultiplier: rates[group.id] ?? null,
    peakRateEnabled: !group.model_hub && group.peak_rate_enabled,
    peakStart: group.peak_start,
    peakEnd: group.peak_end,
    peakRateMultiplier: group.peak_rate_multiplier
  }
}

// Pointer and keyboard share one active detail. VueUse discards the state
// when the last picker option unmounts; no group identity is persisted.
export const useActiveGroupHint = createSharedComposable(() => shallowRef<{ id: symbol; keyboard: boolean }>())

const RATE_SCALE = 10_000

// Never infer a change from the user's last visit or the group's updated_at.
// An explicit personal rate (including zero) need not follow the base rate.
export function groupSignal(group: Group, rates: Record<number, number>, now = Date.now()) {
  const change = group.recent_rate_change
  if (change && group.subscription_type === 'standard' && rates[group.id] == null &&
      Number.isFinite(change.previous_rate) && change.previous_rate >= 0 &&
      Number.isFinite(change.current_rate) && change.current_rate >= 0 &&
      change.current_rate === group.rate_multiplier &&
      recent(change.changed_at, 48, now)) {
    // Base multipliers are stored to four decimals. Subtract in those units
    // so that a one-step change never renders as a floating-point artifact.
    const steps = Math.round(change.current_rate * RATE_SCALE) - Math.round(change.previous_rate * RATE_SCALE)
    if (Number.isSafeInteger(steps) && steps !== 0) {
      return {
        kind: steps > 0 ? 'up' as const : 'down' as const,
        delta: Math.abs(steps) / RATE_SCALE,
        previous: change.previous_rate,
        at: change.changed_at
      }
    }
  }
  if (group.is_new === true && group.launched_at && recent(group.launched_at, 24, now)) {
    return { kind: 'new' as const, at: group.launched_at }
  }
  return null
}

function recent(timestamp: string, hours: number, now: number) {
  const age = now - Date.parse(timestamp)
  return age >= 0 && age < hours * 3600000
}

// The embedded group in older key responses may lack the catalog. Never
// use it to add a group to the available list or grant access.
export function keyGroup(key: ApiKey, groups: Group[]) {
  const available = groups.find(group => group.id === key.group_id)
  return available?.model_hub ? available : key.group ?? available
}

export function keyRequestSpeed(key: ApiKey, groups: Group[]): RequestSpeedTier | null {
  if (key.group_id === null) return null
  const group = groups.find(group => group.id === key.group_id) ?? key.group
  if (group?.model_hub || key.group?.model_hub) return null
  if (group?.platform !== 'openai' || !group.request_speed_selection_enabled) return null
  return key.request_speed_tier || 'ultrafast'
}
