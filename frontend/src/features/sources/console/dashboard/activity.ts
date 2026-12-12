import type { TrendDataPoint } from '@/types'

export type ActivityMetric = 'total_tokens' | 'requests' | 'actual_cost'

export interface ActivityDay {
  date: string
  value: number
  level: 0 | 1 | 2 | 3 | 4
  requests: number
  total_tokens: number
  actual_cost: number
}

const DAY_COUNT = 365
const WEEK_SIZE = 7

function dateKey(day: Date) {
  return day.toISOString().slice(0, 10)
}

function firstDay(end: Date) {
  const start = new Date(end)
  start.setUTCDate(start.getUTCDate() - (DAY_COUNT - 1))
  return start
}

export function activityRange(today: Date) {
  // Preserve the local calendar date, then use UTC fields to step through DST changes.
  const end = new Date(0)
  end.setUTCFullYear(today.getFullYear(), today.getMonth(), today.getDate())
  return { start_date: dateKey(firstDay(end)), end_date: dateKey(end) }
}

function calendar(endDate: string) {
  const end = new Date(`${endDate}T00:00:00Z`)
  if (!Number.isFinite(end.getTime()) || dateKey(end) !== endDate) {
    throw new RangeError('Expected a valid YYYY-MM-DD end date')
  }

  const cursor = firstDay(end)
  const offset = (cursor.getUTCDay() + 6) % WEEK_SIZE
  const weeks = Array.from({ length: Math.ceil((offset + DAY_COUNT) / WEEK_SIZE) },
    () => Array<ActivityDay | null>(WEEK_SIZE).fill(null))
  const days = new Map<string, ActivityDay>()
  for (let i = 0; i < DAY_COUNT; i++) {
    const date = dateKey(cursor)
    const day: ActivityDay = { date, value: 0, level: 0, requests: 0, total_tokens: 0, actual_cost: 0 }
    days.set(date, day)
    const slot = offset + i
    weeks[Math.floor(slot / WEEK_SIZE)][slot % WEEK_SIZE] = day
    cursor.setUTCDate(cursor.getUTCDate() + 1)
  }
  return { weeks, days }
}

function intensityScale(days: Iterable<ActivityDay>) {
  // Rank distinct positive values so ties share a color and outliers cannot flatten the scale.
  const values = [...new Set(Array.from(days, day => day.value))].filter(n => n > 0).sort((a, b) => a - b)
  const levels = [1, 2, 3, 4] as const
  return new Map(values.map((value, index) => {
    const rank = values.length === 1 ? 1 : index / (values.length - 1)
    return [value, levels[Math.round(rank * (levels.length - 1))]]
  }))
}

export function buildActivity(points: TrendDataPoint[], endDate: string, metric: ActivityMetric) {
  const { weeks, days } = calendar(endDate)
  // Each point is a daily snapshot. Keep the last valid reading for each field.
  for (const point of points) {
    const day = days.get(point.date)
    if (!day) continue
    if (Number.isSafeInteger(point.requests) && point.requests >= 0) day.requests = point.requests
    if (Number.isSafeInteger(point.total_tokens) && point.total_tokens >= 0) day.total_tokens = point.total_tokens
    if (Number.isFinite(point.actual_cost) && point.actual_cost >= 0) day.actual_cost = point.actual_cost
    day.value = day[metric]
  }

  const levels = intensityScale(days.values())
  let total = 0
  let activeDays = 0
  let streak = 0
  let longestStreak = 0
  for (const day of days.values()) {
    day.level = levels.get(day.value) ?? 0
    total += day.value
    if (day.requests > 0) {
      activeDays++
      streak++
      longestStreak = Math.max(longestStreak, streak)
    } else {
      streak = 0
    }
  }

  const dailyAverage = total / DAY_COUNT
  return { weeks, total, dailyAverage, weeklyAverage: dailyAverage * WEEK_SIZE, longestStreak, activeDays }
}
