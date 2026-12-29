import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { estimateUSDT, useUSDTReference } from '../useUSDTReference'

const getUSDTReference = vi.hoisted(() => vi.fn())
vi.mock('@/api/payment', () => ({ paymentAPI: { getUSDTReference } }))

const sample = {
  source: 'binance_reference', rate: '6.12345678', payment_type: 'usdt_bsc',
  fetched_at: '2025-01-01T12:00:00Z', refresh_after_ms: 12000, order_timeout_minutes: 15,
  source_url: 'https://example.invalid/rates',
}

describe('estimated USDT quantities', () => {
  it('keeps the rate and payable decimal-exact until the final four digits', () => {
    expect(estimateUSDT('0.01', '16')).toBe('0.0006')
    expect(estimateUSDT('0.01', '8')).toBe('0.0013')
    expect(estimateUSDT('12345678912345678.99', '10')).toBe('1234567891234567.8990')
    expect(estimateUSDT('100.00', '6.12345678')).toBe('16.3306')
    expect(estimateUSDT('0', '6')).toBeNull()
    expect(estimateUSDT('20', '0')).toBeNull()
    expect(estimateUSDT('1e2', '6')).toBeNull()
  })
})

describe('USDT display reference lifecycle', () => {
  let scope: ReturnType<typeof effectScope>
  beforeEach(() => {
    scope = effectScope()
    vi.useFakeTimers()
    getUSDTReference.mockReset().mockResolvedValue({ data: sample })
  })
  afterEach(() => {
    scope.stop()
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('discards late results across networks; a gateway-priced method stays unchanged', async () => {
    const method = ref('usdt_tron')
    let first!: (result: unknown) => void
    getUSDTReference.mockReturnValueOnce(new Promise(resolve => { first = resolve }))
    const current = scope.run(() => useUSDTReference(method))!
    method.value = 'usdt_bsc'
    await flushPromises()
    expect(getUSDTReference.mock.calls[0][1].aborted).toBe(true)
    first({ data: { ...sample, payment_type: 'usdt_tron' } })
    await flushPromises()
    expect(current.value?.reference).toEqual(sample)
    getUSDTReference.mockResolvedValueOnce({ data: null })
    method.value = 'usdt_ethereum'
    expect(current.value?.reference).toBeUndefined()
    await flushPromises()
    expect(current.value).toBeUndefined()
    method.value = 'alipay'
    await vi.advanceTimersByTimeAsync(60000)
    expect(getUSDTReference).toHaveBeenCalledTimes(3)
  })

  it('uses remaining cache lifetime, pauses hidden tabs, and stops on scope disposal', async () => {
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    const current = scope.run(() => useUSDTReference(ref('usdt_bsc')))!
    await flushPromises()
    await vi.advanceTimersByTimeAsync(11999)
    expect(getUSDTReference).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(getUSDTReference).toHaveBeenCalledTimes(2)
    hidden.mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))
    expect(current.value).toBeUndefined()
    await vi.advanceTimersByTimeAsync(60000)
    expect(getUSDTReference).toHaveBeenCalledTimes(2)
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(current.value?.reference).toEqual(sample)
    scope.stop()
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(60000)
    expect(getUSDTReference).toHaveBeenCalledTimes(3)
  })

  it.each([
    { rate: '0' }, { rate: '-1' }, { rate: '1.123456789' }, { payment_type: 'usdt_tron' },
    { source: 'gateway' }, { source_url: 'javascript:void(0)' }, { source_url: 'http://example.invalid' },
    { refresh_after_ms: 0 }, { order_timeout_minutes: -1 }, { fetched_at: 'unknown' },
  ])('does not render an unusable reference: %o', async fields => {
    getUSDTReference.mockResolvedValueOnce({ data: { ...sample, ...fields } })
    const current = scope.run(() => useUSDTReference(ref('usdt_bsc')))!
    await flushPromises()
    expect(current.value).toEqual({ method: 'usdt_bsc', loading: false })
  })
})
