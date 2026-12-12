import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import BillingMenuOrder from './BillingMenuOrder.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('billing menu settings', () => {
  it('moves a single existing position without mutating the server response and restores the default', async () => {
    const initial = ['orders', 'purchase', 'vouchers', 'redeem']
    const wrapper = mount(BillingMenuOrder, { props: { modelValue: initial } })
    const buttons = wrapper.findAll('li button')
    expect(buttons[0].attributes('disabled')).toBeDefined()
    expect(buttons.at(-1)?.attributes('disabled')).toBeDefined()
    await buttons[1].trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['purchase', 'orders', 'vouchers', 'redeem']])
    expect(initial[0]).toBe('orders')
    await wrapper.get('button.btn-secondary').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual([['purchase', 'vouchers', 'redeem', 'orders']])
    wrapper.unmount()
  })
})
