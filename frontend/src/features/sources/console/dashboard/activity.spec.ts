import { describe, expect, it } from 'vitest'
import type { TrendDataPoint } from '@/types'
import { activityRange, buildActivity, type ActivityDay, type ActivityMetric } from './activity'

function point(date: string, fields: Partial<TrendDataPoint> = {}): TrendDataPoint {
  return {
    date, requests: 1, total_tokens: 0, actual_cost: 0,
    input_tokens: 2, output_tokens: 3, cache_creation_tokens: 4, cache_read_tokens: 5, cost: 10,
    ...fields,
  }
}

function daysOf({ weeks }: ReturnType<typeof buildActivity>) {
  return weeks.flat().filter((day): day is ActivityDay => day !== null)
}

describe('activityRange', () => {
  it('uses the reporting day across midnight and falls back for an unavailable time zone', () => {
    const now = new Date('2024-12-31T16:15:00Z')
    expect(activityRange(now, 'Asia/Shanghai')).toEqual({
      start_date: '2023-01-03', end_date: '2025-01-01', timezone: 'Asia/Shanghai',
    })
    expect(activityRange(now, 'Invalid/Zone')).toEqual(activityRange(now))
  })

  it.each([
    [new Date(2024, 1, 29, 0, 15), '2022-03-02', '2024-02-29'],
    [new Date(2025, 0, 1, 23, 45), '2023-01-03', '2025-01-01'],
    [new Date(2021, 2, 13, 23, 45), '2019-03-15', '2021-03-13'],
    [new Date(2021, 10, 6, 0, 15), '2019-11-08', '2021-11-06'],
  ] as const)('includes 730 local calendar days ending on %s', (today, start, end) => {
    const original = today.getTime()
    expect(activityRange(today)).toEqual({ start_date: start, end_date: end })
    expect(today.getTime()).toBe(original)
  })
})

describe('buildActivity', () => {
  it('keeps every day across leap day, DST and New Year in Monday-first weeks', () => {
    const result = buildActivity([], '2025-01-01', 'requests')
    const { weeks } = result
    expect(weeks).toHaveLength(105)
    expect(weeks.every(week => week.length === 7)).toBe(true)
    expect(weeks[0].slice(0, 1)).toEqual([null])
    expect(weeks[104].slice(3)).toEqual([null, null, null, null])
    const days = daysOf(result)
    expect(days.map(day => day.date)).toEqual(Array.from({ length: 730 }, (_, i) =>
      new Date(Date.UTC(2023, 0, 3 + i)).toISOString().slice(0, 10)))
    expect(days.every(day => day.value === 0 && day.level === 0)).toBe(true)
    expect(weeks[60][3]).toEqual({ date: '2024-02-29', requests: 0, total_tokens: 0, actual_cost: 0, value: 0, level: 0 })
    expect(result).toMatchObject({ total: 0, dailyAverage: 0, weeklyAverage: 0, longestStreak: 0 })
  })

  it('places Sunday in the last slot without adding another week', () => {
    const { weeks } = buildActivity([], '2025-01-05', 'requests')
    expect(weeks[0].slice(0, 5)).toEqual(Array(5).fill(null))
    expect(weeks[0][5]?.date).toBe('2023-01-07')
    expect(weeks[1][0]?.date).toBe('2023-01-09')
    expect(weeks[weeks.length - 1][6]?.date).toBe('2025-01-05')
  })

  it.each<[ActivityMetric, number, number]>([
    ['requests', 3, 5],
    ['total_tokens', 71, 100],
    ['actual_cost', 0.125, 0.5],
  ])('uses the reported %s at both inclusive bounds and averages over the annual summary period', (metric, last, total) => {
    const result = buildActivity([
      point('2024-12-30', { requests: 3, total_tokens: 71, actual_cost: 0.125 }),
      point('2024-01-01', { requests: 2, total_tokens: 29, actual_cost: 0.375 }),
    ], '2024-12-30', metric)
    expect(result.weeks[53][0]?.date).toBe('2024-01-01')
    expect(result.weeks[105][0]).toMatchObject({
      date: '2024-12-30', requests: 3, total_tokens: 71, actual_cost: 0.125, value: last,
    })
    expect(result.weeks[105].slice(1)).toEqual(Array(6).fill(null))
    expect(result.total).toBe(total)
    expect(result.dailyAverage).toBeCloseTo(total / 365, 12)
    expect(result.weeklyAverage).toBeCloseTo(total * 7 / 365, 12)
    expect(result.longestStreak).toBe(1)
  })

  it('shows older activity without changing the most recent year of totals and streaks', () => {
    const data = buildActivity([
      point('2022-12-31'), point('2023-01-01'), point('2023-12-30'), point('2023-12-31'),
      point('2024-01-01'), point('2024-01-02'), point('2024-12-31'),
    ], '2024-12-30', 'requests')
    expect(daysOf(data)[0]).toMatchObject({ date: '2023-01-01', value: 1, level: 4 })
    expect(data).toMatchObject({ total: 2, longestStreak: 2, dailyAverage: 2 / 365 })
  })

  it('counts requests in calendar order across weeks and years, breaking on zero or missing days', () => {
    const result = buildActivity([
      point('2024-01-04'), point('2024-01-02'), point('2023-12-30'), point('2024-01-06'),
      point('2024-01-03', { requests: 0, total_tokens: 50 }), point('2024-01-01'), point('2023-12-31'),
    ], '2024-01-06', 'total_tokens')
    expect(result).toMatchObject({ longestStreak: 4, total: 50 })
  })

  it('counts a daily snapshot once, ignoring out-of-window and malformed dates', () => {
    const latest = point('2024-12-30', { requests: 2, total_tokens: 8, actual_cost: 0.25 })
    const result = buildActivity([
      point('2023-12-31'), point('2024-12-31'), point('2024-02-30'), point('2024-2-3'),
      point('2024-12-30T00:00:00Z'), point('2024-12-30', { requests: 4 }), latest, latest,
    ], '2024-12-30', 'requests')
    expect(result).toMatchObject({ total: 2, longestStreak: 1 })
    expect(result.weeks[105][0]).toMatchObject({ requests: 2, total_tokens: 8, actual_cost: 0.25, level: 4 })
  })

  it('ignores invalid fields independently and preserves the last valid reading, including zero', () => {
    const result = buildActivity([
      point('2024-06-01', { requests: 2, total_tokens: 8, actual_cost: 0.25 }),
      point('2024-06-01', { requests: 0, total_tokens: NaN, actual_cost: Infinity }),
      point('2024-06-02', { requests: -1, total_tokens: Infinity, actual_cost: -1 }),
      point('2024-06-03', { requests: NaN, total_tokens: -1, actual_cost: NaN }),
      point('2024-06-04', { requests: 0.5, total_tokens: 1.5, actual_cost: 0.125 }),
    ], '2024-06-04', 'actual_cost')
    expect(daysOf(result).slice(-4).map(day => [day.requests, day.total_tokens, day.actual_cost, day.level]))
      .toEqual([[0, 8, 0.25, 4], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0.125, 1]])
    expect(result).toMatchObject({ total: 0.375, longestStreak: 0 })
  })

  it('ranks tied and long-tailed values without letting an outlier flatten the small values', () => {
    const points = [0, 0.25, 0.125, 0.125, 0.5, 1_000_000].map((actual_cost, i) =>
      point(`2024-04-0${i + 1}`, { actual_cost }))
    const result = buildActivity(points, '2024-04-06', 'actual_cost')
    expect(daysOf(result).slice(-6).map(day => day.level)).toEqual([0, 2, 1, 1, 3, 4])
  })

  it('rejects an impossible end date instead of rolling it into another month', () => {
    expect(() => buildActivity([], '2025-02-29', 'requests')).toThrow(RangeError)
  })
})
