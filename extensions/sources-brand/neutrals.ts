// Only these names cross the site settings and same-origin embed boundaries.
export const neutralKeys = ['auto', 'fog', 'neutral', 'cool', 'graphite', 'warm'] as const
export type ThemeNeutral = typeof neutralKeys[number]

export function normalizeNeutral(value: unknown): ThemeNeutral {
  return neutralKeys.find(key => key === value) ?? 'auto'
}

export function resolveNeutral(value: unknown, color: string) {
  const neutral = normalizeNeutral(value)
  // Preserve existing installations, including users who chose Ink themselves.
  return neutral === 'auto' ? (color === 'ink' ? 'neutral' : 'fog') : neutral
}
