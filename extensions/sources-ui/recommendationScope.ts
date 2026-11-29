export type RecommendationScope = 'all' | 'recommended'

/** Parse public settings without choosing or changing a page's initial scope. */
export function readRecommendationSettings(payload: unknown, defaultLabel = '站长推荐') {
  const settings = payload && typeof payload === 'object'
    ? payload as Record<string, unknown>
    : {}
  const ids = Array.isArray(settings.key_recommended_group_ids)
    ? [...new Set(settings.key_recommended_group_ids.filter(
      (id): id is number => typeof id === 'number' && Number.isInteger(id) && id > 0,
    ))]
    : []
  const label = typeof settings.key_recommended_label === 'string'
    ? settings.key_recommended_label.trim()
    : ''
  return { ids, label: label || defaultLabel }
}

/** Recommendations only narrow the API's already-authorized, ordered groups. */
export function resolveRecommendationScope<T extends { id: number }>(
  groups: T[],
  ids: readonly number[],
  scope: RecommendationScope,
): { available: boolean; groups: T[] } {
  const wanted = new Set(ids)
  const recommended = groups.filter((group) => wanted.has(group.id))
  return {
    available: recommended.length > 0,
    groups: scope === 'recommended' && recommended.length > 0 ? recommended : groups,
  }
}
