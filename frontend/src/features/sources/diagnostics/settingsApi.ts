import { apiClient } from '@/api/client'

export const focusDurations = [5, 15, 30, 60] as const

interface CollectionRules {
  normal_percent: number
  slow_seconds: number
  critical_seconds: number
  retention_hours: number
  capacity: number
}

export interface CollectionStats {
  filtered: number
  limited: number
  queue_dropped: number
  write_failed: number
  written: number
  evicted: number
  expired: number
  updated_at: string | null
}

export interface CollectionSettingsData extends CollectionRules {
  version: number
  focus_account_id: number | null
  focus_until: string | null
  stats: CollectionStats
}

export type CollectionSettingsUpdate = CollectionRules & { version: number } & (
  | { focus_account_id?: never; focus_minutes?: never }
  | { focus_account_id: number; focus_minutes: 0 | (typeof focusDurations)[number] }
)

const endpoint = '/admin/connections/collection'

export async function getCollectionSettings(signal: AbortSignal) {
  const { data } = await apiClient.get<CollectionSettingsData>(endpoint, { signal })
  return data
}

export async function saveCollectionSettings(body: CollectionSettingsUpdate, signal: AbortSignal) {
  const { data } = await apiClient.put<CollectionSettingsData>(endpoint, body, { signal })
  return data
}
