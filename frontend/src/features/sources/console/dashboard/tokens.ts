import { formatNumberLocaleString } from '@/utils/format'

// These are the four disjoint parts of total_tokens. Cache TTL fields are subtotals.
export const tokenParts = [
  { key: 'input_tokens', label: 'dashboard.input', color: '#3b82f6' },
  { key: 'output_tokens', label: 'dashboard.output', color: '#10b981' },
  { key: 'cache_creation_tokens', label: 'dashboard.cacheWrite', color: '#f59e0b' },
  { key: 'cache_read_tokens', label: 'usage.cacheReadTokensLabel', color: '#06b6d4' },
] as const

type TokenPart = typeof tokenParts[number]['key']
type TokenCounts = Partial<Record<TokenPart, number>>

export function totalTokens(counts: TokenCounts) {
  return tokenParts.reduce((sum, { key }) => sum + (counts[key] ?? 0), 0)
}

export function tokenBreakdown(counts: TokenCounts, t: (label: string) => string) {
  return tokenParts.map(({ key, label }) => `${t(label)}: ${formatNumberLocaleString(counts[key] ?? 0)}`).join('\n')
}
