import { describe, expect, it, vi } from 'vitest'
vi.mock('@/api/client', () => ({ apiClient: {} }))
import { referencePriceDraft, referencePricePayload, type ReferencePriceEntry } from '../referencePrices'

function entry(overrides: Partial<ReferencePriceEntry> = {}): ReferencePriceEntry {
  return {
    platform: 'kimi', model: 'sample-model', currency: 'CNY', input_price: 1.35e-5,
    output_price: 6.7e-5, cache_read_price: 2.1e-6, cache_write_price: 1.3e-5,
    cache_write_1h_price: 2.6e-5, cache_write_12h_price: null, image_input_price: 1.3e-5,
    image_output_price: null, intervals: [], source_url: '', basis: '', verified_at: '', ...overrides
  }
}

describe('reference-price editor conversion', () => {
  it('round-trips per-token rates through per-million fields once, including zero and null', () => {
    const original = entry({ cache_read_price: 2e-10, image_output_price: 0 })
    const draft = referencePriceDraft(original)
    expect(draft.input_price).toBe('13.5')
    expect(draft.cache_read_price).toBe('0.0002')
    expect(draft.image_output_price).toBe('0')
    expect(draft.cache_write_12h_price).toBe('')
    expect(referencePricePayload([draft], 'revision-a')).toEqual({ entries: [original], revision: 'revision-a' })
  })

  it('preserves high precision instead of rounding unrelated fields during a save', () => {
    const original = entry({ input_price: 1.234567890123456e-6, cache_read_price: 1.0000000000000002e-7 })
    expect(referencePricePayload([referencePriceDraft(original)], 'r').entries[0]).toEqual(original)
  })

  it('round-trips tier prices without scaling token bounds or labels', () => {
    const original = entry({ intervals: [
      { ...entry(), min_tokens: 0, max_tokens: 32000, tier_label: 'short' },
      { ...entry({ input_price: 2e-5 }), min_tokens: 32000, max_tokens: null, tier_label: 'long' }
    ].map(({ platform: _platform, model: _model, currency: _currency, intervals: _intervals, source_url: _source, basis: _basis, verified_at: _date, ...iv }) => iv) })
    const draft = referencePriceDraft(original)
    expect(JSON.parse(draft.intervalsText)[0]).toMatchObject({ min_tokens: 0, max_tokens: 32000, input_price: 13.5 })
    expect(referencePricePayload([draft], 'r').entries[0]).toEqual(original)
  })

  it.each(['-1', 'Infinity', 'NaN', '1e999', '0x10', 'price'])('rejects invalid price %s', value => {
    const draft = referencePriceDraft(entry())
    draft.input_price = value
    expect(() => referencePricePayload([draft], 'r')).toThrow('invalidPrice')
  })

  it('rejects duplicate case-insensitive model identities and wildcard models', () => {
    const a = referencePriceDraft(entry()), b = referencePriceDraft(entry({ platform: 'KIMI', model: ' SAMPLE-MODEL ' }))
    expect(() => referencePricePayload([a, b], 'r')).toThrow('duplicate')
    a.model = 'sample-*'
    expect(() => referencePricePayload([a], 'r')).toThrow('invalidIdentity')
  })

  it('rejects unsupported tier keys and discontinuous bounds', () => {
    const draft = referencePriceDraft(entry())
    draft.intervalsText = '[{"min_tokens":0,"max_tokens":10,"input_multiplier":2}]'
    expect(() => referencePricePayload([draft], 'r')).toThrow('invalidIntervals')
    draft.intervalsText = '[{"min_tokens":0,"max_tokens":10},{"min_tokens":20,"max_tokens":null}]'
    expect(() => referencePricePayload([draft], 'r')).toThrow('invalidIntervals')
  })

  it('rejects source URLs containing credentials or query parameters', () => {
    const draft = referencePriceDraft(entry())
    for (const source of ['http://example.com/pricing', 'https://user:pass@example.com', 'https://example.com/pricing?token=x']) {
      draft.source_url = source
      expect(() => referencePricePayload([draft], 'r')).toThrow('invalidSource')
    }
  })

  it('requires a price for an entry but permits clearing all entries explicitly', () => {
    const draft = referencePriceDraft()
    draft.model = 'sample-model'
    expect(() => referencePricePayload([draft], 'r')).toThrow('emptyPrices')
    expect(referencePricePayload([], 'r')).toEqual({ entries: [], revision: 'r' })
  })
})
