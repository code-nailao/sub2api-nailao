import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ApiKey, Group, PublicSettings } from '@/types'
import zh from '@/i18n/locales/zh'
import GroupBadge from '@/components/common/GroupBadge.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select from '@/components/common/Select.vue'
import KeyEditorDialog from './KeyEditorDialog.vue'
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
      stubs: { Teleport: true }
    }
  })
  const select = () => wrapper.getComponent(Select)
  const click = (name: string) => wrapper.get(byTest(name)).trigger('click')
  const badges = () => wrapper.findAllComponents(GroupBadge).map(badge => badge.props('name'))
  const options = () => select().props('options').map(option => option.value)
  const add = async (id: number) => {
    select().vm.$emit('update:modelValue', id)
    await nextTick()
  }
  const submit = async () => {
    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
  }
  return { wrapper, add, badges, click, options, submit }
}

describe('smart routing in the key editor', () => {
  it('keeps the primary across scope and provider changes and sends exactly one ordered create', async () => {
    const { wrapper, add, badges, click, options, submit } = render(null, groups, [1, 3, 99])
    await wrapper.get('#key-form-name').setValue('Example')
    expect(options()).toEqual([1, 3])
    await add(1)
    await click('key-smart-routing')
    expect(options()).toEqual([])
    expect(wrapper.get(byTest('smart-route-primary')).text()).toContain('0.75x')
    expect(wrapper.getComponent(GroupBadge).getComponent(PlatformIcon).props('platform')).toBe('anthropic')
    expect(wrapper.get('#key-routing-hint').text()).toContain('有效倍率、近期表现和分组顺序')
    expect(wrapper.get('#key-routing-hint').text()).toContain('按实际使用的分组计费')
    expect(wrapper.get(byTest('key-more-settings-toggle')).attributes('aria-expanded')).toBe('false')
    await click('key-group-scope-all')
    expect(options()).toEqual([6])
    for (const id of [1, 3, 4, 99]) await add(id)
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

  it('keeps candidates collapsed on open, then follows keyboard reordering, removal and a cross-platform add', async () => {
    const key = smart([1, 2, 6])
    const { wrapper, badges, click, add, submit } = render(key)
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
    const { wrapper, add, click, submit } = render(null, available)
    await wrapper.get('#key-form-name').setValue('Example')
    await click('key-smart-routing')
    for (const item of available) await add(item.id)
    expect(wrapper.get<HTMLButtonElement>('#key-form-group').element.disabled).toBe(true)
    expect(document.activeElement).toBe(wrapper.get('#key-routing-status').element)
    await submit()
    expect(post.mock.calls[0][1].group_ids).toEqual([1, 2, 3, 4, 5, 6, 7, 8])
    expect(routingError({ smart: true, ids: [1, 1] }, groups)).toBe('keys.routing.duplicate')
    expect(routingError({ smart: true, ids: [1, 3] }, groups)).toBe('keys.routing.invalid')
    expect(routingError({ smart: true, ids: available.map(item => item.id) }, available)).toBe('keys.routing.limit')
  })
})
