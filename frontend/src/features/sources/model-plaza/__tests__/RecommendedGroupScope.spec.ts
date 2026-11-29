import { enableAutoUnmount, mount } from '@vue/test-utils'
import { h, type VNode } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import RecommendedGroupScope from '../../../../../../extensions/sources-ui/RecommendedGroupScope.vue'

enableAutoUnmount(afterEach)

interface ScopeProps {
  modelValue: 'all' | 'recommended'
  available: boolean
  label: string
  allLabel?: string
  ariaLabel?: string
}

function mountScope(
  props: Partial<ScopeProps> = {},
  footerControls?: () => VNode,
) {
  return mount(RecommendedGroupScope, {
    props: { modelValue: 'all', available: true, label: '站长推荐', ...props },
    slots: footerControls ? { 'footer-controls': footerControls } : {},
  })
}

describe('RecommendedGroupScope', () => {
  it('keeps the parent-selected all scope without emitting when recommendations become available', async () => {
    const wrapper = mountScope({ available: false })
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()

    await wrapper.setProps({ available: true })
    const buttons = wrapper.findAll('[role="group"] button')
    expect(buttons.map((button) => button.text())).toEqual(['站长推荐', '全部分组'])
    expect(buttons.map((button) => button.attributes('aria-pressed'))).toEqual(['false', 'true'])
    expect(buttons[0].classes()).not.toContain('scope-active')
    expect(buttons[1].classes()).toContain('scope-active')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('emits a requested scope but changes its selection only when the parent updates the prop', async () => {
    const wrapper = mountScope()
    const [recommended, all] = wrapper.findAll('[role="group"] button')

    await recommended.trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([['recommended']])
    expect(recommended.attributes('aria-pressed')).toBe('false')
    expect(all.attributes('aria-pressed')).toBe('true')

    await wrapper.setProps({ modelValue: 'recommended' })
    expect(recommended.attributes('aria-pressed')).toBe('true')
    expect(recommended.classes()).toContain('scope-active')
    expect(all.attributes('aria-pressed')).toBe('false')
    expect(all.classes()).not.toContain('scope-active')
    expect(wrapper.emitted('update:modelValue')).toEqual([['recommended']])

    await all.trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([['recommended'], ['all']])
    expect(recommended.attributes('aria-pressed')).toBe('true')
    await wrapper.setProps({ modelValue: 'all' })
    expect(all.attributes('aria-pressed')).toBe('true')
  })

  it('supports a recommended initial selection and updates labels without resetting it', async () => {
    const wrapper = mountScope({ modelValue: 'recommended' })
    expect(wrapper.get('button[aria-pressed="true"]').text()).toBe('站长推荐')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()

    await wrapper.setProps({ label: '自用推荐', allLabel: '所有可用分组', ariaLabel: '价格分组范围' })
    expect(wrapper.get('[role="group"]').attributes('aria-label')).toBe('价格分组范围')
    expect(wrapper.findAll('button').map((button) => button.text())).toEqual(['自用推荐', '所有可用分组'])
    expect(wrapper.get('button[aria-pressed="true"]').text()).toBe('自用推荐')
    expect(wrapper.get('button[aria-pressed="true"]').classes()).toContain('scope-active')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('hides the controls without a usable recommendation or footer slot and preserves the parent scope', async () => {
    const wrapper = mountScope({ modelValue: 'recommended' })
    await wrapper.setProps({ available: false })
    expect(wrapper.find('[data-recommendation-controls]').exists()).toBe(false)
    expect(wrapper.find('[role="group"]').exists()).toBe(false)
    expect(wrapper.findAll('button')).toHaveLength(0)
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()

    await wrapper.setProps({ available: true })
    expect(wrapper.get('button[aria-pressed="true"]').text()).toBe('站长推荐')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it.each([false, true])('keeps footer actions independent when recommendations are available=%s', async (available) => {
    const onFooterClick = vi.fn()
    const wrapper = mountScope({ available }, () => h('button', {
      type: 'button',
      'data-test': 'footer-action',
      onClick: onFooterClick,
    }, '显示参考价'))

    expect(wrapper.find('[data-recommendation-controls]').exists()).toBe(true)
    expect(wrapper.find('[role="group"]').exists()).toBe(available)
    const action = wrapper.get('[data-test="footer-action"]')
    expect(action.text()).toBe('显示参考价')
    await action.trigger('click')
    expect(onFooterClick).toHaveBeenCalledOnce()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('uses native focusable non-submit buttons with an accessible group and pressed state', () => {
    const wrapper = mount(RecommendedGroupScope, {
      attachTo: document.body,
      props: { modelValue: 'all', available: true, label: '站长推荐' },
    })
    expect(wrapper.get('[role="group"]').attributes('aria-label')).toBe('分组范围')
    const buttons = wrapper.findAll<HTMLButtonElement>('button')
    expect(buttons).toHaveLength(2)
    for (const button of buttons) {
      expect(button.element.type).toBe('button')
      expect(button.element.disabled).toBe(false)
      expect(button.element.tabIndex).toBe(0)
      expect(button.attributes('aria-pressed')).toMatch(/^(true|false)$/)
      button.element.focus()
      expect(document.activeElement).toBe(button.element)
    }
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })
})
