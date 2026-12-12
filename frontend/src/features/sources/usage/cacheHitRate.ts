export interface PromptTokens {
  input_tokens?: number | null
  cache_creation_tokens?: number | null
  cache_read_tokens?: number | null
}

// Output tokens are outside the prompt. Missing prompt data leaves a gap in the chart.
export function cacheHitPercent(counts: PromptTokens): number | null {
  const tokens = [counts.input_tokens, counts.cache_creation_tokens, counts.cache_read_tokens]
  if (!tokens.every((value): value is number => typeof value === 'number' && Number.isFinite(value) && value >= 0)) return null
  const total = tokens[0] + tokens[1] + tokens[2]
  return Number.isFinite(total) && total > 0 ? tokens[2] / total * 100 : null
}
