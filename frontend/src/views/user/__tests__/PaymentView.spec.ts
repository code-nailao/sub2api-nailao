import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, shallowMount } from '@vue/test-utils'
import { reactive } from 'vue'
import PaymentView from '../PaymentView.vue'
import { PAYMENT_RECOVERY_STORAGE_KEY } from '@/components/payment/paymentFlow'
import { formatPaymentAmount } from '@/components/payment/currency'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { CheckoutInfoResponse, MethodLimit, RechargePricing, SubscriptionPlan } from '@/types/payment'

const routeState = vi.hoisted(() => ({
  path: '/purchase',
  query: {} as Record<string, unknown>,
}))

const routerReplace = vi.hoisted(() => vi.fn())
const routerPush = vi.hoisted(() => vi.fn())
const routerResolve = vi.hoisted(() => vi.fn(() => ({ href: '/payment/stripe?mock=1' })))
const createOrder = vi.hoisted(() => vi.fn())
const refreshUser = vi.hoisted(() => vi.fn())
const fetchActiveSubscriptions = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
const showError = vi.hoisted(() => vi.fn())
const showInfo = vi.hoisted(() => vi.fn())
const showWarning = vi.hoisted(() => vi.fn())
const getCheckoutInfo = vi.hoisted(() => vi.fn())
const getRechargeQuote = vi.hoisted(() => vi.fn())
const getUSDTReference = vi.hoisted(() => vi.fn())
const bridgeInvoke = vi.hoisted(() => vi.fn())
const translate = vi.hoisted(() => vi.fn((key: string) => key))
// Public settings live in a reactive holder so tests can flip feature flags after mount
// and exercise the watchers that react to them.
const appStoreState = vi.hoisted(() => ({
  setPublicSettings: (_value: Record<string, unknown> | undefined) => {},
}))

vi.mock('vue-router', async () => {
  const actual = await vi.importActual<typeof import('vue-router')>('vue-router')
  return {
    ...actual,
    useRoute: () => routeState,
    useRouter: () => ({
      replace: routerReplace,
      push: routerPush,
      resolve: routerResolve,
    }),
  }
})

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: translate,
    }),
  }
})

const useAuthStore = vi.hoisted(() => vi.fn().mockReturnValue({
  user: { username: 'demo-user', balance: 0 }, refreshUser,
}))
vi.mock('@/stores/auth', () => ({ useAuthStore }))

vi.mock('@/stores/payment', () => ({
  usePaymentStore: () => ({
    createOrder,
  }),
}))

vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => ({
    activeSubscriptions: [],
    fetchActiveSubscriptions,
  }),
}))

vi.mock('@/stores', async () => {
  const { reactive } = await import('vue')
  const state = reactive({ cachedPublicSettings: undefined as Record<string, unknown> | undefined })
  appStoreState.setPublicSettings = (value) => {
    state.cachedPublicSettings = value
  }
  return {
    useAppStore: () => ({
      showError,
      showInfo,
      showWarning,
      get cachedPublicSettings() {
        return state.cachedPublicSettings
      },
    }),
  }
})

vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getCheckoutInfo,
    getRechargeQuote,
    getUSDTReference,
  },
}))

vi.mock('@/utils/device', () => ({
  isMobileDevice: () => true,
}))

enableAutoUnmount(afterEach)

function rechargeQuoteFixture(overrides: Partial<RechargePricing> = {}) {
  const data: RechargePricing = {
    schema_version: 1,
    payment_type: 'wxpay',
    order_type: 'balance',
    input_amount: '10',
    base_credit: '10.00',
    bonus_amount: '0.00',
    pay_base: '10.00',
    fee_rate: '0',
    fee_amount: '0.00',
    pay_amount: '10.00',
    credited_amount: '10.00',
    currency: 'CNY',
    benefit_mode: 'off',
    benefit_percent: '0',
    balance_recharge_multiplier: '1',
    policy_version: 1,
    fee_source: 'global',
    benefit_source: 'global',
    fingerprint: 'current-quote',
    ...overrides,
  }
  return { data }
}

async function waitForQuote() {
  await flushPromises()
  await vi.advanceTimersByTimeAsync(180)
  await flushPromises()
}

function mountRecharge() {
  return shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        RechargePricingBreakdown: false,
        Teleport: true,
        Transition: false,
      },
    },
  })
}

function checkoutInfoFixture(overrides: Partial<CheckoutInfoResponse> = {}) {
  const wxpayMethod: MethodLimit = {
    daily_limit: 0,
    daily_used: 0,
    daily_remaining: 0,
    single_min: 0,
    single_max: 0,
    fee_rate: 0,
    available: true,
  }
  const data: CheckoutInfoResponse = {
    methods: {
      wxpay: wxpayMethod,
    },
    global_min: 0,
    global_max: 0,
    plans: [],
    balance_disabled: false,
    balance_recharge_multiplier: 1,
    subscription_usd_to_cny_rate: 0,
    recharge_fee_rate: 0,
    help_text: '',
    help_image_url: '',
    stripe_publishable_key: '',
  }

  return {
    data: { ...data, ...overrides },
  }
}

function checkoutInfoWithPlansFixture(options: {
  checkout?: Partial<CheckoutInfoResponse>
  method?: Partial<MethodLimit>
  plan?: Partial<SubscriptionPlan>
} = {}) {
  const base = checkoutInfoFixture(options.checkout).data
  const plan: SubscriptionPlan = {
    id: 7,
    group_id: 3,
    name: 'Starter',
    description: '',
    price: 128,
    original_price: 0,
    validity_days: 30,
    validity_unit: 'day',
    rate_multiplier: 1,
    daily_limit_usd: null,
    weekly_limit_usd: null,
    monthly_limit_usd: null,
    features: [],
    group_platform: 'openai',
    sort_order: 1,
    for_sale: true,
    group_name: 'OpenAI',
    ...options.plan,
  }

  return {
    data: {
      ...base,
      methods: {
        ...base.methods,
        wxpay: {
          ...base.methods.wxpay,
          ...options.method,
        },
      },
      plans: [plan],
    },
  }
}

function jsapiOrderFixture(resumeToken: string) {
  return {
    order_id: 123,
    amount: 88,
    pay_amount: 88,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    out_trade_no: 'sub2_jsapi_123',
    result_type: 'jsapi_ready' as const,
    resume_token: resumeToken,
    jsapi: {
      appId: 'wx123',
      timeStamp: '1712345678',
      nonceStr: 'nonce',
      package: 'prepay_id=wx123',
      signType: 'RSA',
      paySign: 'signed',
    },
  }
}

function oauthOrderFixture() {
  return {
    order_id: 456,
    amount: 128,
    pay_amount: 128,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    result_type: 'oauth_required' as const,
    oauth: {
      authorize_url: '/api/v1/auth/oauth/wechat/payment/start?payment_type=wxpay&redirect=%2Fpurchase%3Ffrom%3Dwechat',
      appid: 'wx123',
      scope: 'snsapi_base',
      redirect_url: '/auth/wechat/payment/callback',
    },
  }
}

async function mountSubscriptionConfirm(options: Parameters<typeof checkoutInfoWithPlansFixture>[0] = {}) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = {
    tab: 'subscription',
    group: '3',
  }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoWithPlansFixture(options))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

async function mountSubscriptionPlanList(planCount: number) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = { tab: 'subscription' }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  const basePlan = checkoutInfoWithPlansFixture().data.plans[0]
  const plans = Array.from({ length: planCount }, (_, index) => ({
    ...basePlan,
    id: index + 1,
    name: `Plan ${index + 1}`,
  }))
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ plans }))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

describe('PaymentView help and renewal dialogs', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    createOrder.mockReset()
    window.localStorage.clear()
  })

  async function mountWithDialogs(checkout: Partial<CheckoutInfoResponse>) {
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture(checkout))
    const wrapper = mount(PaymentView, {
      attachTo: document.body,
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          AmountInput: true,
          PaymentMethodSelector: true,
          SubscriptionPlanCard: true,
          Teleport: true,
        },
      },
    })
    await flushPromises()
    return wrapper
  }

  function mountHelp(help_text: string, help_image_url = '') {
    return mountWithDialogs({ help_text, help_image_url })
  }

  it('shows only plans for the requested renewal group and waits for explicit checkout', async () => {
    const plan = checkoutInfoWithPlansFixture().data.plans[0]
    const alternative = { ...plan, id: plan.id + 1, name: 'Alternative' }
    const otherGroup = { ...plan, id: plan.id + 2, group_id: plan.group_id + 1 }
    routeState.query = { tab: 'subscription', group: String(plan.group_id) }
    const wrapper = await mountWithDialogs({ plans: [plan, otherGroup, alternative] })
    const choices = wrapper.get('[role="dialog"]').findAllComponents(SubscriptionPlanCard)
    expect(choices.map(card => card.props('plan').id)).toEqual([plan.id, alternative.id])
    choices[1].vm.$emit('select', alternative)
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.get('h3').text()).toBe(alternative.name)
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('renders headings, emphasis, links, and lists in payment help without starting checkout', async () => {
    const wrapper = await mountHelp('## Recharge help\n\n**Read first**\n\n- [Contact support](https://example.com/help)')
    const help = wrapper.get('.markdown-body')
    expect(help.get('h2').text()).toBe('Recharge help')
    expect(help.get('strong').text()).toBe('Read first')
    expect(help.get('li a').attributes('href')).toBe('https://example.com/help')
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('removes scripts, event handlers, and unsafe URLs from rendered help', async () => {
    const wrapper = await mountHelp([
      '<script>alert(1)</script>',
      '<img src="https://example.com/help.png" onerror="alert(1)">',
      '[Unsafe](javascript:alert%281%29)',
      '[Support](https://example.com/help)',
    ].join('\n\n'))
    const help = wrapper.get('.markdown-body')
    expect(help.find('script').exists()).toBe(false)
    expect(help.get('img').attributes('onerror')).toBeUndefined()
    expect(help.findAll('a').map(link => link.attributes('href'))).toEqual([undefined, 'https://example.com/help'])
  })

  it('keeps plain-text soft line breaks and the separate help image preview', async () => {
    const wrapper = await mountHelp('First line\nSecond line', 'https://example.com/help.png')
    const help = wrapper.get('.markdown-body')
    expect(help.get('p').text()).toBe('First line\nSecond line')
    expect(help.find('br').exists()).toBe(false)
    const trigger = wrapper.get<HTMLButtonElement>('button[aria-haspopup="dialog"]')
    trigger.element.focus()
    await wrapper.get('img').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('img')).toHaveLength(2)
    expect(wrapper.findAll('img')[1].attributes('src')).toBe('https://example.com/help.png')
    expect(wrapper.get('[role="dialog"]').element.contains(document.activeElement)).toBe(true)
    await wrapper.get('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(document.activeElement).toBe(trigger.element)
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('keeps image-only help without an empty Markdown container', async () => {
    const wrapper = await mountHelp('', 'https://example.com/help.png')
    expect(wrapper.find('.markdown-body').exists()).toBe(false)
    expect(wrapper.get('img').attributes('src')).toBe('https://example.com/help.png')
  })
})

describe('PaymentView subscription plan grid', () => {
  it.each([3, 4, 6])('keeps %i plans on the existing mobile/tablet/desktop grid', async (planCount) => {
    const wrapper = await mountSubscriptionPlanList(planCount)
    const cards = wrapper.findAllComponents(SubscriptionPlanCard)

    expect(cards).toHaveLength(planCount)
    expect([...(cards[0].element.parentElement?.classList ?? [])]).toEqual(expect.arrayContaining([
      'grid',
      'grid-cols-1',
      'sm:grid-cols-2',
      'lg:grid-cols-3',
    ]))
  })
})

describe('PaymentView server recharge quote', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    translate.mockClear()
    routeState.path = '/purchase'
    routeState.query = {}
    window.localStorage.clear()
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture())
    getRechargeQuote.mockReset()
    getUSDTReference.mockReset()
    createOrder.mockReset()
  })

  afterEach(() => { vi.useRealTimers() })

  it('reserves the account line and shows zero only once the balance is known', async () => {
    const auth = reactive({ user: null as { username: string; balance: number } | null })
    useAuthStore.mockReturnValueOnce(auth)
    const wrapper = mountRecharge()
    await flushPromises()
    expect(wrapper.get('.card .min-h-6').text()).toBe('')
    expect(wrapper.text()).toContain('payment.currentBalance: —')
    auth.user = { username: 'demo-user', balance: 0 }
    await flushPromises()
    expect(wrapper.text()).toContain('payment.currentBalance: 0.00')
  })

  it('places recharge amount before payment methods and the quote after them', async () => {
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture())
    getRechargeQuote.mockResolvedValue(rechargeQuoteFixture())
    const wrapper = mountRecharge()
    await flushPromises()
    const amount = wrapper.findComponent(AmountInput)
    amount.vm.$emit('update:modelValue', 10)
    await waitForQuote()
    const selector = wrapper.findComponent(PaymentMethodSelector)
    expect(amount.element.compareDocumentPosition(selector.element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    const pricing = wrapper.get('[data-testid="recharge-pricing-breakdown"]')
    expect(selector.element.compareDocumentPosition(pricing.element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('displays the quote currency and multiplier in both locale templates', async () => {
    getRechargeQuote.mockResolvedValue(rechargeQuoteFixture({
      currency: 'USD', balance_recharge_multiplier: '0.5', credited_amount: '5.00',
    }))
    const wrapper = mountRecharge()
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await waitForQuote()

    expect(translate).toHaveBeenCalledWith('payment.rechargeRatePreview', { currency: 'USD', usd: '0.50' })
    expect(en.payment.rechargeRatePreview).toBe('Current rate: 1 {currency} = {usd} USD')
    expect(zh.payment.rechargeRatePreview).toBe('当前倍率：1 {currency} = {usd} USD')
  })

  it('submits the shown quote, refreshes a stale price, and waits for a second confirmation', async () => {
    getRechargeQuote
      .mockResolvedValueOnce(rechargeQuoteFixture({
        fee_rate: '1', fee_amount: '0.10', pay_amount: '10.10', fingerprint: 'original-quote',
      }))
      .mockResolvedValueOnce(rechargeQuoteFixture({
        fee_rate: '0', pay_amount: '9.00', pay_base: '9.00', benefit_mode: 'discount', benefit_percent: '10',
        bonus_amount: '1.00', fingerprint: 'updated-quote',
      }))
    createOrder.mockRejectedValueOnce({ reason: 'RECHARGE_QUOTE_CHANGED' }).mockResolvedValueOnce({
      order_id: 42, amount: 10, pay_amount: 9, fee_rate: 0, payment_type: 'wxpay', qr_code: 'mock-qr',
      expires_at: '2099-01-01T00:10:00.000Z', out_trade_no: 'test-order',
    })
    const wrapper = mountRecharge()
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await waitForQuote()

    const confirm = () => wrapper.get('[data-testid="submit-recharge"]')
    expect(wrapper.get('[data-testid="recharge-fee-row"]').text()).toContain(formatPaymentAmount(0.1, 'CNY'))
    expect(confirm().text()).toContain(formatPaymentAmount(10.1, 'CNY'))
    await confirm().trigger('click')
    await flushPromises()

    expect(createOrder).toHaveBeenCalledTimes(1)
    expect(createOrder).toHaveBeenLastCalledWith(expect.objectContaining({ amount: 10, quote_fingerprint: 'original-quote' }))
    expect(wrapper.text()).toContain('payment.rechargeQuote.changed')
    expect(confirm().text()).toContain('payment.rechargeQuote.confirmUpdated')
    expect(confirm().text()).toContain(formatPaymentAmount(9, 'CNY'))
    expect(wrapper.get('[data-testid="recharge-discount-row"]').text()).toContain(formatPaymentAmount(9, 'CNY'))
    expect(wrapper.find('[data-testid="recharge-fee-row"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="recharge-bonus-row"]').exists()).toBe(false)
    expect(wrapper.find('payment-status-panel-stub').exists()).toBe(false)
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()

    await confirm().trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledTimes(2)
    expect(createOrder).toHaveBeenLastCalledWith(expect.objectContaining({ amount: 10, quote_fingerprint: 'updated-quote' }))
    expect(wrapper.find('payment-status-panel-stub').exists()).toBe(true)
  })

  it('previews only the selected USDT payable, without replacing the CNY quote or creating an order', async () => {
    const method = checkoutInfoFixture().data.methods.wxpay
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({ methods: { usdt_bsc: method, wxpay: method } }))
    getRechargeQuote.mockResolvedValue(rechargeQuoteFixture({
      payment_type: 'usdt_bsc', fee_rate: '2.5', fee_amount: '0.25', pay_amount: '10.25',
    }))
    const ref = {
      payment_type: 'usdt_bsc', source: 'binance_reference', rate: '6.5',
      source_url: 'https://example.invalid/fiat', fetched_at: new Date().toISOString(),
      order_timeout_minutes: 17, refresh_after_ms: 30000,
    }
    getUSDTReference.mockResolvedValueOnce({ data: ref })
      .mockResolvedValueOnce({ data: { ...ref, transfer_notice: '<b>Use {minutes} minutes</b>', order_timeout_minutes: 12 } })
      .mockRejectedValueOnce(new Error('offline'))
    const wrapper = mountRecharge()
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await flushPromises()
    expect(getUSDTReference).not.toHaveBeenCalled()
    wrapper.getComponent(PaymentMethodSelector).vm.$emit('select', 'usdt_bsc')
    await waitForQuote()
    expect(getUSDTReference).toHaveBeenCalledTimes(1)
    const details = wrapper.get('[data-testid="recharge-pricing-breakdown"]')
    expect(details.get('[data-testid="recharge-rate-row"]').text()).toContain('6.50')
    expect(details.get('[data-testid="recharge-usdt-pay"]').text()).toContain('1.5769')
    expect(details.get('a').attributes()).toMatchObject({ href: ref.source_url, target: '_blank', rel: 'noopener noreferrer' })
    expect(details.find('button').exists()).toBe(false)
    expect(translate).toHaveBeenCalledWith('payment.rechargeQuote.usdt.deadline', { minutes: 17 })
    expect(wrapper.get('[data-testid="submit-recharge"]').text()).toContain('10.25')
    await vi.advanceTimersByTimeAsync(30000)
    await flushPromises()
    expect(getUSDTReference).toHaveBeenCalledTimes(2)
    expect(details.text()).toContain('<b>Use 12 minutes</b>')
    expect(details.find('b').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(30000)
    await flushPromises()
    expect(getUSDTReference).toHaveBeenCalledTimes(3)
    expect(details.text()).not.toContain('1.5769')
    expect(details.text()).toContain('payment.rechargeQuote.usdt.unavailable')
    expect(details.get('[data-testid="recharge-pay-row"]').text()).toContain('10.25')
    expect(getRechargeQuote).toHaveBeenCalledTimes(1)
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('shows effective method fees before amount selection and follows the selected server quote', async () => {
    const method = checkoutInfoFixture().data.methods.wxpay
    const policy = { fee_source: 'method' as const, benefit_mode: 'off' as const,
      benefit_source: 'method' as const, benefit_tiers: [], notice: '', notice_source: 'method' as const }
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({
      methods: {
        wxpay: { ...method, fee_rate: 9 },
        usdt_ethereum: { ...method, fee_rate: 9 },
        stripe: { ...method, fee_rate: 2 },
      },
      recharge_method_policies: {
        wxpay: { ...policy, fee_rate: 1.5 },
        usdt_ethereum: { ...policy, fee_rate: 0 },
      },
    }))
    getRechargeQuote.mockResolvedValue(rechargeQuoteFixture({ fee_rate: '2.5', fee_amount: '0.25', pay_amount: '10.25' }))
    const wrapper = mountRecharge()
    await flushPromises()
    const methods = () => wrapper.getComponent(PaymentMethodSelector).props('methods')
    expect(methods().map(({ type, fee_rate }) => ({ type, fee_rate }))).toEqual([
      { type: 'wxpay', fee_rate: 1.5 },
      { type: 'usdt_ethereum', fee_rate: 0 },
      { type: 'stripe', fee_rate: 2 },
    ])
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await waitForQuote()
    expect(methods().find(method => method.type === 'wxpay')?.fee_rate).toBe(2.5)
    expect(methods().find(method => method.type === 'usdt_ethereum')?.fee_rate).toBe(0)
    expect(wrapper.get('[data-testid="submit-recharge"]').text()).toContain(formatPaymentAmount(10.25, 'CNY'))
  })

  it('uses the selected method notice and discards a late quote for the previous method', async () => {
    const method = checkoutInfoFixture().data.methods.wxpay
    const inherited = { fee_rate: 1, fee_source: 'global' as const, benefit_mode: 'off' as const,
      benefit_source: 'global' as const, benefit_tiers: [], notice_source: 'method' as const }
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({
      methods: { wxpay: method, stripe: method },
      recharge_bonus_notice: 'Do not show the stale global fallback',
      recharge_method_policies: {
        wxpay: { ...inherited, notice: '**WeChat notice**' },
        stripe: { ...inherited, notice: '' },
      },
    }))
    let resolveWechat!: (value: ReturnType<typeof rechargeQuoteFixture>) => void
    getRechargeQuote.mockImplementationOnce(() => new Promise((resolve) => { resolveWechat = resolve }))
      .mockResolvedValueOnce(rechargeQuoteFixture({ payment_type: 'stripe', fee_rate: '1', fee_amount: '0.10', pay_amount: '10.10' }))
    const wrapper = mountRecharge()
    await flushPromises()
    expect(wrapper.get('[data-testid="recharge-bonus-notice"]').get('strong').text()).toBe('WeChat notice')
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await waitForQuote()
    expect(getRechargeQuote.mock.calls[0][0]).toEqual({ amount: 10, payment_type: 'wxpay' })

    wrapper.getComponent(PaymentMethodSelector).vm.$emit('select', 'stripe')
    await flushPromises()
    const button = () => wrapper.get('[data-testid="submit-recharge"]')
    expect(button().attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-testid="recharge-bonus-notice"]').exists()).toBe(false)
    await waitForQuote()
    resolveWechat(rechargeQuoteFixture({ pay_amount: '13.00' }))
    await flushPromises()
    expect(getRechargeQuote.mock.calls[0][1].aborted).toBe(true)
    expect(button().text()).toContain(formatPaymentAmount(10.10, 'CNY'))
    expect(button().text()).not.toContain(formatPaymentAmount(13, 'CNY'))
  })
})

describe('PaymentView subscription confirmation amounts', () => {
  it('shows converted CNY pay amount using the subscription rate, not the balance multiplier', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
        original_price: 12.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const convertedOriginalPrice = formatPaymentAmount(92.88, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(convertedOriginalPrice)
    expect(text).not.toContain(formatPaymentAmount(9.99, 'CNY'))
    // 换算必须使用订阅汇率（×7.15），而不是余额倍率（÷0.14 = 71.36）
    expect(text).not.toContain(formatPaymentAmount(71.36, 'CNY'))
    expect(wrapper.findAll('button').some(button => button.text().includes(convertedPrice))).toBe(true)
  })

  it('keeps plan price when the subscription rate is not configured or payment currency is not CNY', async () => {
    // opt-in 回归锁：即使余额倍率已配置，未配置订阅汇率时 CNY 订阅仍按 price 直付
    const cnyWrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 0,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 7.99,
      },
    })

    expect(cnyWrapper.text()).toContain(formatPaymentAmount(7.99, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.07, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.13, 'CNY'))

    const usdWrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'USD',
      },
      plan: {
        price: 7.99,
        original_price: 9.99,
      },
    })

    expect(usdWrapper.text()).toContain(formatPaymentAmount(7.99, 'USD'))
    expect(usdWrapper.text()).toContain(formatPaymentAmount(9.99, 'USD'))
  })

  it('adds fee rate after CNY rate conversion to match backend pay_amount', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
        recharge_fee_rate: 2.5,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const fee = formatPaymentAmount(1.79, 'CNY')
    const total = formatPaymentAmount(73.22, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(fee)
    expect(text).toContain(total)
    expect(wrapper.findAll('button').some(button => button.text().includes(total))).toBe(true)
  })
})

describe('PaymentView payment recovery', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined
  })

  it('restores a custom EasyPay method as the selected payment method', async () => {
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({
      methods: {
        wxpay: checkoutInfoFixture().data.methods.wxpay,
        ldc: {
          daily_limit: 0,
          daily_used: 0,
          daily_remaining: 0,
          single_min: 0,
          single_max: 0,
          fee_rate: 0,
          available: true,
          display_name: 'LDC Pay',
        },
      },
    }))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 888,
      amount: 66,
      qrCode: 'ldc-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'ldc',
      payUrl: 'https://pay.example.com/ldc',
      outTradeNo: 'sub2_ldc_888',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.now(),
    }))

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: {
            template: '<div><slot /></div>',
          },
          PaymentStatusPanel: {
            template: '<button data-test="payment-done" @click="$emit(\'done\')" />',
          },
          PaymentMethodSelector: {
            props: ['selected'],
            template: '<div data-test="method-selector">{{ selected }}</div>',
          },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()
    await wrapper.find('[data-test="payment-done"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="method-selector"]').text()).toBe('ldc')
  })
})

describe('PaymentView WeChat JSAPI flow', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    routeState.path = '/purchase'
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-123',
    }
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture())
    getRechargeQuote.mockReset().mockResolvedValue(rechargeQuoteFixture())
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = {
      invoke: bridgeInvoke,
    }
  })

  afterEach(() => { vi.useRealTimers() })

  async function confirmWechatRecharge() {
    const wrapper = mountRecharge()
    await waitForQuote()
    expect(createOrder).not.toHaveBeenCalled()
    expect(getRechargeQuote).toHaveBeenCalledWith({
      amount: 0, payment_type: 'wxpay', wechat_resume_token: routeState.query.wechat_resume_token,
    }, expect.any(AbortSignal))
    await wrapper.get('[data-testid="submit-recharge"]').trigger('click')
    await flushPromises()
    return wrapper
  }

  it('resets payment state and redirects to /payment/result after JSAPI reports success', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-123'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:ok' })
    })

    await confirmWechatRecharge()
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(routerPush).toHaveBeenCalledWith({
      path: '/payment/result',
      query: {
        order_id: '123',
        out_trade_no: 'sub2_jsapi_123',
        resume_token: 'resume-token-123',
      },
    })
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('resets payment state when JSAPI reports cancellation', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-cancel'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:cancel' })
    })

    await confirmWechatRecharge()
    await flushPromises()
    await flushPromises()

    expect(showInfo).toHaveBeenCalledWith('payment.qr.cancelled')
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('clears stale recovery state when JSAPI never becomes available', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-missing-bridge'))
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

    const wrapper = await confirmWechatRecharge()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(4000)
    await flushPromises()
    await flushPromises()

    expect(showError).toHaveBeenCalledWith(
      'payment.errors.wechatJsapiUnavailable payment.errors.wechatOpenInWeChatHint',
    )
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
    expect(wrapper.html()).not.toContain('payment-status-panel-stub')
  })

  it('clears a stale recovery snapshot before handling wechat resume callback params', async () => {
    createOrder.mockRejectedValueOnce(new Error('resume failed'))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 999,
      amount: 66,
      qrCode: 'stale-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'alipay',
      payUrl: 'https://pay.example.com/stale',
      outTradeNo: 'stale-out-trade-no',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.UTC(2099, 0, 1, 0, 0, 0),
    }))

    await confirmWechatRecharge()
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      wechat_resume_token: 'resume-token-123',
      quote_fingerprint: 'current-quote',
    }))
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('keeps subscription resume context for token-only WeChat callbacks', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-subscription-7',
      payment_type: 'wxpay_direct',
      order_type: 'subscription',
      plan_id: '7',
    }
    getCheckoutInfo.mockResolvedValue(checkoutInfoWithPlansFixture())
    createOrder.mockResolvedValue(oauthOrderFixture())

    const originalLocation = window.location
    const locationState = {
      href: 'http://localhost/purchase',
      origin: 'http://localhost',
    }
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: locationState,
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      payment_type: 'wxpay',
      order_type: 'subscription',
      plan_id: 7,
      wechat_resume_token: 'resume-subscription-7',
    }))
    expect(locationState.href).toContain('/api/v1/auth/oauth/wechat/payment/start?')
    expect(new URL(locationState.href, 'http://localhost').searchParams.get('redirect')).toBe(
      '/purchase?from=wechat&payment_type=wxpay&order_type=subscription&plan_id=7',
    )

    Object.defineProperty(window, 'location', {
      configurable: true,
      value: originalLocation,
    })
  })

  it('falls back to QR flow when mobile WeChat payment is unavailable', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-h5',
      payment_type: 'wxpay_direct',
    }
    createOrder
      .mockRejectedValueOnce({ reason: 'WECHAT_H5_NOT_AUTHORIZED' })
      .mockResolvedValueOnce({
        order_id: 778,
        amount: 88,
        pay_amount: 88,
        fee_rate: 0,
        expires_at: '2099-01-01T00:10:00.000Z',
        payment_type: 'wxpay',
        qr_code: 'weixin://wxpay/bizpayurl?pr=fallback-native',
        out_trade_no: 'sub2_qr_778',
      })

    await confirmWechatRecharge()
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenNthCalledWith(1, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: true,
      amount: 10,
      wechat_resume_token: 'resume-token-h5',
      quote_fingerprint: 'current-quote',
    }))
    expect(createOrder).toHaveBeenNthCalledWith(2, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: false,
      payment_source: 'hosted_redirect',
      amount: 10,
      quote_fingerprint: 'current-quote',
    }))
    expect(showWarning).toHaveBeenCalledWith('payment.errors.mobilePaymentFallbackToQr')
    expect(showError).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toContain('weixin://wxpay/bizpayurl?pr=fallback-native')
  })
})

describe('PaymentView subscription feature flag', () => {
  afterEach(() => {
    appStoreState.setPublicSettings(undefined)
  })

  function tabLabels(wrapper: Awaited<ReturnType<typeof mountSubscriptionPlanList>>) {
    return wrapper
      .findAll('button')
      .map((button) => button.text())
      .filter((text) => text === 'payment.tabTopUp' || text === 'payment.tabSubscribe')
  }

  it('keeps the top-up / subscribe switcher when subscription_enabled is absent (opt-out default)', async () => {
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual(['payment.tabTopUp', 'payment.tabSubscribe'])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)
    const tabs = wrapper.findAll('[role="group"][aria-label="payment.title"] button')
    expect(tabs.map(tab => tab.attributes('aria-pressed'))).toEqual(['false', 'true'])
    await tabs[0].trigger('click')
    expect(tabs.map(tab => tab.attributes('aria-pressed'))).toEqual(['true', 'false'])
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('drops the subscribe tab, hides the switcher and ignores ?tab=subscription when subscriptions are disabled', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
  })

  it('shows an unavailable notice instead of a doomed top-up form when balance recharge is disabled too', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).not.toContain('payment.confirmSubscription')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.text()).toContain('payment.billingUnavailable')
    wrapper.unmount()
  })

  it('falls back from the subscribe tab to top-up when the flag flips off after mount', async () => {
    const wrapper = await mountSubscriptionPlanList(2)
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)

    appStoreState.setPublicSettings({ subscription_enabled: false })
    await flushPromises()

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
    wrapper.unmount()
  })

  it('enters the subscribe tab when a subscription-only site turns subscriptions back on', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })
    expect(wrapper.text()).toContain('payment.billingUnavailable')

    appStoreState.setPublicSettings({ subscription_enabled: true })
    await flushPromises()

    expect(wrapper.text()).not.toContain('payment.billingUnavailable')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.findAllComponents(SubscriptionPlanCard).length).toBeGreaterThan(0)
    wrapper.unmount()
  })


})
