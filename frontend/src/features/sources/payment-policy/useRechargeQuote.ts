import { computed, onScopeDispose, shallowRef, watch, type Ref } from 'vue'
import { paymentAPI } from '@/api/payment'
import type { RechargePricing, RechargeQuoteRequest } from '@/types/payment'
import { hasPositivePricingAmount } from './pricingDisplay'

interface QuoteState {
  input: RechargeQuoteRequest
  loading: boolean
  pricing?: RechargePricing
  error?: unknown
}

export function useRechargeQuote(request: Readonly<Ref<RechargeQuoteRequest | null>>) {
  const state = shallowRef<QuoteState>()
  let controller: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  function cancel() {
    controller?.abort()
    clearTimeout(timer)
  }

  async function refresh() {
    cancel()
    const input = request.value
    if (!input) return
    const current = new AbortController()
    controller = current
    state.value = { input, loading: true }
    const isCurrent = () => request.value === input && !current.signal.aborted
    try {
      const { data } = await paymentAPI.getRechargeQuote(input, current.signal)
      if (!isCurrent()) return
      if (!data?.fingerprint || data.order_type !== 'balance' || data.payment_type !== input.payment_type ||
        !hasPositivePricingAmount(data.input_amount) || !hasPositivePricingAmount(data.pay_amount) ||
        !Number.isFinite(Number(data.input_amount)) ||
        (!input.wechat_resume_token && Number(data.input_amount) !== input.amount)) {
        state.value = { input, loading: false, error: true }
        return
      }
      state.value = { input, loading: false, pricing: data }
    } catch (error: unknown) {
      if (isCurrent()) state.value = { input, loading: false, error: error || true }
    }
  }

  watch(request, (input) => {
    cancel()
    if (input) timer = setTimeout(refresh, 180)
  }, { immediate: true })
  onScopeDispose(cancel)

  const current = computed(() => state.value?.input === request.value ? state.value : undefined)
  return {
    pricing: computed(() => current.value?.pricing),
    loading: computed(() => !!request.value && (!current.value || current.value.loading)),
    error: computed(() => current.value?.error),
    refresh,
  }
}
