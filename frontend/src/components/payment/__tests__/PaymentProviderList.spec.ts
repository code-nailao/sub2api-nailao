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
  it('lets provider details and actions wrap independently on narrow screens', async () => {
    const wrapper = mount(ProviderCard, {
      props: {
        provider: { ...provider, name: 'Workspace'.repeat(10), refund_enabled: true },
        enabled: true,
        availableTypes: [{ label: 'Example', value: 'example' }],
      },
    })
    const layout = wrapper.get('.justify-between')
    expect(layout.classes()).toContain('flex-wrap')
    const [details, actions] = layout.findAll('div').filter(group => group.element.parentElement === layout.element)
    for (const group of [details, actions]) {
      expect(group.classes()).toEqual(expect.arrayContaining(['min-w-0', 'flex-wrap']))
    }
    expect(actions.findAll('[role=switch]')).toHaveLength(3)
    await details.get('button').trigger('click')
    expect(wrapper.emitted('toggleType')).toEqual([['example']])
    wrapper.unmount()
  })

  it('keeps native USDT instances editable independently of the old provider list', async () => {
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
    expect(edit.element.closest('.pointer-events-none')).toBeNull()

    await wrapper.setProps({ enabledPaymentTypes: [] })
    expect(edit.element.closest('.pointer-events-none')).toBeNull()
    await edit.trigger('click')
    expect(wrapper.emitted('edit')).toEqual([[provider]])
    wrapper.unmount()
  })
})
