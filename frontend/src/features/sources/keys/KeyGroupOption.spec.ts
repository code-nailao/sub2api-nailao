import { mount, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { nextTick } from 'vue'
import UPopover from '@nuxt/ui/components/Popover.vue'
import type { Group } from '@/types'
import zh from '@/i18n/locales/zh'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import KeyGroupOption from './KeyGroupOption.vue'
import { groupSignal } from './keyGroups'

vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: null }) }))
enableAutoUnmount(afterEach)

const now = Date.now()
const hoursAgo = (hours: number) => new Date(now - hours * 3600000).toISOString()
const group = (overrides: Partial<Group> = {}) => ({
  id: 5, name: 'Example', description: 'Details', platform: 'openai',
  subscription_type: 'standard', status: 'active', rate_multiplier: 0.86,
  ...overrides
}) as Group
const change = { previous_rate: 0.95, current_rate: 0.86, changed_at: hoursAgo(1) }

describe('key group change hints', () => {
  it('shows only one verified change and never guesses from creation or edit timestamps', () => {
    expect(groupSignal(group({ created_at: hoursAgo(1), updated_at: hoursAgo(1) }), {}, now)).toBeNull()
    const fresh = { is_new: true, launched_at: hoursAgo(1) }
    expect(groupSignal(group(fresh), {}, now)?.kind).toBe('new')
    expect(groupSignal(group({ ...fresh, recent_rate_change: change }), {}, now)?.kind).toBe('down')
    expect(groupSignal(group({ recent_rate_change: { ...change, previous_rate: 0.75 } }), {}, now)?.kind).toBe('up')
    expect(groupSignal(group({ ...fresh, launched_at: hoursAgo(24) }), {}, now)).toBeNull()
    expect(groupSignal(group({ ...fresh, launched_at: hoursAgo(-1) }), {}, now)).toBeNull()
  })

  it('hides base rate changes for subscriptions, personal rates including zero, and inconsistent records', () => {
    for (const rates of [0, 0.86, 1]) {
      expect(groupSignal(group({ recent_rate_change: change }), { 5: rates }, now)).toBeNull()
    }
    expect(groupSignal(group({ recent_rate_change: change, subscription_type: 'subscription' }), {}, now)).toBeNull()
    for (const invalid of [
      { previous_rate: 0.86 }, { previous_rate: 0.860000001 }, { previous_rate: -1 }, { previous_rate: NaN },
      { current_rate: 0.7 }, { changed_at: hoursAgo(48) }, { changed_at: hoursAgo(-1) }, { changed_at: 'invalid' }
    ]) {
      expect(groupSignal(group({ recent_rate_change: { ...change, ...invalid } }), {}, now)).toBeNull()
    }
  })

  function render(overrides: Partial<Group> = {}) {
    return mount(KeyGroupOption, {
      props: { group: group(overrides), rates: {} },
      global: {
        plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })]
      }
    })
  }

  it('never requests unapproved icons and falls back on image failure', async () => {
    const icon = '/ops-assets/fixture_2.png'
    const wrapper = render({ model_hub: { icon, models: [] } })
    expect(wrapper.get('img').attributes('src')).toBe(icon)
    await wrapper.get('img').trigger('error')
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.find('.groupOptionItemBadge svg').exists()).toBe(true)
    for (const invalid of [undefined, '//other/badge.svg', 'data:image/png,invalid',
      '/ops-assets/../badge.svg', '/ops-assets/a%2fb.png', '/ops-assets/badge.svg?x', '/api/badge.svg']) {
      await wrapper.setProps({ group: group({ model_hub: { icon: invalid, models: [] } }) })
      expect(wrapper.find('img').exists()).toBe(false)
      expect(wrapper.findComponent({ name: 'PlatformIcon' }).exists()).toBe(false)
      expect(wrapper.find('.groupOptionItemBadge svg').exists()).toBe(true)
    }
    await wrapper.setProps({ group: group() })
    expect(wrapper.findComponent({ name: 'PlatformIcon' }).exists()).toBe(true)
  })

  it('shows peak windows only for ordinary groups and keeps the personal hub rate', async () => {
    const peak = { peak_rate_enabled: true, peak_start: '12:00', peak_end: '14:00', peak_rate_multiplier: 2 }
    const wrapper = render(peak)
    expect(wrapper.text()).toContain('12:00-14:00 ×2')
    await wrapper.setProps({ group: group({ ...peak, model_hub: { models: [] } }), rates: { 5: 0.65 } })
    expect(wrapper.text()).not.toContain('12:00-14:00')
    expect(wrapper.get('.rounded-full .font-bold').text()).toBe('0.65x')
  })

  it.each([0.07, 0.1])('uses the original lowercase x and proportional digits at %s', rate => {
    const wrapper = render({ rate_multiplier: rate })
    const pill = wrapper.get('.rounded-full')
    expect(pill.text()).toBe(`${rate}x 倍率`)
    expect(pill.classes()).not.toContain('tabular-nums')
  })

  it('keeps the delta next to the current multiplier without making it a second choice', async () => {
    const wrapper = render({ recent_rate_change: change })
    const hint = wrapper.get('[data-group-signal="down"]')
    expect(hint.text()).toBe('0.09')
    expect(hint.attributes('aria-label')).toContain('倍率下调 0.09')
    expect(hint.attributes('aria-label')).toContain('0.95x → 0.86x')
    expect(hint.element.nextElementSibling?.textContent).toContain('0.86x 倍率')
    expect(wrapper.get('.groupOptionItemBadge').text()).toBe('Example')
    expect(wrapper.text()).toContain('Details')
    expect(wrapper.find('button').exists()).toBe(false)
    const selected = vi.fn()
    wrapper.element.addEventListener('click', selected)
    await hint.trigger('click')
    expect(selected).not.toHaveBeenCalled()
    await wrapper.get('.groupOptionItemBadge').trigger('click')
    expect(selected).toHaveBeenCalledOnce()
    await wrapper.setProps({ rates: { 5: 0.65 } })
    expect(wrapper.find('[data-group-signal]').exists()).toBe(false)
    expect(wrapper.get('.line-through').text()).toBe('0.86x')
    expect(wrapper.get('.rounded-full .font-bold').text()).toBe('0.65x')
  })

  it('hands off a single detail from pointer to keyboard and ignores delayed closes from older rows', async () => {
    const first = render({ recent_rate_change: change })
    const next = render({ id: 6, is_new: true, launched_at: hoursAgo(1) })
    const trigger = first.getComponent(UPopover)
    const states = () => [first, next].map(row => row.get('[data-group-signal]').attributes('data-state'))
    trigger.vm.$emit('update:open', true)
    await nextTick()
    expect(states()).toEqual(['open', 'closed'])
    await next.setProps({ keyboardFocused: true })
    expect(states()).toEqual(['closed', 'open'])
    // Automatic scrolling can emit a dismiss on the target and a delayed
    // enter on the row that just moved under the stationary pointer.
    trigger.vm.$emit('update:open', false)
    next.getComponent(UPopover).vm.$emit('update:open', false)
    trigger.vm.$emit('update:open', true)
    await nextTick()
    expect(states()).toEqual(['closed', 'open'])
    await next.setProps({ keyboardFocused: false })
    expect(states()).toEqual(['closed', 'closed'])
  })

  it.each([
    [1.1, 1.15, 'up', '0.05'],
    [1, 0.9999, 'down', '0.0001'],
    [0, 0.0125, 'up', '0.0125'],
    [0.1, 0, 'down', '0.10'],
    [0, 1, 'up', '1.00']
  ] as const)('shows the absolute change from %s to %s at group precision', (previous, current, direction, delta) => {
    const wrapper = render({
      rate_multiplier: current,
      recent_rate_change: { ...change, previous_rate: previous, current_rate: current }
    })
    const hint = wrapper.get(`[data-group-signal="${direction}"]`)
    expect(hint.text()).toBe(delta)
    const color = direction === 'up' ? 'amber' : 'emerald'
    expect(hint.classes()).toEqual(expect.arrayContaining([
      `bg-${color}-500/15`, `text-${color}-800`, `dark:text-${color}-300`, `hover:bg-${color}-500/20`
    ]))
    expect(hint.classes()).not.toContain('font-mono')
    expect(hint.classes()).not.toContain('tabular-nums')
    expect(hint.attributes('aria-label')).toContain(direction === 'up' ? '倍率上调' : '倍率下调')
    expect(hint.attributes('aria-label')).toContain(`${previous}x → ${current}x`)
    expect(wrapper.text()).toContain(`${current}x 倍率`)
  })

  it.each(['anthropic', 'openai', 'gemini', 'deepseek', 'minimax', 'composite'] as const)(
    'matches the name and current rate colors for %s without needing a signal', (platform) => {
      const wrapper = render({ platform })
      const colors = wrapper.get('.groupOptionItemBadge').classes().filter(c => /^(dark:)?(bg|text)-.+-\d+/.test(c))
      expect(colors).toHaveLength(4)
      expect(wrapper.get('.rounded-full').classes()).toEqual(expect.arrayContaining(colors))
    }
  )

  it('keeps the default shared selector independent of the key-specific layout', () => {
    const wrapper = mount(GroupOptionItem, {
      props: { name: 'Group', platform: 'deepseek', rateMultiplier: 0.8, selected: true },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] }
    })
    expect(wrapper.get('.groupOptionItemBadge .truncate').text()).toBe('Group')
    expect(wrapper.get('.rounded-full').text()).toBe('0.8x 倍率')
    expect(wrapper.get('.rounded-full').classes()).toContain('bg-violet-50')
    expect(wrapper.find('[data-key-group-option]').exists()).toBe(false)
  })

  it('uses a single NEW chip, preserves peak hours, and leaves the slot empty without a valid event', async () => {
    const wrapper = render({
      is_new: true, launched_at: hoursAgo(1),
      peak_rate_enabled: true, peak_start: '12:00', peak_end: '14:00', peak_rate_multiplier: 2
    })
    const hint = wrapper.get('[data-group-signal="new"]')
    expect(hint.text()).toBe('NEW')
    expect(hint.classes()).toEqual(expect.arrayContaining(['bg-primary/10', 'text-primary-700', 'ring-primary/25']))
    expect(hint.classes()).not.toContain('font-mono')
    expect(hint.attributes('aria-label')).toContain('新上线')
    expect(hint.find('svg').exists()).toBe(false)
    expect(wrapper.text()).toContain('12:00-14:00 ×2')
    await wrapper.setProps({ group: group() })
    expect(wrapper.find('[data-group-signal]').exists()).toBe(false)
    expect(wrapper.text()).toContain('0.86x 倍率')
  })
})
