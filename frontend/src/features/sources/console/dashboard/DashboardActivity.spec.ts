import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, shallowRef } from 'vue'
import { consolePageKey, type ConsolePage } from '../consoleShell'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { usageAPI, type TrendResponse } from '@/api/usage'
import enCommon from '@/i18n/locales/en/common'
import en from '@/i18n/locales/en/dashboard'
import admin from '@/i18n/locales/en/admin/overview'
import type { TrendDataPoint } from '@/types'
import type { ActivityMetric } from './activity'
import DashboardActivity from './DashboardActivity.vue'

const settings = vi.hoisted(() => ({ server_timezone: '', id: 1 }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: settings }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: settings }) }))
vi.mock('@/api/usage', () => ({ usageAPI: { getDashboardTrend: vi.fn() } }))
const getTrend = vi.mocked(usageAPI.getDashboardTrend)
const range = { start_date: '2023-01-03', end_date: '2025-01-01', granularity: 'day' } as const
const today = `[data-date="${range.end_date}"]`
const labels = en.dashboard

function point(date: string, total_tokens: number, requests: number, actual_cost: number): TrendDataPoint {
  return {
    date, total_tokens, requests, actual_cost, cost: 10,
    input_tokens: total_tokens, output_tokens: 0, cache_creation_tokens: 0, cache_read_tokens: 0,
  }
}

const initial = { ...range, trend: [point('2024-12-31', 250, 6, 0.01), point(range.end_date, 480, 2, 0.126)] }
const updated = { ...range, trend: [point(range.end_date, 90, 3, 0)] }

function deferTrend() {
  let resolve!: (value: TrendResponse) => void
  getTrend.mockReturnValueOnce(new Promise<TrendResponse>(done => { resolve = done }))
  return resolve
}

function render(metric: ActivityMetric = 'total_tokens', site?: (signal: AbortSignal) => Promise<TrendResponse>, layout = shallowRef<ConsolePage>()) {
  // Exercise VueUse's real observe/stop lifecycle. Disconnected panels receive no further entries.
  let notify: ((visible: boolean) => void) | undefined
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private callback: (entries: { target: Element; isIntersecting: boolean }[]) => void) {}
    observe(target: Element) { notify = isIntersecting => this.callback([{ target, isIntersecting }]) }
    disconnect() { notify = undefined }
  })
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: { ...enCommon, ...en, admin } } })
  const view = mount(DashboardActivity, { props: { metric, refresh: 0, site }, global: { plugins: [i18n], provide: { [consolePageKey]: layout } } })
  async function setVisible(visible: boolean) {
    await nextTick()
    notify?.(visible)
    await flushPromises()
  }
  return { view, setVisible }
}

function stat(view: VueWrapper, label: string) {
  const index = view.findAll('dt').findIndex(term => term.text() === label)
  expect(index, `Missing summary: ${label}`).toBeGreaterThanOrEqual(0)
  return view.findAll('dd')[index]
}

function expectPlaceholders(view: VueWrapper) {
  expect(view.findAll('[data-date]')).toHaveLength(730)
  expect(view.get(today).element.closest('[aria-hidden="true"]')).not.toBeNull()
  expect(view.findAll('dd .console-placeholder')).toHaveLength(4)
  expect(view.findAll('dd[aria-hidden="true"]').map(value => value.text())).toEqual(['', '', '', ''])
  expect(view.text()).not.toContain(enCommon.common.loading)
}

function expectTokens(view: VueWrapper, daily: number, total: number) {
  const cell = view.get(today)
  expect(cell.element.closest('[aria-hidden="true"]')).toBeNull()
  expect(view.find('dd .console-placeholder').exists()).toBe(false)
  expect(cell.attributes('aria-label')).toMatch(new RegExp(`Tokens ${daily}$`))
  expect(stat(view, labels.activityTotal).text()).toBe(String(total))
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2025, 0, 1, 0, 15))
  settings.server_timezone = ''
  settings.id = 1
  getTrend.mockReset()
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('DashboardActivity', () => {
  it('回访先显示日历，可见后才刷新，失败保留上次成功数据并能手动重试', async () => {
    const page = shallowRef<ConsolePage>()
    getTrend.mockResolvedValueOnce(initial).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(updated)
    const first = render('total_tokens', undefined, page)
    await first.setVisible(true)
    first.view.unmount()
    const { view, setVisible } = render('total_tokens', undefined, page)
    expectTokens(view, 480, 730)
    await view.setProps({ refresh: 1 })
    expect(getTrend).toHaveBeenCalledOnce()
    await setVisible(true)
    expectTokens(view, 480, 730)
    expect(view.get('[role="alert"]').text()).toContain(labels.showingPrevious)
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expectTokens(view, 90, 90)
    expect(getTrend).toHaveBeenCalledTimes(3)
  })

  it.each(['session', 'account', 'timezone', 'day', 'expired'])('does not reuse another activity scope (%s)', async change => {
    const page = shallowRef<ConsolePage>()
    settings.server_timezone = 'UTC'
    vi.setSystemTime(new Date('2025-01-01T12:00:00Z'))
    getTrend.mockResolvedValueOnce(initial)
    const first = render('total_tokens', undefined, page)
    await first.setVisible(true)
    expectTokens(first.view, 480, 730)
    first.view.unmount()
    if (change === 'account') settings.id++
    if (change === 'timezone') settings.server_timezone = 'Asia/Shanghai'
    if (change === 'day') vi.setSystemTime(new Date('2025-01-02T12:00:00Z'))
    if (change === 'expired') vi.setSystemTime(Date.now() + 300_000)
    const next = render('total_tokens', undefined, change === 'session' ? undefined : page)
    expect(next.view.findAll('dd .console-placeholder')).toHaveLength(4)
  })

  it('aborts pending activity on unmount and skips late cache writes', async () => {
    const page = shallowRef<ConsolePage>()
    const finish = deferTrend()
    const first = render('total_tokens', undefined, page)
    await first.setVisible(true)
    const signal = getTrend.mock.calls[0][1]
    first.view.unmount()
    expect(signal?.aborted).toBe(true)
    finish(initial)
    await flushPromises()
    const next = render('total_tokens', undefined, page)
    expectPlaceholders(next.view)
  })

  it('defers the site calendar, respects the server day and redraws each metric from one daily series', async () => {
    const site = vi.fn().mockResolvedValue({ ...initial, end_date: '2024-12-31' })
    const { view, setVisible } = render('total_tokens', site)
    await setVisible(false)
    expect(view.find('.activity-reserved').exists()).toBe(true)
    expect(view.find('[data-date]').exists()).toBe(false)
    expect(site).not.toHaveBeenCalled()
    await setVisible(true)
    expect(view.findAll('[data-date]')).toHaveLength(730)
    expect(view.findAll('[data-date]').at(-1)?.attributes('data-date')).toBe('2024-12-31')
    expect(view.get('h2').text()).toBe(admin.dashboard.siteActivity)
    expect(stat(view, labels.activityTotal).text()).toBe('250')
    expect(stat(view, labels.dailyAverage).text()).toBe('250')
    expect(view.get('[data-date="2024-12-30"]').attributes('aria-label')).toContain(admin.dashboard.siteActivityMissing)
    const choices = view.findAll('.activity-controls button')
    await choices[1].trigger('click')
    expect(view.emitted('update:metric')).toEqual([['requests']])
    await view.setProps({ metric: 'requests' })
    expect(stat(view, labels.activityTotal).text()).toBe('6')
    await view.setProps({ metric: 'actual_cost' })
    expect(stat(view, labels.activityTotal).text()).toBe('$0.01')
    expect(site).toHaveBeenCalledOnce()
    expect(getTrend).not.toHaveBeenCalled()
  })

  it('keeps a reported zero distinct from an unreported site day', async () => {
    const site = vi.fn().mockResolvedValue({ ...range, trend: [point(range.end_date, 0, 0, 0)] })
    const { view, setVisible } = render('total_tokens', site)
    await setVisible(true)
    expect(view.get(today).attributes('aria-label')).toMatch(/Tokens 0$/)
    expect(view.get('[data-date="2024-12-31"]').attributes('aria-label')).toContain(admin.dashboard.siteActivityMissing)
    expect(stat(view, labels.activityTotal).text()).toBe('0')
    expect(stat(view, labels.dailyAverage).text()).toBe('0')
  })

  it('shows unavailable and empty rollups separately, without fetching personal data or falling back to logs', async () => {
    const site = vi.fn().mockRejectedValueOnce(new Error('disabled')).mockResolvedValueOnce({ ...range, trend: [] })
    const { view, setVisible } = render('total_tokens', site)
    await setVisible(true)
    expect(view.find('.activity-body').exists()).toBe(false)
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(view.get('[role="status"]').text()).toBe(admin.dashboard.siteActivityEmpty)
    expect(view.find('[data-date]').exists()).toBe(false)
    expect(getTrend).not.toHaveBeenCalled()
  })

  it('cancels a slow aggregate read when leaving the admin dashboard', async () => {
    const site = vi.fn().mockReturnValue(new Promise(() => {}))
    const { view, setVisible } = render('total_tokens', site)
    await setVisible(true)
    const signal = site.mock.calls[0][0]
    expect(signal.aborted).toBe(false)
    view.unmount()
    expect(signal.aborted).toBe(true)
    expect(getTrend).not.toHaveBeenCalled()
  })

  it('进入可见区前和首请求期间保留点阵与摘要占位，重复可见只查一次含当天的 730 天日数据', async () => {
    const finishLoad = deferTrend()
    const { view, setVisible } = render()
    await setVisible(false)
    await view.setProps({ refresh: 1 })
    expect(getTrend).not.toHaveBeenCalled()
    expectPlaceholders(view)

    await setVisible(true)
    expect(getTrend).toHaveBeenCalledWith(range, expect.any(AbortSignal))
    expect(view.attributes('aria-busy')).toBe('true')
    expectPlaceholders(view)
    await view.setProps({ refresh: 2 })
    expect(getTrend).toHaveBeenCalledOnce()

    finishLoad(initial)
    await flushPromises()
    expect(view.attributes('aria-busy')).toBe('false')
    expectTokens(view, 480, 730)
    await setVisible(false)
    await setVisible(true)
    expect(getTrend).toHaveBeenCalledOnce()
  })

  it('aligns the query, annual summary and latest cell with the site day across time zones', async () => {
    settings.server_timezone = 'America/Los_Angeles'
    vi.setSystemTime(new Date('2025-01-01T05:00:00Z'))
    getTrend.mockResolvedValueOnce({ ...range, trend: [
      point('2024-01-01', 80, 1, 0), point('2024-01-02', 1, 1, 0),
      point('2024-12-31', 10, 1, 0), point('2025-01-01', 90, 1, 0),
    ] })
    const { view, setVisible } = render()
    await setVisible(true)
    expect(getTrend).toHaveBeenCalledWith({
      start_date: '2023-01-02', end_date: '2024-12-31', timezone: settings.server_timezone, granularity: 'day',
    }, expect.any(AbortSignal))
    expect(view.findAll('[data-date]').at(-1)?.attributes('data-date')).toBe('2024-12-31')
    expect(stat(view, labels.activityTotal).text()).toBe('11')
    expect(getTrend).toHaveBeenCalledOnce()
  })

  it('uses the same five color steps for the legend and calendar', async () => {
    getTrend.mockResolvedValueOnce(initial)
    const { view, setVisible } = render()
    await setVisible(true)
    expect(view.findAll('.activity-footer i').map(item => item.attributes('style'))).toEqual(
      [0, 1, 2, 3, 4].map(level => `background: var(--activity-${level});`),
    )
    expect(view.get(today).attributes('style')).toContain('var(--activity-4)')
  })

  it('keeps the two date windows in the information popover only', async () => {
    getTrend.mockResolvedValueOnce(initial)
    const { view, setVisible } = render()
    await setVisible(true)
    expect(view.text()).not.toContain('365 days')
    expect(view.text()).not.toContain('active days')
    const toggle = view.get(`[aria-label="${labels.activityInfo}"]`)
    await toggle.trigger('click')
    expect(view.text()).toContain('365 days')
    expect(view.text()).toContain('730 days')
    await toggle.trigger('keydown', { key: 'Escape' })
    expect(view.text()).not.toContain('365 days')
  })

  it('在 Token、请求和实际消费之间切换时，点阵和摘要复用同一份日数据', async () => {
    getTrend.mockResolvedValueOnce(initial)
    const { view, setVisible } = render()
    await setVisible(true)
    expectTokens(view, 480, 730)
    expect(stat(view, labels.dailyAverage).text()).toBe('2')
    expect(stat(view, labels.weeklyAverage).text()).toBe('14')
    const tokenLevel = view.get(today).attributes('data-level')

    await view.setProps({ metric: 'requests' })
    expect(view.get(today).attributes('aria-label')).toMatch(/Requests 2$/)
    expect(view.get(today).attributes('data-level')).not.toBe(tokenLevel)
    expect(stat(view, labels.activityTotal).text()).toBe('8')

    await view.setProps({ metric: 'actual_cost' })
    expect(view.get(today).attributes('aria-label')).toMatch(/Actual charge \$0\.13$/)
    expect(stat(view, labels.activityTotal).text()).toBe('$0.14')
    expect(stat(view, labels.longestStreak).text()).toBe('2 days')
    expect(view.text()).not.toContain('active days')
    await view.setProps({ metric: 'total_tokens' })
    expectTokens(view, 480, 730)
    expect(getTrend).toHaveBeenCalledOnce()
  })

  it('消费摘要和每日提示统一显示两位小数，区分免费、不足一美分和刚好一美分', async () => {
    getTrend.mockResolvedValueOnce({ ...range, trend: [
      point('2024-12-29', 10, 1, 0), point('2024-12-30', 20, 1, 0.009),
      point('2024-12-31', 30, 1, 0.01), point(range.end_date, 40, 1, 1.2355),
    ] })
    const { view, setVisible } = render('actual_cost')
    await setVisible(true)
    // Sum the raw values (1.2545) before rounding for display.
    for (const [label, amount] of [
      [labels.dailyAverage, '<$0.01'], [labels.weeklyAverage, '$0.02'], [labels.activityTotal, '$1.25'],
    ]) {
      const value = stat(view, label)
      expect(value.text()).toBe(amount)
      expect(value.attributes('title')).toBe(`Actual charge ${amount}`)
    }
    for (const [date, amount] of [
      ['2024-12-29', '$0.00'], ['2024-12-30', '<$0.01'], ['2024-12-31', '$0.01'], [range.end_date, '$1.24'],
    ]) {
      const day = view.get(`[data-date="${date}"]`)
      await day.trigger('pointerenter', { pointerType: 'mouse' })
      expect(day.attributes('aria-label')?.match(/<?\$[\d.,]+/)?.[0]).toBe(amount)
      const tooltip = document.body.querySelector('[role="tooltip"]')
      expect(tooltip?.textContent?.match(/<?\$[\d.,]+/)?.[0]).toBe(amount)
      await day.trigger('pointerleave', { pointerType: 'mouse' })
    }
  })

  it('空结果的消费摘要为零，刷新后极小的非零消费仍可区分', async () => {
    getTrend.mockResolvedValueOnce({ ...range, trend: [] })
      .mockResolvedValueOnce({ ...range, trend: [point(range.end_date, 1, 1, 0.0000001)] })
    const { view, setVisible } = render('actual_cost')
    const amounts = () => [labels.dailyAverage, labels.weeklyAverage, labels.activityTotal]
      .map(label => stat(view, label).text())
    await setVisible(true)
    expect(amounts()).toEqual(['$0.00', '$0.00', '$0.00'])
    await view.setProps({ refresh: 1 })
    await flushPromises()
    expect(amounts()).toEqual(['<$0.01', '<$0.01', '<$0.01'])
  })

  it('手动刷新时保留原点阵和摘要，响应到达后才换成新数据', async () => {
    getTrend.mockResolvedValueOnce(initial)
    const { view, setVisible } = render()
    await setVisible(true)
    const finishLoad = deferTrend()
    await view.setProps({ refresh: 1 })
    expect(view.attributes('aria-busy')).toBe('true')
    await view.setProps({ refresh: 2 })
    expect(view.findAll('[data-date]')).toHaveLength(730)
    expectTokens(view, 480, 730)
    expect(getTrend).toHaveBeenCalledTimes(2)
    expect(getTrend).toHaveBeenLastCalledWith(range, expect.any(AbortSignal))
    finishLoad(updated)
    await flushPromises()
    expectTokens(view, 90, 90)
    expect(stat(view, labels.longestStreak).text()).toBe('1 day')
    expect(view.get('[data-date="2024-12-31"]').attributes('aria-label')).toMatch(/Tokens 0$/)
  })

  it('首次失败可点击重试，无旧数据时重试期间仍显示占位', async () => {
    getTrend.mockRejectedValueOnce(new Error('offline'))
    const { view, setVisible } = render()
    await setVisible(true)
    const alert = view.get('[role="alert"]')
    expect(alert.classes()).toContain('absolute')
    expect(alert.text()).toContain(labels.activityFailed)
    expect(alert.text()).not.toContain(labels.showingPrevious)
    const finishRetry = deferTrend()
    await alert.get('button').trigger('click')
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expectPlaceholders(view)
    expect(getTrend).toHaveBeenCalledTimes(2)
    finishRetry(initial)
    await flushPromises()
    expectTokens(view, 480, 730)
  })

  it('刷新失败明确提示保留旧数据，点击重试成功后更新点阵和摘要', async () => {
    getTrend.mockResolvedValueOnce(initial).mockRejectedValueOnce(new Error('offline'))
    const { view, setVisible } = render()
    await setVisible(true)
    await view.setProps({ refresh: 1 })
    await flushPromises()
    const alert = view.get('[role="alert"]')
    expect(alert.classes()).toContain('dashboard-notice')
    expect(alert.element.parentElement?.querySelector('h2')).not.toBeNull()
    expect(alert.get('button').attributes('aria-label')).toContain(labels.activityFailed)
    expect(alert.text()).toContain(labels.showingPrevious)
    expectTokens(view, 480, 730)
    const finishRetry = deferTrend()
    await alert.get('button').trigger('click')
    expectTokens(view, 480, 730)
    expect(getTrend).toHaveBeenCalledTimes(3)
    finishRetry(updated)
    await flushPromises()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expectTokens(view, 90, 90)
  })
})
