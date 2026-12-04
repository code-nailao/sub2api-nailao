import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import PaymentProviderDialog from '@/components/payment/PaymentProviderDialog.vue'
import { STRIPE_SDK_API_VERSION } from '@/components/payment/providerConfig'
import type { ProviderInstance } from '@/types/payment'

const messages: Record<string, string> = {
  'admin.settings.payment.providerConfig': 'Credentials',
  'admin.settings.payment.modeQRCode': 'QR Code',
  'admin.settings.payment.modePopup': 'Popup',
  'admin.settings.payment.easyPayV2RedirectMode': 'Hosted Checkout',
  'admin.settings.payment.easyPayV2RedirectHint': 'Open the payment provider’s checkout page to pay.',
  'admin.settings.payment.field_merchantPrivateKey': 'Merchant Private Key',
  'admin.settings.payment.field_platformPublicKey': 'Platform Public Key',
  'admin.settings.payment.validationFieldRequired': '{field} is required',
  'admin.settings.payment.easypayCustomMethods': 'Custom EasyPay methods',
  'admin.settings.payment.easypayCustomMethodsHint': 'Add provider-specific EasyPay type values.',
  'admin.settings.payment.addCustomMethod': 'Add method',
  'admin.settings.payment.customMethodType': 'Payment type',
  'admin.settings.payment.customMethodUpstreamType': 'Upstream type',
  'admin.settings.payment.customMethodDisplayName': 'Display name',
  'admin.settings.payment.customMethodDisplayNamePlaceholder': '信用卡',
  'admin.settings.payment.paymentGuideTrigger': 'View payment guide',
  'admin.settings.payment.alipayGuideSummary': 'Desktop prefers QR precreate and falls back to cashier; mobile prefers WAP checkout.',
  'admin.settings.payment.wxpayGuideSummary': 'Desktop prefers Native QR; mobile routes to JSAPI or H5 based on browser context.',
  'admin.settings.payment.airwallexGuideSummary': 'Use Payment Acceptance read/write only.',
  'admin.settings.payment.stripeWebhookHint': 'Configure Stripe webhook.',
  'admin.settings.payment.stripeWebhookApiVersionHint': 'Use Stripe API version {version}.',
  'admin.settings.payment.airwallexWebhookHint': 'Select payment_intent.succeeded and use the latest stable API version.',
}

const showError = vi.hoisted(() => vi.fn())

vi.mock('@/stores', () => ({
  useAppStore: () => ({ showError }),
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, string>) => {
      const message = messages[key] ?? key
      if (!params) return message
      return Object.entries(params).reduce(
        (value, [name, replacement]) => value.replaceAll(`{${name}}`, replacement),
        message,
      )
    },
  }),
}))

function providerFactory(overrides: Partial<ProviderInstance> = {}): ProviderInstance {
  return {
    id: 1,
    provider_key: 'airwallex',
    name: 'Airwallex',
    config: {},
    supported_types: ['airwallex'],
    enabled: true,
    payment_mode: '',
    refund_enabled: false,
    allow_user_refund: false,
    limits: '',
    sort_order: 0,
    ...overrides,
  }
}

function mountDialog(options: { editing?: ProviderInstance | null } = {}) {
  return mount(PaymentProviderDialog, {
    props: {
      show: true,
      saving: false,
      editing: options.editing ?? null,
      allKeyOptions: [
        { value: 'easypay', label: 'EasyPay' },
        { value: 'alipay', label: 'Alipay' },
        { value: 'wxpay', label: 'WeChat Pay' },
        { value: 'stripe', label: 'Stripe' },
        { value: 'airwallex', label: 'Airwallex' },
      ],
      enabledKeyOptions: [
        { value: 'easypay', label: 'EasyPay' },
        { value: 'alipay', label: 'Alipay' },
        { value: 'wxpay', label: 'WeChat Pay' },
        { value: 'airwallex', label: 'Airwallex' },
      ],
      allPaymentTypes: [
        { value: 'alipay', label: 'Alipay' },
        { value: 'wxpay', label: 'WeChat Pay' },
      ],
      redirectLabel: 'Redirect',
    },
    global: {
      stubs: {
        BaseDialog: {
          template: '<div><slot /><slot name="footer" /></div>',
        },
        Select: {
          name: 'Select',
          props: ['modelValue', 'options', 'disabled'],
          template: '<div />',
        },
        ToggleSwitch: {
          template: '<div />',
        },
      },
    },
  })
}

describe('PaymentProviderDialog display names', () => {
  it('loads, saves and clears labels without changing payment types', async () => {
    const provider = providerFactory({
      provider_key: 'bepusdt',
      name: 'USDT',
      config: { apiBase: 'https://pay.example.com', methodDisplayNames: '{"usdt_arbitrum":"Custom USDT"}' },
      supported_types: ['usdt_arbitrum', 'usdt_tron'],
    })
    const wrapper = mountDialog({ editing: provider })
    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()
    const input = wrapper.get<HTMLInputElement>('#payment-name-usdt_arbitrum')
    expect(input.element.value).toBe('Custom USDT')
    await input.setValue('  USDT-Arbitrum  ')
    await wrapper.get('form').trigger('submit')
    const first = wrapper.emitted('save')?.[0]?.[0] as { supported_types: string[]; config: Record<string, string> }
    expect(first.supported_types).toEqual(provider.supported_types)
    expect(JSON.parse(first.config.methodDisplayNames)).toEqual({ usdt_arbitrum: 'USDT-Arbitrum' })
    await input.setValue('')
    await wrapper.get('form').trigger('submit')
    const cleared = wrapper.emitted('save')?.[1]?.[0] as { config: Record<string, string> }
    expect(cleared.config.methodDisplayNames).toBe('{}')
    wrapper.unmount()
  })

  it('offers the public Stripe label rather than its internal card methods', async () => {
    const provider = providerFactory({ provider_key: 'stripe', name: 'Stripe', supported_types: ['card', 'link'] })
    const wrapper = mountDialog({ editing: provider })
    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()
    expect(wrapper.find('#payment-name-stripe').exists()).toBe(true)
    expect(wrapper.find('#payment-name-card').exists()).toBe(false)
    expect(wrapper.find('#payment-name-link').exists()).toBe(false)
    wrapper.unmount()
  })
})

describe('PaymentProviderDialog callback URLs', () => {
  it.each([
    ['https://notify.example.com/', 'https://return.example.com///', 'https://notify.example.com', 'https://return.example.com'],
    [' https://notify.example.com/sub/ ', ' https://return.example.com/site/ ', 'https://notify.example.com/sub', 'https://return.example.com/site'],
    ['https://notify.example.com', 'https://return.example.com', 'https://notify.example.com', 'https://return.example.com'],
    ['', '', window.location.origin, window.location.origin],
  ])('joins callback paths to %s and %s', async (notify, returnUrl, expectedNotify, expectedReturn) => {
    const provider = providerFactory({
      provider_key: 'easypay', name: 'EasyPay',
      config: { pid: 'pid-1', apiBase: 'https://pay.example.com' },
      supported_types: ['alipay'], payment_mode: 'qrcode',
    })
    const wrapper = mountDialog({ editing: provider })
    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()
    const bases = wrapper.findAll('input').filter(input => input.classes().includes('!rounded-r-none'))
    await bases[0].setValue(notify)
    await bases[1].setValue(returnUrl)
    await wrapper.find('form').trigger('submit')
    const payload = wrapper.emitted('save')?.[0]?.[0] as { config: Record<string, string> }
    expect(payload.config.notifyUrl).toBe(expectedNotify + '/api/v1/payment/webhook/easypay')
    expect(payload.config.returnUrl).toBe(expectedReturn + '/payment/result')
    wrapper.unmount()
  })
})

describe('PaymentProviderDialog EasyPay API versions', () => {
  it('defaults new instances to RSA and sends only the selected version’s credentials', async () => {
    const wrapper = mountDialog()
    ;(wrapper.vm as unknown as { reset: (key: string) => void }).reset('easypay')
    await nextTick()

    const version = wrapper.getComponent('#payment-provider-apiVersion')
    expect(version.props('modelValue')).toBe('v2')
    expect(version.props('disabled')).toBe(false)
    expect(wrapper.get('button[aria-pressed="true"]').text()).toBe('QR Code')
    await wrapper.get('input[required]').setValue('EasyPay')
    await wrapper.get('#payment-provider-pid').setValue('1001')
    await wrapper.get('#payment-provider-apiBase').setValue('https://pay.example.com')

    const hostedCheckout = () => wrapper.findAll('button[aria-pressed]').find(button => button.text() === 'Hosted Checkout')
    expect(hostedCheckout()).toBeDefined()
    await hostedCheckout()!.trigger('click')
    expect(wrapper.text()).toContain(messages['admin.settings.payment.easyPayV2RedirectHint'])

    version.vm.$emit('update:modelValue', 'v1')
    await nextTick()
    expect(wrapper.findAll('button[aria-pressed]').map(button => button.text())).toEqual(['QR Code', 'Popup'])
    expect(wrapper.get('button[aria-pressed="true"]').text()).toBe('QR Code')
    expect(wrapper.text()).not.toContain(messages['admin.settings.payment.easyPayV2RedirectHint'])
    expect(wrapper.find('#payment-provider-merchantPrivateKey').exists()).toBe(false)
    expect(wrapper.find('#payment-provider-platformPublicKey').exists()).toBe(false)
    await wrapper.get('#payment-provider-pkey').setValue('synthetic-md5-secret')
    await wrapper.get('form').trigger('submit')
    const v1 = wrapper.emitted('save')?.[0]?.[0]
    expect(v1).toMatchObject({ payment_mode: 'qrcode', config: { apiVersion: 'v1', pkey: 'synthetic-md5-secret', refundSuccessCode: '1' } })

    version.vm.$emit('update:modelValue', 'v2')
    await nextTick()
    expect(wrapper.find('#payment-provider-pkey').exists()).toBe(false)
    await wrapper.get('#payment-provider-merchantPrivateKey').setValue('synthetic-merchant-private-key')
    await wrapper.get('#payment-provider-platformPublicKey').setValue('synthetic-platform-public-key')
    await hostedCheckout()!.trigger('click')
    await wrapper.get('form').trigger('submit')
    const v2 = wrapper.emitted('save')?.[1]?.[0] as { config: Record<string, string> }
    expect(v2).toMatchObject({
      payment_mode: 'redirect',
      refund_enabled: false,
      allow_user_refund: false,
      config: {
        apiVersion: 'v2',
        pid: '1001',
        apiBase: 'https://pay.example.com',
        merchantPrivateKey: 'synthetic-merchant-private-key',
        platformPublicKey: 'synthetic-platform-public-key',
      },
    })
    expect(v2.config).not.toHaveProperty('pkey')
    expect(v2.config).not.toHaveProperty('refundSuccessCode')
    wrapper.unmount()
  })

  it.each([
    ['qrcode', 'QR Code'],
    ['popup', 'Popup'],
    ['redirect', 'Hosted Checkout'],
  ])('retains the saved V2 mode %s when editing', async (mode, label) => {
    const provider = providerFactory({
      provider_key: 'easypay', name: 'EasyPay', supported_types: ['alipay'],
      config: { apiVersion: 'v2', pid: '1001', apiBase: 'https://pay.example.com' },
      payment_mode: mode,
    })
    const wrapper = mountDialog({ editing: provider })
    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()

    expect(wrapper.get('button[aria-pressed="true"]').text()).toBe(label)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('save')?.[0]?.[0]).toMatchObject({ payment_mode: mode })
    wrapper.unmount()
  })

  it.each([
    ['merchantPrivateKey', 'platformPublicKey', 'Merchant Private Key'],
    ['platformPublicKey', 'merchantPrivateKey', 'Platform Public Key'],
  ])('requires %s on a new RSA instance', async (_missing, filled, missingLabel) => {
    showError.mockClear()
    const wrapper = mountDialog()
    ;(wrapper.vm as unknown as { reset: (key: string) => void }).reset('easypay')
    await nextTick()

    await wrapper.get('input[required]').setValue('EasyPay')
    await wrapper.get('#payment-provider-pid').setValue('1001')
    await wrapper.get('#payment-provider-apiBase').setValue('https://pay.example.com')
    await wrapper.get(`#payment-provider-${filled}`).setValue('synthetic-key')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.emitted('save')).toBeUndefined()
    await vi.waitFor(() => expect(showError).toHaveBeenCalledWith(`${missingLabel} is required`))
    wrapper.unmount()
  })

  it('keeps an existing RSA instance on V2 and leaves stored keys alone when blank', async () => {
    const provider = providerFactory({
      provider_key: 'easypay', name: 'EasyPay', supported_types: ['alipay'],
      config: {
        apiVersion: 'v2', pid: '1001', apiBase: 'https://pay.example.com', refundSuccessCode: '0',
      },
      refund_enabled: true,
      allow_user_refund: true,
    })
    const wrapper = mountDialog({ editing: provider })
    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()

    const version = wrapper.getComponent('#payment-provider-apiVersion')
    expect(version.props('modelValue')).toBe('v2')
    expect(version.props('disabled')).toBe(true)
    version.vm.$emit('update:modelValue', 'v1')
    await nextTick()
    expect(wrapper.get<HTMLTextAreaElement>('#payment-provider-merchantPrivateKey').element.value).toBe('')
    expect(wrapper.get<HTMLTextAreaElement>('#payment-provider-platformPublicKey').element.value).toBe('')
    expect(wrapper.text()).toContain('admin.settings.payment.easyPayV2RefundUnavailable')

    await wrapper.get('form').trigger('submit')
    const payload = wrapper.emitted('save')?.[0]?.[0] as { config: Record<string, string> }
    expect(payload).toMatchObject({ refund_enabled: false, allow_user_refund: false })
    for (const key of ['apiVersion', 'merchantPrivateKey', 'platformPublicKey', 'pkey', 'refundSuccessCode']) {
      expect(payload.config).not.toHaveProperty(key)
    }
    wrapper.unmount()
  })
})

describe('PaymentProviderDialog EasyPay refund protocol', () => {
  it.each([undefined, '1', '0'])('loads and saves the refund success code %s', async (storedCode) => {
    const provider = providerFactory({
      provider_key: 'easypay', name: 'EasyPay', supported_types: ['alipay'],
      config: {
        pid: 'pid-1', apiBase: 'https://pay.example.com',
        ...(storedCode === undefined ? {} : { refundSuccessCode: storedCode }),
      },
    })
    const wrapper = mountDialog({ editing: provider })
    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()

    const version = wrapper.getComponent('#payment-provider-apiVersion')
    expect(version.props('modelValue')).toBe('v1')
    expect(version.props('disabled')).toBe(true)
    const selector = wrapper.findAllComponents({ name: 'Select' }).find(select =>
      select.props('options').some((option: { value: string }) => option.value === '0'),
    )
    expect(selector, 'refund success code selector').toBeDefined()
    expect(selector!.props('modelValue')).toBe(storedCode ?? '1')
    const selectedCode = storedCode === '0' ? '1' : '0'
    selector!.vm.$emit('update:modelValue', selectedCode)
    await wrapper.find('form').trigger('submit')

    const payload = wrapper.emitted('save')?.[0]?.[0] as { config: Record<string, string> }
    expect(payload.config.refundSuccessCode).toBe(selectedCode)
    expect(payload.config).not.toHaveProperty('apiVersion')
    wrapper.unmount()
  })
})

describe('PaymentProviderDialog payment guide', () => {
  it('shows no payment guide for providers without a flow guide', () => {
    const wrapper = mountDialog()

    expect(wrapper.text()).not.toContain(messages['admin.settings.payment.alipayGuideSummary'])
    expect(wrapper.text()).not.toContain(messages['admin.settings.payment.wxpayGuideSummary'])
    expect(wrapper.find('button[title="View payment guide"]').exists()).toBe(false)
  })

  it.each([
    ['alipay', 'admin.settings.payment.alipayGuideSummary'],
    ['wxpay', 'admin.settings.payment.wxpayGuideSummary'],
    ['airwallex', 'admin.settings.payment.airwallexGuideSummary'],
  ])('shows the payment guide summary for %s', async (providerKey, summaryKey) => {
    const wrapper = mountDialog()

    ;(wrapper.vm as unknown as { reset: (key: string) => void }).reset(providerKey)
    await nextTick()

    expect(wrapper.text()).toContain(messages[summaryKey])
    expect(wrapper.find('button[title="View payment guide"]').exists()).toBe(true)
  })

  it('shows Airwallex webhook event and API version guidance with the webhook URL', async () => {
    const wrapper = mountDialog()

    ;(wrapper.vm as unknown as { reset: (key: string) => void }).reset('airwallex')
    await nextTick()

    expect(wrapper.text()).toContain(messages['admin.settings.payment.airwallexWebhookHint'])
    expect(wrapper.text()).toContain('/api/v1/payment/webhook/airwallex')
  })

  it('shows Stripe webhook API version guidance with the integrated SDK version', async () => {
    const wrapper = mountDialog()

    ;(wrapper.vm as unknown as { reset: (key: string) => void }).reset('stripe')
    await nextTick()

    expect(wrapper.text()).toContain(messages['admin.settings.payment.stripeWebhookHint'])
    expect(wrapper.text()).toContain(`Use Stripe API version ${STRIPE_SDK_API_VERSION}.`)
    expect(wrapper.text()).toContain('/api/v1/payment/webhook/stripe')
  })

  it('emits an empty Airwallex accountId when the admin clears it', async () => {
    const provider = providerFactory({
      config: {
        clientId: 'cid_123',
        apiBase: 'https://api.airwallex.com/api/v1',
        countryCode: 'CN',
        currency: 'CNY',
        accountId: 'acct_123',
      },
    })
    const wrapper = mountDialog({ editing: provider })

    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()

    const accountIdInput = wrapper
      .findAll('input[type="text"]')
      .find(input => (input.element as HTMLInputElement).value === 'acct_123')
    if (!accountIdInput) throw new Error('accountId input not found')

    await accountIdInput.setValue('')
    await wrapper.find('form').trigger('submit.prevent')

    const payload = wrapper.emitted('save')?.[0]?.[0] as { config: Record<string, string> }
    expect(payload.config.accountId).toBe('')
  })

  it.each(['epay', 'usdt.trc20'])('serializes EasyPay upstream type %s and adds the local type to supported_types', async (upstreamType) => {
    const provider = providerFactory({
      provider_key: 'easypay',
      name: 'EasyPay',
      config: {
        pid: 'pid-1',
        apiBase: 'https://pay.example.com',
        notifyUrl: 'https://example.com/api/v1/payment/webhook/easypay',
        returnUrl: 'https://example.com/payment/result',
      },
      supported_types: ['alipay', 'wxpay'],
      payment_mode: 'qrcode',
    })
    const wrapper = mountDialog({ editing: provider })

    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()

    await wrapper.find('button.btn-sm').trigger('click')
    await nextTick()

    const inputs = wrapper.findAll('input[type="text"]')
    const customTypeInputs = inputs.filter(input => (input.element as HTMLInputElement).placeholder === 'credit_card')
    const ldcTypeInput = customTypeInputs[0]
    const upstreamTypeInput = customTypeInputs[1]
    const displayNameInput = inputs.find(input => (input.element as HTMLInputElement).placeholder === '信用卡')
    if (!ldcTypeInput || !upstreamTypeInput || !displayNameInput) {
      throw new Error('custom method inputs not found')
    }

    await ldcTypeInput.setValue('ldc')
    await upstreamTypeInput.setValue(upstreamType)
    await displayNameInput.setValue('LDC')
    await wrapper.find('form').trigger('submit.prevent')

    const payload = wrapper.emitted('save')?.[0]?.[0] as {
      config: Record<string, string>
      supported_types: string[]
    }
    expect(JSON.parse(payload.config.customMethods)).toEqual([{ type: 'ldc', upstreamType, displayName: 'LDC' }])
    expect(payload.supported_types).toEqual(['alipay', 'wxpay', 'ldc'])
  })

  it.each([
    ['alipay_hk', 'hkpay'],
    ['usdt.trc20', 'usdt.trc20'],
    ['usdt_trc20', 'usdt/trc20'],
  ])('rejects invalid EasyPay mapping %s to %s', async (type, upstreamType) => {
    const provider = providerFactory({
      provider_key: 'easypay',
      name: 'EasyPay',
      config: {
        pid: 'pid-1',
        apiBase: 'https://pay.example.com',
        notifyUrl: 'https://example.com/api/v1/payment/webhook/easypay',
        returnUrl: 'https://example.com/payment/result',
      },
      supported_types: ['alipay', 'wxpay'],
      payment_mode: 'qrcode',
    })
    const wrapper = mountDialog({ editing: provider })

    ;(wrapper.vm as unknown as { loadProvider: (provider: ProviderInstance) => void }).loadProvider(provider)
    await nextTick()

    await wrapper.find('button.btn-sm').trigger('click')
    await nextTick()

    const inputs = wrapper.findAll('input[type="text"]')
    const customTypeInputs = inputs.filter(input => (input.element as HTMLInputElement).placeholder === 'credit_card')
    const typeInput = customTypeInputs[0]
    const upstreamTypeInput = customTypeInputs[1]
    const displayNameInput = inputs.find(input => (input.element as HTMLInputElement).placeholder === '信用卡')
    if (!typeInput || !upstreamTypeInput || !displayNameInput) {
      throw new Error('custom method inputs not found')
    }

    await typeInput.setValue(type)
    await upstreamTypeInput.setValue(upstreamType)
    await displayNameInput.setValue('Custom payment')
    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.emitted('save')).toBeUndefined()
  })
})
