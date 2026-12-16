/**
 * Structure contracts: channel-monitor-v2 + studio shells must use project
 * design-system utility classes rather than isolated flat RGB skins.
 */
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const root = resolve(__dirname, '../../..')

function read(rel: string) {
  return readFileSync(resolve(root, rel), 'utf8')
}

describe('channel-monitor-v2 design system structure', () => {
  it('user ChannelStatus V2 shell uses page-header, card, btn, tabs utilities', () => {
    // Route wrapper may switch V1/V2; design chrome lives on the V2 implementation.
    const src = read('views/user/ChannelStatusV2View.vue')
    expect(src).toContain('page-header')
    expect(src).toContain('page-title')
    expect(src).toContain('class="card')
    expect(src).toContain('btn btn-secondary')
    expect(src).toContain('class="tab')
    expect(src).toContain('tab-active')
    expect(src).toContain('badge badge-warning')
    // Compact single-row toolbar
    expect(src).toContain('monitor-toolbar')
    expect(src).toContain('clearFilters')
    expect(src).toContain('healthModeOptions')
    expect(src).toContain("'cache'")
    // Panel and toolbar icon follow the site's separate panel/control radii.
    expect(src).toContain('class="card sticky top-0 z-20 border-0!"')
    expect(src).toContain('rounded-[var(--su-control-radius)] bg-teal-50 text-teal-600')
    expect(src).toContain('dark:text-teal-300')
    expect(src).toContain('btn-icon size-8')
    expect(src).toContain('page-description mt-1.5 flex h-4')
    expect(src).not.toContain('rounded-3xl')
    const surfaces = read('features/sources/console/console.css')
    expect(surfaces).toMatch(/main :is\(\.card,[^{]+\{[^}]*border-radius: var\(--console-radius-card\)/)
    expect(surfaces).toContain('border-color: var(--console-line)')
    // Overview-first KPI strip before primary viz
    expect(src.indexOf('summaryAria')).toBeLessThan(src.indexOf('MonitorTrendChart'))
    // No page-level fixed min-width that forces viewport horizontal scroll
    expect(src).not.toMatch(/min-width:\s*980px/)
    expect(src).not.toMatch(/min-w-\[980px\]/)
    // Dense tables scroll internally
    expect(src).toMatch(/max-h-\[min\(52vh/)
    expect(src).toContain('overflow-auto')
    // Trend view toggle (pulse matrix / line chart) + default platform/group dimension
    expect(src).toContain("trendView")
    expect(src).toContain("'platform_group'")
    expect(src).toContain('MonitorTrendChart')
  })

  it('RelayPulseMatrix uses card chrome, matrix scroll, and hover tooltips (no click modal)', () => {
    const src = read('features/channel-monitor-v2/RelayPulseMatrix.vue')
    expect(src).toContain('class="card')
    expect(src).toContain('card-header')
    expect(src).toContain('card-body')
    expect(src).toContain('matrix-scroll')
    expect(src).toMatch(/max-h-\[min\(42vh/)
    expect(src).toContain('overflow-auto')
    expect(src).toContain('pulse-tooltip')
    expect(src).toContain('rounded-3xl')
    expect(src).toContain('ring-1 ring-gray-900/5')
    expect(src).not.toContain('modal-overlay')
    expect(src).not.toContain('modal-content')
  })

  it('MetricCell composes the shared console summary and keeps health states', () => {
    const src = read('features/channel-monitor-v2/MetricCell.vue')
    expect(src).toContain('@/features/sources/console/metrics/MetricCell.vue')
    expect(src).toContain('stateClass')
    expect(read('views/user/ChannelStatusV2View.vue')).toContain('<MetricGrid')
  })

  it('MonitorTrendChart uses Ops chart shell tokens', () => {
    const src = read('features/channel-monitor-v2/MonitorTrendChart.vue')
    expect(src).toContain('class="card')
    expect(src).toContain('rounded-3xl')
    expect(src).toContain('ring-1 ring-gray-900/5')
    expect(src).toContain('EmptyState')
    expect(src).toContain('min-h-[360px]')
  })

  it('FilterMultiSelect uses rounded-xl input chrome and dropdown utility', () => {
    const src = read('features/channel-monitor-v2/FilterMultiSelect.vue')
    expect(src).toContain('rounded-xl')
    expect(src).toContain('dropdown')
    expect(src).toContain('dropdown-item')
  })

  it('MonitorSettingsPanel uses page-header, card, btn-primary, tabs', () => {
    const src = read('features/channel-monitor-v2/MonitorSettingsPanel.vue')
    expect(src).toContain('page-header')
    expect(src).toContain('btn btn-primary')
    expect(src).toContain('class="card')
    expect(src).toContain('tab-active')
    expect(src).toMatch(/max-h-\[min\(40vh/)
  })

  it('admin ChannelMonitorView V2 tab chrome uses project tabs', () => {
    const src = read('views/admin/ChannelMonitorView.vue')
    expect(src).toContain('page-header')
    expect(src).toContain('page-title')
    expect(src).toContain('class="tabs')
    expect(src).toContain('tab-active')
    expect(src).toContain('MonitorSettingsPanel')
  })

  it('aligns the admin header and V2 cards without relying on page-header margins', () => {
    const view = read('views/admin/ChannelMonitorView.vue')
    const panel = read('features/channel-monitor-v2/MonitorSettingsPanel.vue')
    for (const source of [view, panel]) {
      const stack = source.match(/<(?:div|section) class="([^"]+)"/)?.[1] ?? ''
      expect(stack.split(' ')).toEqual(expect.arrayContaining(['flex', 'flex-col', 'w-full', 'min-w-0', 'gap-4', 'sm:gap-5']))
      expect(stack).not.toMatch(/max-w-|px-|space-y-/)
      expect(source).toMatch(/<header class="card page-header [^"]*p-4 [^"]*sm:p-6"/)
    }
    expect(panel).not.toMatch(/rounded-(?:2|3)?xl|!border-0|dark:!bg-/)
    expect(panel).toContain('rounded-[var(--su-panel-radius)]')
  })
})
