import type { ApiKey } from '@/types'

export const rateWindows = [
  { label: '5h', limit: 'rate_limit_5h', usage: 'usage_5h', reset: 'reset_5h_at' },
  { label: '1d', limit: 'rate_limit_1d', usage: 'usage_1d', reset: 'reset_1d_at' },
  { label: '7d', limit: 'rate_limit_7d', usage: 'usage_7d', reset: 'reset_7d_at' }
] as const

export function hasRateLimits(key: ApiKey) {
  return rateWindows.some(window => key[window.limit] > 0)
}

export function usageColor(used: number, limit: number, fallback: string) {
  if (used >= limit) return 'text-red-500'
  if (used >= limit * 0.8) return 'text-yellow-500'
  return fallback
}

export function progressColor(used: number, limit: number, fallback: string) {
  if (used >= limit) return 'bg-red-500'
  if (used >= limit * 0.8) return 'bg-yellow-500'
  return fallback
}

export function percentage(used: number, limit: number) {
  return Math.min((used || 0) / limit * 100, 100) + '%'
}
