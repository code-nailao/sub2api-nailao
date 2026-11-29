import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import PaymentProviderList from '@/components/payment/PaymentProviderList.vue'
import ProviderCard from '@/components/payment/ProviderCard.vue'
import type { ProviderInstance } from '@/types/payment'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}))

const provider: ProviderInstance = {
  id: 1,
  provider_key: 'bepusdt',
  name: 'USDT',
  config: {},
  supported_types: ['usdt_arbitrum'],
  enabled: false,
  payment_mode: 'redirect',
  refund_enabled: false,
  allow_user_refund: false,
  limits: '',
  sort_order: 0,
}

describe('PaymentProviderList', () => {
  it('allows editing a native USDT instance when a supported network is enabled globally', async () => {
    const wrapper = mount(PaymentProviderList, {
      props: {
        providers: [provider],
        loading: false,
        canCreate: true,
        enabledPaymentTypes: ['alipay', 'usdt_ethereum'],
        allPaymentTypes: [],
        redirectLabel: 'Redirect',
      },
      global: {
        stubs: { VueDraggable: { template: '<div><slot /></div>' } },
      },
    })

    const card = wrapper.getComponent(ProviderCard)
    const edit = card.findAll('button').find(button => button.text() === 'common.edit')!
    expect(edit.element.closest('.pointer-events-none')).not.toBeNull()

    await wrapper.setProps({ enabledPaymentTypes: ['usdt_arbitrum'] })
    expect(edit.element.closest('.pointer-events-none')).toBeNull()
    await edit.trigger('click')
    expect(wrapper.emitted('edit')).toEqual([[provider]])
    wrapper.unmount()
  })
})
