import { mount, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { Group } from '@/types'
import zh from '@/i18n/locales/zh'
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
      { previous_rate: 0.86 }, { previous_rate: -1 }, { previous_rate: NaN },
      { current_rate: 0.7 }, { changed_at: hoursAgo(48) }, { changed_at: 'invalid' }
    ]) {
      expect(groupSignal(group({ recent_rate_change: { ...change, ...invalid } }), {}, now)).toBeNull()
    }
  })

  it('keeps the current multiplier prominent and the detail separate from row selection', async () => {
    const wrapper = mount(KeyGroupOption, {
      props: { group: group({ recent_rate_change: change }), rates: {} },
      global: {
        plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
        stubs: { UPopover: { template: '<div><slot /></div>' } }
      }
    })
    const hint = wrapper.get('[data-group-signal]')
    expect(hint.text()).toBe('下调')
    expect(hint.attributes('aria-label')).toContain('0.95× → 0.86×')
    expect(wrapper.text()).not.toContain('0.09')
    expect(wrapper.text()).toContain('0.86×')
    expect(wrapper.find('button').exists()).toBe(false)
    const selected = vi.fn()
    wrapper.element.addEventListener('click', selected)
    await hint.trigger('click')
    expect(selected).not.toHaveBeenCalled()
    await wrapper.get('.groupOptionItemBadge').trigger('click')
    expect(selected).toHaveBeenCalledOnce()
    await wrapper.setProps({ rates: { 5: 0.65 } })
    expect(wrapper.find('[data-group-signal]').exists()).toBe(false)
    expect(wrapper.text()).toContain('0.65')
    expect(wrapper.find('.line-through').exists()).toBe(true)
  })
})
