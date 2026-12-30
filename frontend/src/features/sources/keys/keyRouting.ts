import type { ApiKey, Group, UpdateApiKeyRequest } from '@/types'

export const MAX_ROUTE_GROUPS = 8

export interface KeyRouting {
  smart: boolean
  // The first entry is always the primary. Switching off keeps the other entries
  // in the open draft only, so an accidental toggle is reversible before saving.
  ids: number[]
}

export function isSmartRouting(key: Pick<ApiKey, 'route_mode' | 'group_ids'>) {
  return key.route_mode === 'smart' || (key.group_ids?.length ?? 0) > 1
}

export function routingDraft(key: ApiKey | null, groupId: number | null): KeyRouting {
  const smart = !!key && isSmartRouting(key)
  const ids = smart && key.group_ids?.length ? [...key.group_ids] : groupId === null ? [] : [groupId]
  return { smart, ids }
}

// Only call with groups from /groups/available. Embedded key metadata and
// recommendations can describe a group but never grant permission to add it.
export function canRoute(group: Group) {
  return !group.model_hub && group.status === 'active' && group.subscription_type === 'standard' &&
    Number.isSafeInteger(group.id) && group.id > 0
}

export function routingError(route: KeyRouting, groups: Group[], key?: ApiKey | null) {
  const ids = route.ids
  if (key && isSmartRouting(key)) {
    // A partial response cannot safely seed an edit, even if the user toggles off.
    if (!key.group_ids || key.group_ids.length < 2 || key.group_ids[0] !== key.group_id ||
        (key.route_mode && key.route_mode !== 'smart')) return 'keys.routing.incomplete'
    if (!route.smart && !groups.some(group => group.id === ids[0] && group.status === 'active')) {
      return 'keys.groupRequired'
    }
  }
  if (!route.smart) return ''
  if (ids.length > MAX_ROUTE_GROUPS) return 'keys.routing.limit'
  if (new Set(ids).size !== ids.length) return 'keys.routing.duplicate'
  if (ids.some(id => !groups.some(group => group.id === id && canRoute(group)))) {
    return 'keys.routing.invalid'
  }
  return ids.length < 2 ? 'keys.routing.minimum' : ''
}

export function routingUpdate(route: KeyRouting, key: ApiKey): UpdateApiKeyRequest {
  const group_id = route.ids[0]
  if (!route.smart) {
    return isSmartRouting(key) ? { group_id, group_ids: [group_id] } : { group_id }
  }
  // Renaming a key must not replay a potentially stale route configuration.
  if (key.group_id === group_id && key.group_ids?.length === route.ids.length &&
      key.group_ids.every((id, index) => id === route.ids[index])) return {}
  return { group_id, group_ids: [...route.ids] }
}
