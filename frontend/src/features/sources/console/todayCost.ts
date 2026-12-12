import { usageAPI } from '@/api/usage'

// AppLayout remounts on navigation. Share only the current user's daily subtotal,
// including in-flight reads, without loading their full dashboard history.
let last: { userId: number; balance: number; date: string; until: number; result: Promise<number | undefined> } | undefined

export function readTodayCost(userId: number, balance: number) {
  const now = new Date()
  const date = now.toDateString()
  if (last && last.userId === userId && last.balance === balance && last.date === date && last.until > now.getTime()) {
    return last.result
  }
  const result = usageAPI.getStats('today')
    .then(stats => Number.isFinite(stats.total_actual_cost) ? stats.total_actual_cost : undefined)
    .catch(() => undefined)
  last = { userId, balance, date, until: now.getTime() + 60_000, result }
  return result
}
