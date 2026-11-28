// Pure helpers for the create-key dialog's "recommended groups" scope.
// The recommended list only narrows what the dialog shows; it never grants access.

export type KeyGroupScope = 'recommended' | 'all'

export const KEY_GROUP_SCOPE_STORAGE_KEY = 'keys.createGroupScope'
export const DEFAULT_KEY_GROUP_SCOPE: KeyGroupScope = 'recommended'

interface WithId {
  id: number
}

// Intersect the user's available groups with the admin's recommended IDs. IDs the user
// cannot use (deleted, hidden, no access) are ignored; the available order is kept.
export function pickRecommendedGroups<T extends WithId>(
  available: readonly T[],
  recommendedIds: readonly number[] | null | undefined
): T[] {
  if (!Array.isArray(recommendedIds) || recommendedIds.length === 0) return []
  const wanted = new Set(recommendedIds)
  return available.filter((group) => wanted.has(group.id))
}

// The recommended scope is only effective when at least one recommended group is usable;
// otherwise the dialog behaves exactly as it did before the feature.
export function resolveGroupScope(preferred: KeyGroupScope, recommendedCount: number): KeyGroupScope {
  return recommendedCount > 0 && preferred === 'recommended' ? 'recommended' : 'all'
}

export function groupsInScope<T extends WithId>(
  available: readonly T[],
  recommendedIds: readonly number[] | null | undefined,
  preferred: KeyGroupScope
): T[] {
  const recommended = pickRecommendedGroups(available, recommendedIds)
  return resolveGroupScope(preferred, recommended.length) === 'recommended' ? recommended : [...available]
}

// Keep the selected group only if it is still inside the scope.
export function keepSelectionInScope<T extends WithId>(
  selectedId: number | null,
  scoped: readonly T[]
): number | null {
  return selectedId !== null && scoped.some((group) => group.id === selectedId) ? selectedId : null
}

export function parseGroupScope(raw: string | null | undefined): KeyGroupScope {
  return raw === 'all' ? 'all' : DEFAULT_KEY_GROUP_SCOPE
}

// An unreadable value (blocked or broken storage) means the default scope.
export function readStoredGroupScope(): KeyGroupScope {
  try {
    return parseGroupScope(localStorage.getItem(KEY_GROUP_SCOPE_STORAGE_KEY))
  } catch {
    return DEFAULT_KEY_GROUP_SCOPE
  }
}

export function storeGroupScope(scope: KeyGroupScope): void {
  try {
    localStorage.setItem(KEY_GROUP_SCOPE_STORAGE_KEY, scope)
  } catch {
    // Storage may be unavailable; the choice then lasts for this page only.
  }
}

// Group-management order: sort_order ascending, then id ascending. This is the same order the
// group list API already returns; sorting here keeps pickers correct even if a caller reorders.
export function sortGroupsByAdminOrder<T extends { id: number; sort_order?: number | null }>(
  groups: readonly T[]
): T[] {
  return [...groups].sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0) || a.id - b.id)
}
