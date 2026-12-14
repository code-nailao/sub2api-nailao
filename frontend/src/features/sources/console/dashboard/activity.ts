import type { TrendDataPoint } from '@/types'

export type ActivityMetric = 'total_tokens' | 'requests' | 'actual_cost'

export interface ActivityDay {
  date: string
  value: number
  level: 0 | 1 | 2 | 3 | 4
  missing?: boolean
  requests: number
  total_tokens: number
  actual_cost: number
}

const HISTORY_DAYS = 730
const SUMMARY_DAYS = 365
const WEEK_SIZE = 7

function dateKey(day: Date) {
  return day.toISOString().slice(0, 10)
}

function firstDay(end: Date) {
  const start = new Date(end)
  start.setUTCDate(start.getUTCDate() - (HISTORY_DAYS - 1))
  return start
}

export function activityRange(today: Date, timezone?: string) {
  // The trend endpoint groups dates in the site zone. Match its day boundaries,
  // then step in UTC so DST changes never add or drop a calendar day.
  if (timezone) {
    try {
      const parts = new Intl.DateTimeFormat('en-US', { timeZone: timezone }).formatToParts(today)
      const { year, month, day } = Object.fromEntries(parts.map(p => [p.type, Number(p.value)]))
      const end = new Date(Date.UTC(year, month - 1, day))
      return { start_date: dateKey(firstDay(end)), end_date: dateKey(end), timezone }
    } catch {
      // An older client may not recognize the site's zone name.
    }
  }
  const end = new Date(Date.UTC(today.getFullYear(), today.getMonth(), today.getDate()))
  return { start_date: dateKey(firstDay(end)), end_date: dateKey(end) }
}

function calendar(endDate: string) {
  const end = new Date(`${endDate}T00:00:00Z`)
  if (!Number.isFinite(end.getTime()) || dateKey(end) !== endDate) {
    throw new RangeError('Expected a valid YYYY-MM-DD end date')
  }

  const cursor = firstDay(end)
  const offset = (cursor.getUTCDay() + 6) % WEEK_SIZE
  const weeks = Array.from({ length: Math.ceil((offset + HISTORY_DAYS) / WEEK_SIZE) },
    () => Array<ActivityDay | null>(WEEK_SIZE).fill(null))
  const days = new Map<string, ActivityDay>()
  for (let i = 0; i < HISTORY_DAYS; i++) {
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

export type ActivityPoint = Pick<TrendDataPoint, 'date' | 'requests' | 'total_tokens' | 'actual_cost'>

export function buildActivity(points: ActivityPoint[], endDate: string, metric: ActivityMetric, reportedOnly = false) {
  const { weeks, days } = calendar(endDate)
  // Only the site calendar can distinguish missing rollups from reported zeros.
  if (reportedOnly) for (const day of days.values()) day.missing = true
  // Each point is a daily snapshot. Keep the last valid reading for each field.
  for (const point of points) {
    const day = days.get(point.date)
    if (!day) continue
    if (reportedOnly) day.missing = false
    if (Number.isSafeInteger(point.requests) && point.requests >= 0) day.requests = point.requests
    if (Number.isSafeInteger(point.total_tokens) && point.total_tokens >= 0) day.total_tokens = point.total_tokens
    if (Number.isFinite(point.actual_cost) && point.actual_cost >= 0) day.actual_cost = point.actual_cost
    day.value = day[metric]
  }

  const levels = intensityScale(days.values())
  let total = 0
  let index = 0
  let streak = 0
  let longestStreak = 0
  let reportedDays = 0
  for (const day of days.values()) {
    day.level = levels.get(day.value) ?? 0
    // Extra weeks are for browsing only. The summary always uses the past year.
    if (index++ < HISTORY_DAYS - SUMMARY_DAYS) continue
    if (!day.missing) reportedDays++
    total += day.value
    if (day.requests > 0) {
      streak++
      longestStreak = Math.max(longestStreak, streak)
    } else {
      streak = 0
    }
  }

  const dailyAverage = reportedDays ? total / reportedDays : 0
  return { weeks, total, reportedDays, dailyAverage, weeklyAverage: dailyAverage * WEEK_SIZE, longestStreak }
}
