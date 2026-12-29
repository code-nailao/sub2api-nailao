import { shallowRef, watch, type Ref } from 'vue'
import { paymentAPI } from '@/api/payment'
import type { USDTReference } from '@/types/payment'

export interface USDTPreview {
  method: string
  loading: boolean
  reference?: USDTReference
}

function isValidReference(data: USDTReference, method: string): boolean {
  if (data.source !== 'binance_reference' || data.payment_type !== method ||
    !Number.isFinite(Date.parse(data.fetched_at)) ||
    !Number.isInteger(data.refresh_after_ms) || data.refresh_after_ms <= 0 || data.refresh_after_ms > 30000 ||
    !Number.isInteger(data.order_timeout_minutes) || data.order_timeout_minutes < 4 || data.order_timeout_minutes > 60 ||
    typeof data.rate !== 'string' || !/^[1-9]\d?(?:\.\d{1,8})?$/.test(data.rate) || Number(data.rate) > 20) return false
  try {
    const link = new URL(data.source_url)
    return link.protocol === 'https:' && !link.username && !link.password && !link.search && !link.hash
  } catch {
    return false
  }
}

// Fetch only while a USDT amount is being previewed. Refreshing the public
// pair must never invalidate the checkout quote or re-submit a payment.
export function useUSDTReference(method: Readonly<Ref<string | undefined>>) {
  const preview = shallowRef<USDTPreview>()
  watch(method, (key, _, cleanup) => {
    preview.value = undefined
    if (!key?.startsWith('usdt_') || typeof document === 'undefined') return
    let current: AbortController | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    function cancel() {
      clearTimeout(timer)
      current?.abort()
      current = undefined
    }
    const refresh = async () => {
      cancel()
      if (document.hidden) {
        preview.value = undefined
        return
      }
      const controller = new AbortController()
      current = controller
      if (!preview.value) preview.value = { method: key, loading: true }
      let delay = 30000
      try {
        const { data } = await paymentAPI.getUSDTReference(key, controller.signal)
        if (controller.signal.aborted) return
        if (data == null) {
          // Gateway-priced, mixed and other unsupported methods keep their original summary.
          preview.value = undefined
          return
        }
        if (!isValidReference(data, key)) throw new Error('invalid reference')
        preview.value = { method: key, loading: false, reference: data }
        delay = Math.max(1000, data.refresh_after_ms)
      } catch {
        if (controller.signal.aborted) return
        preview.value = { method: key, loading: false }
      }
      timer = setTimeout(refresh, delay)
    }
    document.addEventListener('visibilitychange', refresh)
    cleanup(() => {
      cancel()
      document.removeEventListener('visibilitychange', refresh)
    })
    void refresh()
  }, { immediate: true, flush: 'sync' })
  return preview
}

// Divide the confirmed CNY payable (including fees/discounts) by the exact
// reference, rounding once for display only. No payment is made with this value.
export function estimateUSDT(payable: string, rate: string): string | null {
  if (!/^\d{1,20}(?:\.\d{1,8})?$/.test(payable) || !/^[1-9]\d?(?:\.\d{1,8})?$/.test(rate)) return null
  const scaled = (value: string) => {
    const [whole, fraction = ''] = value.split('.')
    return BigInt(whole + fraction.padEnd(8, '0'))
  }
  const denominator = scaled(rate)
  const units = (scaled(payable) * 10000n + denominator / 2n) / denominator
  if (units <= 0n) return null
  const raw = units.toString().padStart(5, '0')
  return raw.slice(0, -4) + '.' + raw.slice(-4)
}
