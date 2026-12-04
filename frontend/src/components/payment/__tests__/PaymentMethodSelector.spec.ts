import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, fallback?: string) => fallback ?? key,
  }),
}))

describe('PaymentMethodSelector', () => {
  it('shows a nonzero fee below its payment label and hides zero fees', () => {
    const wrapper = mount(PaymentMethodSelector, { props: {
      selected: 'alipay',
      methods: [
        { type: 'alipay', display_name: 'Alipay', fee_rate: 1.5, available: true },
        { type: 'usdt_ethereum', display_name: 'USDT-ERC20', fee_rate: 0, available: true },
      ],
    } })
    const fees = wrapper.findAll('[data-testid="payment-method-fee"]')
    expect(fees).toHaveLength(1)
    expect(fees[0].text()).toBe('payment.fee 1.5%')
    expect(fees[0].element.previousElementSibling?.textContent?.trim()).toBe('Alipay')
  })

  it('keeps every custom payment method labelled and selectable', async () => {
    const methods = Array.from({ length: 12 }, (_, index) => ({
      type: `custom_${index}`,
      display_name: `CUSTOM_PAYMENT_METHOD_${index}`,
      fee_rate: 0,
      available: true,
    }))

    const wrapper = mount(PaymentMethodSelector, {
      props: {
        selected: 'custom_0',
        methods,
      },
    })

    const grid = wrapper.get('[data-testid="payment-method-row-other"]')
    expect(grid.classes()).toContain('grid')
    expect(grid.classes()).toContain('grid-cols-[repeat(auto-fit,minmax(min(100%,13rem),1fr))]')
    expect(grid.classes()).not.toContain('sm:flex')

    const buttons = wrapper.findAll('button')
    expect(buttons).toHaveLength(methods.length)
    expect(buttons.every(button => button.classes().includes('min-w-0'))).toBe(true)
    expect(buttons.every((button, index) => button.attributes('title') === methods[index].display_name)).toBe(true)
    expect(wrapper.findAll('[data-testid="payment-method-label"]').map(label => label.text()))
      .toEqual(methods.map(method => method.display_name))
    await buttons[11]!.trigger('click')
    expect(wrapper.emitted('select')).toEqual([['custom_11']])
  })

  it('shows the configured display name for custom EasyPay methods', () => {
    const wrapper = mount(PaymentMethodSelector, {
      props: {
        selected: 'ldc',
        methods: [{ type: 'ldc', display_name: 'LDC Pay', fee_rate: 0, available: true }],
      },
    })

    expect(wrapper.text()).toContain('LDC Pay')
    expect(wrapper.text()).not.toContain('ldc')
    expect(wrapper.text()).not.toContain('payment.methods.ldc')
  })

  it('uses the generic selected style for custom methods that contain built-in names', () => {
    const wrapper = mount(PaymentMethodSelector, {
      props: {
        selected: 'card_alipay',
        methods: [{ type: 'card_alipay', display_name: 'Card Pay', fee_rate: 0, available: true }],
      },
    })

    const button = wrapper.get('button')
    expect(button.classes()).toContain('border-primary-500')
    expect(button.classes()).not.toContain('border-[#02A9F1]')
  })
  it('keeps local payment methods above the enabled USDT networks', () => {
    const types = ['usdt_arbitrum', 'stripe', 'wxpay', 'usdt_bep20', 'alipay', 'usdt_trc20', 'usdt_ethereum']
    const wrapper = mount(PaymentMethodSelector, { props: {
      selected: 'alipay',
      methods: types.map(type => ({ type, display_name: type, fee_rate: 0, available: true })),
    } })
    const rows = wrapper.get('[data-testid="payment-method-grid"]').findAll(':scope > div')
    expect(rows.map(row => row.attributes('data-testid'))).toEqual([
      'payment-method-row-fiat', 'payment-method-row-usdt', 'payment-method-row-other',
    ])
    expect(rows[0]!.findAll('button').map(button => button.attributes('title'))).toEqual(['alipay', 'wxpay'])
    expect(rows[0]!.classes()).toContain('grid-cols-2')
    expect(rows[1]!.findAll('button').map(button => button.attributes('title'))).toEqual(['usdt_arbitrum', 'usdt_bep20', 'usdt_trc20', 'usdt_ethereum'])
    expect(rows[1]!.classes()).toContain('grid-cols-2')
    expect(rows[1]!.classes()).toContain('xl:grid-cols-4')
    expect(wrapper.text()).not.toContain('usdt_xlayer')
  })

})
