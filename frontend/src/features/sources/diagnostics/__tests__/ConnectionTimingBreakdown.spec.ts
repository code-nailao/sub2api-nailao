import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { ConnectionDetail, TimingInterval } from '../api'
import ConnectionTimingBreakdown from '../ConnectionTimingBreakdown.vue'
import { timingChart } from '../timingChart'

const intervals: TimingInterval[] = [
  { phase: 'before_routing', ms: 20 },
  { phase: 'connection', ms: 80 },
  { phase: 'wait_byte', ms: 1800 },
  { phase: 'after_visible', ms: 100 }
]
const readings: ConnectionDetail['timeline'] = [
  { stage: 'auth', ms: 8, source: 'timing' },
  { stage: 'read_body', ms: 16, source: 'timing' },
  { stage: 'connect', ms: 80, source: 'timing' },
  { stage: 'first_byte', ms: 1880, source: 'timing' },
  { stage: 'upstream', ms: 1885, source: 'timing' },
  { stage: 'forward', ms: 1980, source: 'timing' }
]

enableAutoUnmount(afterEach)
afterEach(() => document.body.replaceChildren())

function render() {
  const i18n = createI18n({ legacy: false, locale: 'zh' })
  const view = mount(ConnectionTimingBreakdown, {
    props: { intervals, readings, totalMs: 2000 },
    attachTo: document.body,
    global: { plugins: [i18n] }
  })
  return { view, i18n }
}

const tooltip = () => document.body.querySelector<HTMLElement>('[role=tooltip]')

describe('diagnostic timing rows', () => {
  it('uses one row per disjoint interval without adding overlapping values to the shares', () => {
    const chart = timingChart(intervals, readings, 2000)
    expect(chart.rows).toHaveLength(4)
    expect(chart.longest).toMatchObject({ phase: 'wait_byte', ms: 1800, share: '90%' })
    expect(chart.rows[0].related.map(point => point.stage)).toEqual(['auth', 'read_body'])
    expect(chart.segments.reduce((sum, row) => sum + row.width, 0)).toBe(100)
    expect(chart.rows[1].related).toEqual([])
    expect(chart.longest?.related.map(point => point.stage)).toEqual(['first_byte', 'upstream'])
  })

  it('shows raw readings without synthesizing percentages or a longest phase', () => {
    const chart = timingChart([], [
      { stage: 'routing', ms: null, source: null },
      { stage: 'upstream', ms: 0, source: 'timing' },
      { stage: 'forward', ms: 405, source: 'timing' }
    ])
    expect(chart.rows.map(point => point.ms)).toEqual([0, 405])
    expect(chart.rows.map(point => point.share)).toEqual([undefined, undefined])
    expect(chart.longest).toBeUndefined()
    expect(chart.segments).toEqual([])
  })

  it('preserves very short tail segments and does not round their shares to zero or one hundred', () => {
    const chart = timingChart([{ phase: 'wait_first', ms: 30000 }, { phase: 'after_first', ms: 5 }], [])
    expect(chart.rows.map(point => point.share)).toEqual(['>99.9%', '<0.1%'])
    expect(chart.rows[1].width).toBeGreaterThan(0)
  })

  it('links both hover surfaces to a single themed tooltip and dismisses it on exit', async () => {
    const { view, i18n } = render()
    expect(view.findAll('[data-timing-row]')).toHaveLength(4)
    expect(view.find('details').exists()).toBe(false)
    const row = view.get('[data-timing-row=wait_byte]')
    await row.trigger('pointerenter')
    await flushPromises()
    expect(row.attributes('aria-describedby')).toBe(tooltip()?.id)
    expect(tooltip()?.textContent).toContain('1.8 s · 1,800 ms')
    expect(tooltip()?.textContent).toContain('上游调用至首字节1.88 s')
    expect(tooltip()?.textContent).toContain('90%')
    expect(view.get('[data-phase=connection]').classes()).toContain('dimmed')
    await view.get('[data-phase=before_routing]').trigger('pointerenter')
    expect(view.get('[data-timing-row=before_routing]').classes()).toContain('selected')
    expect(document.body.querySelectorAll('[role=tooltip]')).toHaveLength(1)
    expect(tooltip()?.textContent).toContain('读取请求体16 ms')
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(tooltip()?.textContent).toContain('Authentication8 ms')
    await view.trigger('pointerleave')
    expect(tooltip()).toBeNull()
  })

  it('supports tapping, keyboard navigation and Escape before dismissing the drawer', async () => {
    const { view } = render()
    const first = view.get('[data-timing-row=before_routing]')
    await first.trigger('click')
    expect(tooltip()).not.toBeNull()
    await first.trigger('keydown', { key: 'ArrowDown' })
    expect(document.activeElement?.getAttribute('data-timing-row')).toBe('connection')
    expect(view.get('[data-timing-row=connection]').attributes('tabindex')).toBe('0')
    const escape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    document.dispatchEvent(escape)
    await flushPromises()
    expect(escape.defaultPrevented).toBe(true)
    expect(tooltip()).toBeNull()
    await view.get('[data-timing-row=connection]').trigger('click')
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    await flushPromises()
    expect(tooltip()).toBeNull()
    view.unmount()
    expect(tooltip()).toBeNull()
  })
})
