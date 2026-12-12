import { formatNumberLocaleString } from '@/utils/format'

// These are the four disjoint parts of total_tokens. Cache TTL fields are subtotals.
export const tokenParts = [
  { key: 'input_tokens', label: 'dashboard.input', light: '#2563eb', dark: '#60a5fa' },
  { key: 'output_tokens', label: 'dashboard.output', light: '#059669', dark: '#34d399' },
  { key: 'cache_creation_tokens', label: 'dashboard.cacheWrite', light: '#b45309', dark: '#fbbf24' },
  { key: 'cache_read_tokens', label: 'usage.cacheReadTokensLabel', light: '#0891b2', dark: '#22d3ee' },
] as const

export type TokenPart = typeof tokenParts[number]['key']
type TokenCounts = Partial<Record<TokenPart, number>>

export function totalTokens(counts: TokenCounts) {
  return tokenParts.reduce((sum, { key }) => sum + (counts[key] ?? 0), 0)
}

export function tokenBreakdown(counts: TokenCounts, t: (label: string) => string) {
  return tokenParts.map(({ key, label }) => `${t(label)}: ${formatNumberLocaleString(counts[key] ?? 0)}`).join('\n')
}
