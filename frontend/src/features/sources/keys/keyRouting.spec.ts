import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { VueDraggable } from 'vue-draggable-plus'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ApiKey, Group, PublicSettings } from '@/types'
import zh from '@/i18n/locales/zh'
import GroupBadge from '@/components/common/GroupBadge.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select from '@/components/common/Select.vue'
import KeyEditorDialog from './KeyEditorDialog.vue'
import KeyRoutingPicker from './KeyRoutingPicker.vue'
import { routingError } from './keyRouting'

const { post, put, showError } = vi.hoisted(() => ({
  post: vi.fn(), put: vi.fn(), showError: vi.fn()
}))
vi.mock('@/api/client', () => ({ apiClient: { post, put } }))
vi.mock('@/api', async () => ({ keysAPI: (await import('@/api/keys')).keysAPI }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError }) }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => ({ isCurrentStep: () => false }) }))

enableAutoUnmount(afterEach)
beforeEach(() => {
  localStorage.clear()
  showError.mockClear()
  post.mockReset().mockResolvedValue({ data: {} })
  put.mockReset().mockResolvedValue({ data: {} })
})

function group(id: number, overrides: Partial<Group> = {}) {
  return {
    id, name: `Group ${id}`, platform: 'anthropic', rate_multiplier: 2,
    status: 'active', subscription_type: 'standard', ...overrides
  } as Group
}
const groups = [
  group(1), group(2, { platform: 'openai' }), group(3, { subscription_type: 'subscription' }),
  group(4, { status: 'inactive' }), group(5, { platform: 'gemini' }), group(6)
]
const smart = (ids = [1, 2]) => ({
  id: 9, name: 'Routing test', group_id: ids[0], route_mode: 'smart', group_ids: ids, status: 'active'
}) as ApiKey

const byTest = (name: string) => `[data-test="${name}"]`
function render(key: ApiKey | null = null, available = groups, recommended: number[] = []) {
  const wrapper = mount(KeyEditorDialog, {
    attachTo: document.body,
    props: {
      editor: { key, groupId: key?.group_id ?? null },
      groups: available,
      rates: { 1: 0.75 },
      publicSettings: { key_recommended_group_ids: recommended } as PublicSettings,
      busy: false
    },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
      renderStubDefaultSlot: true,
      stubs: { Teleport: true, transition: false }
    }
  })
  const select = () => wrapper.getComponent(Select)
  const click = (name: string) => wrapper.get(byTest(name)).trigger('click')
  const badges = () => wrapper.findAllComponents(GroupBadge).map(badge => badge.props('name'))
  const options = () => wrapper.findComponent(KeyRoutingPicker).exists()
    ? wrapper.getComponent(KeyRoutingPicker).props('groups').map(group => group.id)
    : select().props('options').map(option => option.value)
  const openPicker = async () => {
    await click('smart-route-add')
    await flushPromises()
  }
  const order = () => wrapper.findAll('[data-route-id]').map(item => Number(item.attributes('data-route-id')))
  const checkbox = (id: number) => wrapper.get<HTMLInputElement>(`input[type="checkbox"][value="${id}"]`)
  const add = async (id: number) => {
    if (wrapper.findComponent(KeyRoutingPicker).exists()) {
      await openPicker()
      await checkbox(id).setValue(true)
      await click('smart-route-done')
      await flushPromises()
    } else {
      select().vm.$emit('update:modelValue', id)
      await nextTick()
    }
  }
  const submit = async () => {
    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
  }
  return { wrapper, add, badges, click, options, submit, openPicker, checkbox, order }
}

describe('smart routing in the key editor', () => {
  it('shows only explicitly bound groups under Other and creates a normal site key', async () => {
    const icon = '/ops-assets/fixture-icon.svg'
    const hub = { ...groups[1], id: 7, model_hub: { icon, models: [] }, request_speed_selection_enabled: true }
    const { wrapper, options, submit } = render(null, [groups[1], hub], [7])
    expect(options()).toEqual([7])
    expect(wrapper.get<HTMLInputElement>('input[value="other"]').element.checked).toBe(true)
    expect(wrapper.get('[data-tour="key-form-provider"] img').attributes('src')).toBe(icon)
    await wrapper.get('#key-form-name').setValue('Demo')
    await wrapper.get('#key-form-group').trigger('click')
    await flushPromises()
    const option = wrapper.get('[role="option"]')
    expect(option.get('img').attributes('src')).toBe(icon)
    await option.trigger('click')
    expect(wrapper.get('#key-form-group img').attributes('src')).toBe(icon)
    expect(wrapper.get('#key-hub-hint').text()).toContain('本站密钥')
    expect(wrapper.get('#key-routing-switch').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-testid="request-speed-selector"]').exists()).toBe(false)
    await submit()
    expect(post.mock.calls).toEqual([['/keys', { name: 'Demo', group_id: 7 }]])
  })

  it('keeps same-name ordinary groups and rejects a hub from both smart pickers and stale drafts', async () => {
    const hub = { ...groups[1], id: 7, model_hub: { models: [] } }
    const available = [groups[1], hub, groups[4]]
    const { wrapper, options, add, click } = render(null, available)
    expect(options()).toEqual([2])
    await wrapper.get('input[value="other"]').setValue()
    expect(options()).toEqual([7, 5])
    await click('key-smart-routing')
    expect(options()).toEqual([5])
    await add(5)
    expect(options()).toEqual([])
    expect(routingError({ smart: true, ids: [5, 7] }, available)).toBe('keys.routing.invalid')
    expect(routingError({ smart: true, ids: [7, 2] }, available)).toBe('keys.routing.invalid')
    expect(post).not.toHaveBeenCalled()
  })

  it('keeps the creation scope between the provider hint and group heading', async () => {
    const { wrapper, click } = render(null, groups, [1])
    const selectors = [
      '[data-tour="key-form-provider"] p',
      byTest('key-group-scope'),
      'label[for="key-form-group"]',
      '#key-routing-switch',
      '#key-form-group'
    ].join(', ')
    const order = () => wrapper.get('#key-form').findAll(selectors)
      .map(({ element }) => element.id || element.getAttribute('data-test') || element.tagName)
    const expected = ['P', 'key-group-scope', 'LABEL', 'key-routing-switch', 'key-form-group']
    expect(order()).toEqual(expected)
    const scope = wrapper.get(byTest('key-group-scope'))
    await click('key-group-scope-all')
    expect(wrapper.get(byTest('key-group-scope-all')).attributes('aria-pressed')).toBe('true')
    await wrapper.get('input[name="key-provider"][value="openai"]').setValue()
    const recommended = wrapper.get<HTMLButtonElement>(byTest('key-group-scope-recommended'))
    recommended.element.focus()
    await recommended.trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[name="key-provider"][value="anthropic"]').element.checked).toBe(true)
    expect(document.activeElement).toBe(recommended.element)
    await click('key-smart-routing')
    expect(order()).toEqual(expected)
    expect(wrapper.get(byTest('key-group-scope')).element).toBe(scope.element)
    expect(recommended.attributes('aria-pressed')).toBe('true')
    expect(post).not.toHaveBeenCalled()
  })

  it('keeps the primary across scope and provider changes and sends exactly one ordered create', async () => {
    const { wrapper, add, badges, click, options, submit, openPicker } = render(null, groups, [1, 3, 99])
    await wrapper.get('#key-form-name').setValue('Example')
    expect(options()).toEqual([1, 3])
    await add(1)
    await click('key-smart-routing')
    expect(options()).toEqual([])
    expect(wrapper.get(byTest('smart-route-primary')).text()).toContain('0.75x')
    expect(wrapper.getComponent(GroupBadge).getComponent(PlatformIcon).props('platform')).toBe('anthropic')
    expect(wrapper.get('#key-routing-hint').text()).toContain('可跨平台添加多个分组')
    expect(wrapper.get('#key-routing-hint').text()).toContain('优先使用原模型，不可用时仅匹配已配置的精确别名')
    expect(wrapper.text()).toContain('切换厂商后，已选分组会保留')
    expect(wrapper.get('#key-routing-hint').text()).toContain('新会话按倍率和近期表现择优')
    expect(wrapper.get('#key-routing-hint').text()).toContain('按实际使用的分组计费')
    expect(wrapper.get(byTest('key-more-settings-toggle')).attributes('aria-expanded')).toBe('false')
    await click('key-group-scope-all')
    expect(options()).toEqual([6])
    await openPicker()
    for (const id of [1, 3, 4, 99]) expect(wrapper.find(`input[type="checkbox"][value="${id}"]`).exists()).toBe(false)
    await click('smart-route-cancel')
    await submit()
    expect(post).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith(zh.keys.routing.minimum)
    await wrapper.get('input[name="key-provider"][value="openai"]').setValue()
    expect(options()).toEqual([2])
    await add(2)
    await click('key-group-scope-recommended')
    expect(badges()).toEqual(['Group 1', 'Group 2'])
    await click('smart-route-primary-down')
    expect(badges()).toEqual(['Group 2', 'Group 1'])
    await submit()
    expect(post).toHaveBeenCalledOnce()
    expect(post).toHaveBeenCalledWith('/keys', {
      name: 'Example', group_id: 2, group_ids: [2, 1]
    })
    expect(put).not.toHaveBeenCalled()
  })

  it('finds descriptions and shows details only for the keyboard target without selecting it', async () => {
    const { wrapper } = render(null, [
      group(1, { description: 'Alpha' }),
      group(6, { description: 'Second choice', is_new: true, launched_at: new Date(Date.now() - 60000).toISOString() })
    ])
    await wrapper.get('#key-form-group').trigger('click')
    await flushPromises()
    const search = wrapper.get('input[role="combobox"]')
    const hint = () => wrapper.get('[data-group-signal]')
    expect(hint().attributes('data-state')).toBe('closed')
    await search.trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    expect(hint().attributes('data-state')).toBe('open')
    await search.setValue('Second choice')
    await flushPromises()
    expect(wrapper.findAll('[role="option"]')).toHaveLength(1)
    expect(hint().attributes('data-state')).toBe('closed')
    await hint().trigger('click')
    expect(wrapper.get('#key-form-group').attributes('aria-expanded')).toBe('true')
    await search.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(wrapper.get('#key-form-group').text()).toContain('Group 6')
    expect(post).not.toHaveBeenCalled()
  })

  it('uses the search dropdown from the keyboard and keeps IME confirmation out of the form', async () => {
    const { wrapper, badges, click } = render()
    await click('key-smart-routing')
    await wrapper.get('#key-form-group').trigger('keydown', { key: 'ArrowDown' })
    await nextTick()
    const search = wrapper.get('input[role="combobox"]')
    expect(document.activeElement).toBe(search.element)
    await search.setValue('Group 6')
    await search.trigger('keydown', { key: 'Enter', isComposing: true })
    expect(wrapper.find(byTest('smart-route-primary')).exists()).toBe(false)
    await search.trigger('keydown', { key: 'Enter' })
    expect(badges()).toEqual(['Group 6'])
    expect(document.activeElement).toBe(wrapper.get('#key-form-group').element)
    expect(post).not.toHaveBeenCalled()
  })

  it('keeps the panel and list stable across checks, searches and cancellation until Done', async () => {
    const key = smart([1, 6, 2])
    const { wrapper, click, checkbox, openPicker, order, submit } = render(key, [
      ...groups, group(7, { description: 'Sample description' }), group(8)
    ])
    await openPicker()
    const search = wrapper.get(byTest('smart-route-search'))
    expect(checkbox(6).element.checked).toBe(true)
    expect(wrapper.find('input[type="checkbox"][value="1"]').exists()).toBe(false)
    expect(wrapper.find('input[type="checkbox"][value="2"]').exists()).toBe(false)
    await checkbox(6).setValue(false)
    await search.setValue('SAMPLE')
    expect(wrapper.find('input[type="checkbox"][value="8"]').exists()).toBe(false)
    await checkbox(7).setValue(true)
    await search.setValue('Group 8')
    await checkbox(8).setValue(true)
    expect(wrapper.get(byTest('smart-route-search')).element).toBe(search.element)
    expect(wrapper.get('#key-form-group').attributes('aria-expanded')).toBe('true')
    expect(order()).toEqual([1, 6, 2])
    await click('smart-route-cancel')
    await openPicker()
    expect(checkbox(6).element.checked).toBe(true)
    expect(checkbox(7).element.checked).toBe(false)
    expect(checkbox(8).element.checked).toBe(false)
    await checkbox(6).setValue(false)
    await checkbox(8).setValue(true)
    await checkbox(7).setValue(true)
    await checkbox(6).setValue(true)
    await click('smart-route-done')
    expect(order()).toEqual([1, 6, 2, 8, 7])
    await wrapper.get('[data-provider="openai"]').trigger('click')
    await openPicker()
    expect(checkbox(2).element.checked).toBe(true)
    await checkbox(2).setValue(false)
    await click('smart-route-done')
    expect(order()).toEqual([1, 6, 8, 7])
    expect(put).not.toHaveBeenCalled()
    await submit()
    expect(put).toHaveBeenCalledWith('/keys/9', expect.objectContaining({ group_id: 1, group_ids: [1, 6, 8, 7] }))
    expect(key.group_ids).toEqual([1, 6, 2])
  })

  it('navigates checkboxes with the keyboard and lets Escape discard just the candidate draft', async () => {
    const { wrapper, order, checkbox, openPicker } = render(smart(), [...groups, group(7)])
    await wrapper.get('#key-form-group').trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    const search = wrapper.get(byTest('smart-route-search'))
    expect(document.activeElement).toBe(search.element)
    await search.trigger('compositionstart')
    await search.trigger('keydown', { key: 'Enter' })
    await search.trigger('compositionend')
    await search.trigger('keydown', { key: 'Enter', keyCode: 229 })
    expect(checkbox(6).element.checked).toBe(false)
    await search.trigger('keydown', { key: 'Enter' })
    expect(checkbox(6).element.checked).toBe(true)
    await search.trigger('keydown', { key: 'ArrowDown' })
    expect(document.activeElement).toBe(checkbox(6).element)
    await checkbox(6).trigger('keydown', { key: 'ArrowDown' })
    expect(document.activeElement).toBe(checkbox(7).element)
    await checkbox(7).trigger('keydown', { key: 'Enter' })
    expect(checkbox(7).element.checked).toBe(true)
    await checkbox(7).trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(wrapper.find(byTest('smart-route-search')).exists()).toBe(false)
    expect(order()).toEqual([1, 2])
    await openPicker()
    expect(checkbox(6).element.checked).toBe(false)
    expect(checkbox(7).element.checked).toBe(false)
    expect(put).not.toHaveBeenCalled()
  })

  it('keeps a pending speed setting and other editor fields when only candidates change', async () => {
    const available = [
      group(1), group(6),
      group(2, { platform: 'openai', request_speed_selection_enabled: true, available_request_speed_tiers: ['fast', 'ultrafast'] })
    ]
    const { wrapper, add, submit } = render({ ...smart([2, 1]), quota: 7, rate_limit_1d: 4 }, available)
    await wrapper.get('#key-form-name').setValue('Updated')
    await wrapper.get('input[name="request-speed"][value="fast"]').setValue()
    await wrapper.get('[data-provider="anthropic"]').trigger('click')
    await add(6)
    await submit()
    expect(put).toHaveBeenCalledWith('/keys/9', expect.objectContaining({
      name: 'Updated', group_id: 2, group_ids: [2, 1, 6], request_speed_tier: 'fast', quota: 7, rate_limit_1d: 4
    }))
  })

  it('does not add a newly revoked selection when availability changes while the picker is open', async () => {
    const { wrapper, click, openPicker, checkbox, order } = render(smart())
    await openPicker()
    await checkbox(6).setValue(true)
    await wrapper.setProps({ groups: groups.filter(item => item.id !== 6) })
    await click('smart-route-done')
    expect(order()).toEqual([1, 2])
  })

  it('keeps candidates collapsed on open, then follows keyboard reordering, removal and a cross-platform add', async () => {
    const key = smart([1, 2, 6])
    const { wrapper, badges, click, add, submit } = render(key)
    expect(wrapper.get('#key-routing-hint').text()).toContain('可跨平台添加多个分组')
    expect(wrapper.get(byTest('smart-routes-toggle')).attributes('aria-expanded')).toBe('false')
    expect(wrapper.get(byTest('smart-route-item')).isVisible()).toBe(false)
    await click('smart-routes-toggle')
    const up = wrapper.get(byTest('smart-route-up'))
    await up.trigger('keydown', { altKey: true, key: 'ArrowUp', isComposing: true })
    expect(badges()).toEqual(['Group 1', 'Group 2', 'Group 6'])
    await up.trigger('keydown', { altKey: true, key: 'ArrowUp' })
    await nextTick()
    expect(document.activeElement).toBe(wrapper.get(byTest('smart-route-primary-down')).element)
    expect(badges()).toEqual(['Group 2', 'Group 1', 'Group 6'])
    await click('smart-route-remove')
    await wrapper.get('[data-provider="other"]').trigger('click')
    await add(5)
    await click('smart-route-down')
    expect(badges()).toEqual(['Group 2', 'Group 5', 'Group 6'])
    expect(key.group_ids).toEqual([1, 2, 6])
    await submit()
    expect(put).toHaveBeenCalledWith('/keys/9', expect.objectContaining({ group_id: 2, group_ids: [2, 5, 6] }))
  })

  it.each(['mouse', 'touch'])('reorders the primary by %s handle and keeps the committed order through rerenders', async input => {
    const key = smart([1, 2, 6])
    const { wrapper, click, order, submit } = render(key)
    expect(wrapper.find(byTest('smart-route-handle')).exists()).toBe(false)
    await click('smart-routes-toggle')
    const list = wrapper.getComponent(VueDraggable)
    expect(list.props('animation')).toBe(0) // The test environment prefers reduced motion.
    expect(list.element.contains(wrapper.get(byTest('smart-routes-toggle')).element)).toBe(false)
    const rows = wrapper.findAll('ol > li')
    const handle = rows[0].get(byTest('smart-route-handle')).element
    // jsdom has no layout or hit testing. Supply just the geometry and dispatch
    // the native events through vue-draggable-plus, including the release.
    const original = document.elementFromPoint
    document.elementFromPoint = () => rows[1].element
    rows.forEach((row, index) => {
      row.element.getBoundingClientRect = () => new DOMRect(0, 100 + index * 50, 320, 50)
    })
    function dispatch(phase: 'start' | 'move' | 'end', clientY: number) {
      const point = { target: handle, clientX: 16, clientY }
      const init = { bubbles: true, cancelable: true }
      const mouse = { start: 'mousedown', move: 'mousemove', end: 'mouseup' }
      const event = input === 'touch'
        ? new TouchEvent(`touch${phase}`, { ...init, touches: phase === 'end' ? [] : [point as Touch], changedTouches: [point as Touch] })
        : new MouseEvent(mouse[phase], { ...init, ...point })
      handle.dispatchEvent(event)
    }
    vi.useFakeTimers()
    try {
      dispatch('start', 125)
      dispatch('move', 135)
      await vi.advanceTimersByTimeAsync(5)
      dispatch('move', 175)
      await vi.advanceTimersByTimeAsync(60)
      dispatch('end', 175)
      await vi.runOnlyPendingTimersAsync()
      expect(order()).toEqual([2, 1, 6])
      expect(wrapper.get(byTest('smart-route-primary')).text()).toContain('Group 2')
      expect(wrapper.findAll('ol > li')[1].element).toBe(rows[0].element)
    } finally {
      document.elementFromPoint = original
      vi.useRealTimers()
    }
    const pointerClick = () => new MouseEvent('click', { detail: 1, bubbles: true, cancelable: true })
    wrapper.get(byTest('smart-route-remove')).element.dispatchEvent(pointerClick())
    await nextTick()
    expect(order()).toEqual([2, 1, 6])
    await wrapper.setProps({ rates: { 2: 0.5 } })
    const toggle = wrapper.get(byTest('smart-routes-toggle'))
    await toggle.trigger('pointerdown')
    toggle.element.dispatchEvent(pointerClick())
    await nextTick()
    expect(toggle.attributes('aria-expanded')).toBe('false')
    await click('smart-routes-toggle')
    expect(order()).toEqual([2, 1, 6])
    expect(key.group_ids).toEqual([1, 2, 6])
    await submit()
    expect(put).toHaveBeenCalledWith('/keys/9', expect.objectContaining({ group_id: 2, group_ids: [2, 1, 6] }))
  })

  it('follows the same group from its grip across the primary boundary with Alt and arrows', async () => {
    const { wrapper, click, order } = render(smart([1, 2, 6]))
    await click('smart-routes-toggle')
    const grip = wrapper.findAll(byTest('smart-route-handle'))[1]
    await grip.trigger('keydown', { key: 'ArrowUp', altKey: true })
    await nextTick()
    expect(order()).toEqual([2, 1, 6])
    expect(document.activeElement).toBe(grip.element)
    await grip.trigger('keydown', { key: 'ArrowDown', altKey: true })
    await nextTick()
    expect(order()).toEqual([1, 2, 6])
    expect(document.activeElement).toBe(grip.element)
  })

  it('returns focus to the group selector when the last group is removed', async () => {
    const { wrapper, click } = render(smart())
    await click('smart-route-primary-remove')
    await click('smart-route-primary-remove')
    await nextTick()
    expect(document.activeElement).toBe(wrapper.get('#key-form-group').element)
    expect(wrapper.find(byTest('smart-route-primary')).exists()).toBe(false)
    expect(wrapper.get<HTMLButtonElement>('[data-tour="key-form-submit"]').element.disabled).toBe(true)
  })

  it('never rewrites a smart route for a name-only change, including after a reversible toggle', async () => {
    const { wrapper, click, badges, submit } = render(smart())
    await click('key-smart-routing')
    expect(wrapper.get('#key-form-group').text()).toContain('Group 1')
    await click('key-smart-routing')
    expect(badges()).toEqual(['Group 1', 'Group 2'])
    await wrapper.get('#key-form-name').setValue('Renamed')
    await submit()
    expect(put.mock.calls[0][1]).toMatchObject({ name: 'Renamed' })
    expect(put.mock.calls[0][1]).not.toHaveProperty('group_ids')
    expect(put.mock.calls[0][1]).not.toHaveProperty('group_id')
  })

  it('requires explicit opt-out after removing candidates and sends a singleton with the new primary', async () => {
    const { wrapper, click, submit } = render(smart())
    await click('smart-route-primary-remove')
    expect(wrapper.get(byTest('smart-route-primary')).text()).toContain('Group 2')
    await submit()
    expect(put).not.toHaveBeenCalled()
    await click('key-smart-routing')
    await submit()
    expect(put).toHaveBeenCalledWith('/keys/9', expect.objectContaining({ group_id: 2, group_ids: [2] }))
  })

  it('shows revoked groups in place, blocks invalid candidates and allows a deliberate repair', async () => {
    const { wrapper, click, submit } = render(smart([1, 2, 6]))
    await wrapper.setProps({ groups: [group(1), group(6)] })
    await click('smart-routes-toggle')
    expect(wrapper.get(byTest('smart-route-item')).text()).toContain('暂不可用')
    await submit()
    expect(showError).toHaveBeenCalledWith(zh.keys.routing.invalid)
    expect(put).not.toHaveBeenCalled()
    await click('smart-route-remove')
    await submit()
    expect(put).toHaveBeenCalledWith('/keys/9', expect.objectContaining({ group_id: 1, group_ids: [1, 6] }))
  })

  it.each([undefined, [1], [2, 1]])('refuses to overwrite an incomplete smart route (%j)', async ids => {
    const { wrapper, click, submit } = render({ ...smart(), group_ids: ids })
    expect(wrapper.get('#key-routing-status').text()).toContain(zh.keys.routing.incomplete)
    expect(wrapper.get<HTMLButtonElement>('[data-tour="key-form-submit"]').element.disabled).toBe(true)
    await click('key-smart-routing')
    await submit()
    expect(put).not.toHaveBeenCalled()
  })

  it('retains route order while permissions load and prevents opting out to a revoked primary', async () => {
    const { wrapper, click, submit, badges, add } = render(smart([1, 6, 2]), [])
    await wrapper.setProps({ groups })
    expect(badges()).toEqual(['Group 1', 'Group 6', 'Group 2'])
    await wrapper.setProps({ groups: [group(2), group(6)] })
    await click('key-smart-routing')
    await submit()
    expect(put).not.toHaveBeenCalled()
    await add(6)
    await submit()
    expect(put).toHaveBeenCalledWith('/keys/9', expect.objectContaining({ group_id: 6, group_ids: [6] }))
  })

  it('keeps a collapsed list and its draft after server-side permission changes without retrying', async () => {
    put.mockRejectedValueOnce({ reason: 'GROUP_NOT_ALLOWED' })
    const { wrapper, badges, add, submit } = render(smart())
    await add(6)
    expect(wrapper.get(byTest('smart-routes-toggle')).attributes('aria-expanded')).toBe('false')
    await submit()
    expect(put).toHaveBeenCalledOnce()
    expect(showError).toHaveBeenCalledWith(zh.keys.routing.denied)
    expect(wrapper.emitted('saved')).toBeUndefined()
    expect(badges()).toEqual(['Group 1', 'Group 2', 'Group 6'])
  })

  it('restores the promoted primary outside the active provider and recommendation scope on opt-out', async () => {
    const { wrapper, add, click, submit } = render(null, groups, [1])
    await wrapper.get('#key-form-name').setValue('Example')
    await click('key-smart-routing')
    await add(1)
    await click('key-group-scope-all')
    await wrapper.get('input[name="key-provider"][value="openai"]').setValue()
    await add(2)
    await click('smart-route-up')
    await click('key-group-scope-recommended')
    await click('key-smart-routing')
    expect(wrapper.get<HTMLInputElement>('input[name="key-provider"][value="openai"]').element.checked).toBe(true)
    expect(wrapper.get('#key-form-group').text()).toContain('Group 2')
    await submit()
    expect(post).toHaveBeenCalledWith('/keys', { name: 'Example', group_id: 2 })
  })

  it('caps all providers combined at eight and rejects stale, duplicate or oversized candidate sets', async () => {
    const available = Array.from({ length: 9 }, (_, index) => group(index + 1))
    const { wrapper, add, click, submit, openPicker, checkbox } = render(null, available)
    await wrapper.get('#key-form-name').setValue('Example')
    await click('key-smart-routing')
    await add(1)
    await openPicker()
    for (let id = 2; id <= 8; id++) await checkbox(id).setValue(true)
    expect(checkbox(9).element.disabled).toBe(true)
    expect(checkbox(8).element.disabled).toBe(false)
    expect(wrapper.find(byTest('smart-route-item')).exists()).toBe(false)
    await click('smart-route-done')
    expect(wrapper.get<HTMLButtonElement>('#key-form-group').element.disabled).toBe(false)
    expect(wrapper.findAll(byTest('smart-route-item'))).toHaveLength(7)
    await openPicker()
    expect(checkbox(9).element.disabled).toBe(true)
    await checkbox(3).setValue(false)
    expect(checkbox(9).element.disabled).toBe(false)
    await checkbox(9).setValue(true)
    await click('smart-route-done')
    await submit()
    expect(post.mock.calls[0][1].group_ids).toEqual([1, 2, 4, 5, 6, 7, 8, 9])
    expect(routingError({ smart: true, ids: [1, 1] }, groups)).toBe('keys.routing.duplicate')
    expect(routingError({ smart: true, ids: [1, 3] }, groups)).toBe('keys.routing.invalid')
    expect(routingError({ smart: true, ids: available.map(item => item.id) }, available)).toBe('keys.routing.limit')
  })
})
