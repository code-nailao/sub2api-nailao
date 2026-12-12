import { afterEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/dashboard'
import zh from '@/i18n/locales/zh/dashboard'
import { buildActivity, type ActivityMetric } from './activity'
import ActivityCalendar from './ActivityCalendar.vue'

enableAutoUnmount(afterEach)

function calendar(metric: ActivityMetric) {
  const { weeks } = buildActivity([], '2025-01-29', metric)
  const last = weeks[weeks.length - 1][2]!
  Object.assign(last, { requests: 7, total_tokens: 12345, actual_cost: 0.125, level: 4 })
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

describe('ActivityCalendar', () => {
  it('aligns partial weeks, skips out-of-range dates and localizes both axes across New Year', () => {
    const view = render('zh')
    const days = view.findAll<HTMLButtonElement>('[data-date]')
    expect(days).toHaveLength(365)
    expect(days[0].attributes('data-date')).toBe('2024-01-31')
    expect(days[0].element.style.gridRow).toBe('4')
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

  it('shows exact values on hover and tap, updates the metric and dismisses outside', async () => {
    const view = render()
    const last = view.get('[data-date="2025-01-29"]')
    await last.trigger('pointerenter', { pointerType: 'mouse' })
    expect(tooltip()).toContain('Tokens 12,345')
    await last.trigger('pointerleave', { pointerType: 'mouse' })
    expect(tooltip()).toBeUndefined()
    await view.setProps(calendar('requests'))
    await last.trigger('click')
    await last.trigger('pointerleave', { pointerType: 'touch' })
    expect(tooltip()).toContain('Requests 7')
    await view.setProps(calendar('actual_cost'))
    expect(tooltip()).toContain('Actual charge $0.13')
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    await nextTick()
    expect(tooltip()).toBeUndefined()
  })
})
