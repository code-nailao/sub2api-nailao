import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { VueDraggable } from 'vue-draggable-plus'
import BillingMenuOrder from './BillingMenuOrder.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const initial = ['orders', 'purchase', 'vouchers', 'redeem']
const render = () => mount(BillingMenuOrder, {
  props: { modelValue: [...initial] },
  global: { stubs: { Teleport: true } },
})

describe('billing menu order dialog', () => {
  it('isolates drag changes until applied and discards a cancelled draft', async () => {
    const wrapper = render()
    const open = wrapper.get('[data-test="billing-menu-order"] button')
    await open.trigger('click')
    const moved = ['purchase', 'orders', 'vouchers', 'redeem']
    wrapper.getComponent(VueDraggable).vm.$emit('update:modelValue', moved)
    await flushPromises()
    expect(wrapper.get('li').text()).toContain('nav.recharge')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await wrapper.get('.modal-footer .btn-secondary').trigger('click')
    await open.trigger('click')
    expect(wrapper.get('li').text()).toContain('nav.myOrders')
    wrapper.getComponent(VueDraggable).vm.$emit('update:modelValue', moved)
    await wrapper.get('[data-test="billing-sort-apply"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([[moved]])
    expect(wrapper.props('modelValue')).toEqual(initial)
    wrapper.unmount()
  })

  it('supports keyboard moves, boundaries and a reset that also requires confirmation', async () => {
    const wrapper = render()
    await wrapper.get('[data-test="billing-menu-order"] button').trigger('click')
    await wrapper.get('li').trigger('keydown', { key: 'ArrowUp' })
    expect(wrapper.get('li').text()).toContain('nav.myOrders')
    await wrapper.get('li').trigger('keydown', { key: 'ArrowDown' })
    expect(wrapper.get('li').text()).toContain('nav.recharge')
    await wrapper.get('.modal-footer .btn-ghost').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await wrapper.get('[data-test="billing-sort-apply"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([[['purchase', 'vouchers', 'redeem', 'orders']]])
    wrapper.unmount()
  })
})
