import type { ApiKey, Group, RequestSpeedTier } from '@/types'

export function groupBadge(group: Group, rates: Record<number, number>) {
  return {
    name: group.name,
    platform: group.platform,
    subscriptionType: group.subscription_type,
    rateMultiplier: group.rate_multiplier,
    userRateMultiplier: rates[group.id] ?? null,
    peakRateEnabled: group.peak_rate_enabled,
    peakStart: group.peak_start,
    peakEnd: group.peak_end,
    peakRateMultiplier: group.peak_rate_multiplier
  }
}

export function keyRequestSpeed(key: ApiKey, groups: Group[]): RequestSpeedTier | null {
  if (key.group_id === null) return null
  const group = groups.find(group => group.id === key.group_id) ?? key.group
  if (group?.platform !== 'openai' || !group.request_speed_selection_enabled) return null
  return key.request_speed_tier || 'ultrafast'
}
