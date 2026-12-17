import { describe, expect, it } from 'vitest'
import { estimateInvoice, parseCents, parseRateBps, type EstimateInput } from './estimate'

const example: EstimateInput = {
  total: '58.18', bonus: '12.89', balance: '3.00', taxBps: 625, serviceRate: ''
}

describe('Invoice estimates in cents', () => {
  it('excludes the bonus and splits the combined receipt without changing the balance', () => {
    expect(estimateInvoice(example)).toMatchObject({
      paid: 4529, net: 4263, tax: 266, fee: 0, remaining: 300, shortfall: 0
    })
  })

  it('uses the combined online payment for both the tax split and the independent fee', () => {
    const direct = { ...example, mode: 'direct', received: '0.14', taxBps: 1200, serviceRate: '25' } as const
    expect(estimateInvoice(direct)).toMatchObject({
      paid: 14, net: 13, tax: 1, serviceBps: 2500, fee: 4, remaining: 296
    })
    expect(estimateInvoice({ ...direct, received: '0' })).toMatchObject({
      paid: 0, net: 0, tax: 0, fee: 0, remaining: 300
    })
  })

  it('never falls back to the credit fields for a missing or invalid direct payment', () => {
    for (const received of ['', '-1', '1.001', '1e2']) {
      expect(estimateInvoice({ ...example, mode: 'direct', received })).toMatchObject({
        paid: undefined, tax: undefined, net: undefined, fee: undefined, remaining: undefined, balance: 300
      })
    }
  })

  it('rounds the net amount up at half a cent and assigns the remainder to tax', () => {
    const combined = estimateInvoice({ ...example, total: '0.29', bonus: '0.15', taxBps: 1200 })
    expect(combined).toMatchObject({ paid: 14, net: 13, tax: 1 })
  })

  it('uses the independent service rate on receipts regardless of the tax treatment', () => {
    for (const taxBps of [625, 0, null, undefined]) {
      const result = estimateInvoice({ ...example, taxBps, serviceRate: '2.5' })
      expect(result).toMatchObject({ fee: 113, remaining: 187 })
      if (taxBps === null || taxBps === 0) expect(result).toMatchObject({ net: 4529, tax: 0 })
      if (taxBps === undefined) expect(result.tax).toBeUndefined()
    }
  })

  it('rounds a separate fee only once and distinguishes exact coverage from a shortfall', () => {
    const input = { ...example, total: '0.20', bonus: '0', serviceRate: '2.50', balance: '0.01' }
    expect(estimateInvoice({ ...input, total: '0.19' })).toMatchObject({ fee: 0, remaining: 1 })
    expect(estimateInvoice(input)).toMatchObject({ fee: 1, remaining: 0, shortfall: 0 })
    expect(estimateInvoice({ ...input, balance: '0' })).toMatchObject({ fee: 1, shortfall: 1 })
  })

  it('does not invent a principal for an all-bonus credit or clamp an excessive bonus', () => {
    expect(estimateInvoice({ ...example, bonus: example.total, serviceRate: '1' }))
      .toMatchObject({ paid: 0, net: 0, tax: 0, fee: 0 })
    expect(estimateInvoice({ ...example, bonus: '58.19' }))
      .toMatchObject({ exceedsTotal: true, paid: undefined, tax: undefined, fee: undefined })
  })

  it('keeps cent precision when the products exceed the safe integer range', () => {
    const result = estimateInvoice({ ...example, total: '999999999999.99', bonus: '0', taxBps: 10000, serviceRate: '50' })
    expect(result).toMatchObject({ net: 50000000000000, tax: 49999999999999, fee: 50000000000000 })
  })

  it('supports hundredths of a percent and rejects invalid percentages', () => {
    expect(parseRateBps('0.01')).toBe(1)
    expect(parseRateBps('100')).toBe(10000)
    for (const raw of ['', '-1', '100.01', '1e2', '2.345']) expect(parseRateBps(raw)).toBeUndefined()
  })

  it('keeps invalid rule rates out of the split without affecting the fee', () => {
    for (const taxBps of [-10000, 0.1, NaN, 10001]) {
      expect(estimateInvoice({ ...example, taxBps, serviceRate: '2.5' }))
        .toMatchObject({ tax: undefined, net: undefined, fee: 113 })
    }
  })

  it('rejects malformed digits and leaves unrelated results available', () => {
    for (const raw of ['', ' ', '.', '-1', 'NaN', '1e3', '8.001', '0x10', '90071992547409.92']) {
      expect(parseCents(raw)).toBeUndefined()
    }
    expect(parseCents(' 0.01 ')).toBe(1)
    expect(parseCents('.05')).toBe(5)
    expect(parseCents('2.')).toBe(200)
    expect(estimateInvoice({ ...example, serviceRate: '-1' }))
      .toMatchObject({ tax: 266, fee: undefined, remaining: undefined })
    expect(estimateInvoice({ ...example, balance: '' }))
      .toMatchObject({ tax: 266, fee: 0, remaining: undefined })
  })
})
