import { afterEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/dashboard'
import zh from '@/i18n/locales/zh/dashboard'
import { buildActivity, type ActivityMetric } from './activity'
import ActivityCalendar from './ActivityCalendar.vue'

enableAutoUnmount(afterEach)
afterEach(() => { vi.useRealTimers() })

function calendar(metric: ActivityMetric) {
  const { weeks } = buildActivity([], '2025-01-29', metric)
  const last = weeks[weeks.length - 1][2]!
  Object.assign(last, { requests: 12_345, total_tokens: 12_345, actual_cost: 0.125, level: 4 })
  last.value = last[metric]
  return { weeks, metric }
}

function render(locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, messages: { en, zh } })
  return mount(ActivityCalendar, {
    attachTo: document.body, props: calendar('total_tokens'), global: { plugins: [i18n] },
  })
}
const tooltip = () => document.body.querySelector('[role="tooltip"]')?.textContent

function mockViewport(view: ReturnType<typeof render>, columns: number, step: number, gap: number) {
  const port = view.get<HTMLElement>('.calendar-scroll')
  const scrollBy = vi.fn()
  port.element.style.setProperty('--gap', `${gap}px`)
  Object.defineProperties(port.element, {
    clientWidth: { value: columns * step - gap }, scrollWidth: { value: view.props('weeks').length * step - gap },
    scrollBy: { value: scrollBy },
  })
  return { port, scrollBy }
}

describe('ActivityCalendar', () => {
  it('aligns partial weeks, skips out-of-range dates and localizes both axes across New Year', () => {
    const view = render('zh')
    const days = view.findAll<HTMLButtonElement>('[data-date]')
    expect(days).toHaveLength(730)
    expect(days[0].attributes('data-date')).toBe('2023-01-31')
    expect(days[0].element.style.gridRow).toBe('3')
    expect(view.get<HTMLButtonElement>('[data-date="2024-02-05"]').element.style.gridRow).toBe('2')
    expect(view.get('[data-date="2025-01-29"]').attributes('data-level')).toBe('4')
    expect(view.get('.weekdays').text()).toBe('周一周三周五')
    const months = view.findAll('.month')
    expect(months[0].text()).toBe('2月')
    expect(months[months.length - 1].text()).toBe('2025年1月')
  })

  it('keeps the year at the right edge when January has only one day', async () => {
    const view = render()
    await view.setProps({ weeks: buildActivity([], '2025-01-01', 'total_tokens').weeks })
    expect(view.get('.month-end').text()).toBe('Jan 2025')
    expect(view.get('[tabindex="0"]').attributes('data-date')).toBe('2025-01-01')
  })

  it('pages whole weeks and moves only the tab stop once scrolling settles', async () => {
    const view = render()
    const { port, scrollBy } = mockViewport(view, 20, 16, 3)
    const tabDate = () => view.get('.day[tabindex="0"]').attributes('data-date')
    await port.trigger('scroll')
    const earlier = view.get<HTMLButtonElement>('[aria-label="Show earlier weeks"]')
    const later = view.get<HTMLButtonElement>('[aria-label="Show later weeks"]')
    expect(later.element.disabled).toBe(true)
    earlier.element.focus()
    await earlier.trigger('click')
    expect(scrollBy).toHaveBeenCalledWith({ left: -320 })
    port.element.scrollLeft = -160
    await port.trigger('scroll')
    expect(tabDate()).toBe('2025-01-29')
    port.element.scrollLeft = -320
    await port.trigger('scroll')
    await port.trigger('scrollend')
    expect(tabDate()).toBe('2024-09-11')
    expect(document.activeElement).toBe(earlier.element)
    expect(tooltip()).toBeUndefined()

    port.element.scrollLeft = port.element.clientWidth - port.element.scrollWidth
    await port.trigger('scroll')
    await port.trigger('scrollend')
    expect(tabDate()).toBe('2023-06-14')
    expect(earlier.element.disabled).toBe(true)
    expect(later.element.disabled).toBe(false)
    later.element.focus()
    await later.trigger('click')
    expect(scrollBy).toHaveBeenLastCalledWith({ left: 320 })
    port.element.scrollLeft += 320
    await port.trigger('scroll')
    await later.trigger('keydown', { key: 'Tab', shiftKey: true })
    expect(tabDate()).toBe('2023-11-01')
    expect(document.activeElement).toBe(later.element)
  })

  it('follows touch scrolling without scrollend and keeps a visible keyboard selection', async () => {
    vi.useFakeTimers()
    const view = render()
    const { port } = mockViewport(view, 12, 20, 4)
    const tabStop = () => view.get<HTMLButtonElement>('.day[tabindex="0"]')
    const previousFocus = document.activeElement
    port.element.scrollLeft = -245 // The rightmost week is clipped.
    await port.trigger('scroll')
    await vi.advanceTimersByTimeAsync(200)
    expect(view.findAll('.day[tabindex="0"]')).toHaveLength(1)
    expect(tabStop().attributes('data-date')).toBe('2024-10-30')
    expect(document.activeElement).toBe(previousFocus)

    tabStop().element.focus()
    await tabStop().trigger('keydown', { key: 'ArrowLeft' })
    port.element.scrollLeft = -260
    await port.trigger('scroll')
    await vi.advanceTimersByTimeAsync(200)
    expect(tabStop().attributes('data-date')).toBe('2024-10-23')
    expect(tabStop().element).toBe(document.activeElement)

    const sunday = view.get<HTMLButtonElement>('[data-date="2024-10-27"]')
    sunday.element.focus()
    port.element.scrollLeft = 0
    await port.trigger('scroll')
    await vi.advanceTimersByTimeAsync(200)
    expect(tabStop().attributes('data-date')).toBe('2025-01-29')
    expect(document.activeElement).toBe(sunday.element)
  })

  it('has one tab stop and moves by day or week, keeping focus in range', async () => {
    const view = render()
    const tabStop = () => view.get<HTMLButtonElement>('button[tabindex="0"]')
    expect(view.findAll('button[tabindex="0"]')).toHaveLength(1)
    expect(tabStop().attributes('data-date')).toBe('2025-01-29')
    tabStop().element.focus()
    await nextTick()
    expect(tooltip()).toContain('Wed, Jan 29, 2025')
    for (const [key, date] of [
      ['ArrowDown', '2025-01-29'], ['ArrowLeft', '2025-01-22'], ['ArrowUp', '2025-01-21'],
      ['ArrowRight', '2025-01-28'], ['ArrowDown', '2025-01-29'],
    ]) {
      await tabStop().trigger('keydown', { key })
      expect(tabStop().element).toBe(document.activeElement)
      expect(tabStop().attributes('data-date')).toBe(date)
    }
    await tabStop().trigger('keydown', { key: 'Escape' })
    expect(tooltip()).toBeUndefined()
  })

  it('pairs two-decimal Token units with exact counts, but reads the full count only once', async () => {
    const view = render('zh')
    const samples = [
      [0, '0'], [999, '999'], [1_000, '1.00K · 1,000'], [999_995, '1.00M · 999,995'],
      [1_250_000, '1.25M · 1,250,000'], [123_455_678_901, '123.46B · 123,455,678,901'],
      [1_000_000_000_000, '1.00T · 1,000,000,000,000'],
    ] as const
    const trend = samples.map(([total_tokens], i) => ({
      date: `2025-01-${23 + i}`, total_tokens, requests: 1, actual_cost: 0,
    }))
    await view.setProps({ weeks: buildActivity(trend, '2025-01-29', 'total_tokens').weeks })
    for (const [i, [count, expected]] of samples.entries()) {
      const day = view.get<HTMLButtonElement>(`[data-date="${trend[i].date}"]`)
      day.element.focus()
      await nextTick()
      expect(document.body.querySelector('[role="tooltip"] > div')?.textContent).toBe(`Token ${expected}`)
      expect(day.attributes('aria-label').split(' · ').at(-1)).toBe(`Token ${count.toLocaleString()}`)
    }
  })

  it('shows exact values on hover and tap, updates the metric and dismisses outside', async () => {
    const view = render()
    const last = view.get('[data-date="2025-01-29"]')
    await last.trigger('pointerenter', { pointerType: 'mouse' })
    expect(tooltip()).toContain('Tokens 12.35K · 12,345')
    await last.trigger('pointerleave', { pointerType: 'mouse' })
    expect(tooltip()).toBeUndefined()
    await last.trigger('click')
    expect(tooltip()).toContain('Tokens 12.35K · 12,345')
    await view.setProps(calendar('requests'))
    await last.trigger('click')
    await last.trigger('pointerleave', { pointerType: 'touch' })
    expect(tooltip()).toContain('Requests 12,345')
    expect(tooltip()).not.toContain('·')
    await view.setProps(calendar('actual_cost'))
    expect(tooltip()).toContain('Actual charge $0.13')
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    await nextTick()
    expect(tooltip()).toBeUndefined()
  })
})
