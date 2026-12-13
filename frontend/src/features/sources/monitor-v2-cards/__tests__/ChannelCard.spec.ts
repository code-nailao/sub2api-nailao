import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { parse as parseStyle } from 'postcss'
import { parse as parseComponent } from 'vue/compiler-sfc'
import ChannelCard from '../ChannelCard.vue'
import cardSource from '../ChannelCard.vue?raw'
import boardSource from '../ChannelCardBoard.vue?raw'
import { health, metric, row } from './fixtures'

vi.mock('vue-i18n', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }) }))
const wrappers: ReturnType<typeof mount>[] = []
afterEach(() => wrappers.splice(0).forEach(w => w.unmount()))
function timeline(count: number) {
  return Array.from({ length: count }, (_, i) => ({ bucket_start: new Date(Date.UTC(2026, 10, 17, 0, i * 5)).toISOString(), metrics: metric(), health: health() }))
}

describe('channel card console theme', () => {
  // Include dark-mode overrides so they cannot silently replace the shared surface.
  function colors(source: string, selector: RegExp, property: RegExp) {
    const css = parseComponent(source).descriptor.styles[0].content
    const values = new Set<string>()
    parseStyle(css).walkRules(rule => {
      if (!rule.selectors.some(name => selector.test(name))) return
      rule.walkDecls(property, decl => { values.add(decl.value) })
    })
    return [...values]
  }

  it('uses the same console surface and border for the three metrics and bucket details', () => {
    const tile = /\.channel-metrics\s*>\s*div$/
    expect(colors(cardSource, tile, /^background(-color)?$/)).toEqual(['var(--console-soft)'])
    expect(colors(cardSource, tile, /^border(-color)?$/)).toEqual(['1px solid var(--console-line)'])
  })

  it('keeps the rate badge and category selection in the console palette', () => {
    expect(colors(cardSource, /\.rate-tag$/, /^background(-color)?$/)).toEqual(['var(--console-soft)'])
    expect(colors(boardSource, /\.category-tab\.selected$/, /^background(-color)?$/)).toEqual(['var(--console-selected)'])
  })
})

describe('channel card keyboard timeline', () => {
  it('keeps one tab stop after switching from a longer to a shorter time window', async () => {
    const currentRow = { ...row(1), buckets: timeline(30) }
    const wrapper = mount(ChannelCard, { props: { row: currentRow, category: 'openai', coverage: null }, global: { stubs: { BaseDialog: true } } })
    wrappers.push(wrapper)
    await wrapper.findAll('.timeline-target')[29].trigger('focus')
    expect(wrapper.findAll('.timeline-target')[29].attributes('tabindex')).toBe('0')
    await wrapper.setProps({ row: { ...currentRow, buckets: timeline(18) } })
    expect(wrapper.findAll('.timeline-target[tabindex="0"]')).toHaveLength(1)
    expect(wrapper.findAll('.timeline-target')[17].attributes('tabindex')).toBe('0')
  })
})

describe('channel card availability at the capacity aggregation cutover', () => {
  it.each([
    { policy: 'counted', rates: [0.4, 0.25], displayed: ['60.0%', '75.0%'] },
    { policy: 'ignored', rates: [0.1, 0.125], displayed: ['90.0%', '87.5%'] },
  ])('shows the $policy capacity policy before and after the cutover', async ({ rates, displayed }) => {
    const channel = row(1)
    // Same successful traffic before and after; local rejections leave the denominator.
    const legacy = { ...metric({ success_requests: 6, error_requests: 4, request_count: 10, error_rate: rates[0] }), success_rate: 0.6 }
    const aggregated = { ...metric({ success_requests: 6, error_requests: 2, request_count: 8, error_rate: rates[1] }), success_rate: 0.75 }
    const wrapper = mount(ChannelCard, { props: { row: { ...channel, metrics: legacy }, category: 'openai', coverage: null }, global: { stubs: { BaseDialog: true } } })
    wrappers.push(wrapper)
    const displayedAvailability = () => wrapper.findAll('dt')
      .find(label => label.text() === 'channelMonitorV2.cards.availability')?.element.nextElementSibling?.textContent
    expect(displayedAvailability()).toBe(displayed[0])
    await wrapper.setProps({ row: { ...channel, metrics: aggregated } })
    expect(displayedAvailability()).toBe(displayed[1])
  })
})
