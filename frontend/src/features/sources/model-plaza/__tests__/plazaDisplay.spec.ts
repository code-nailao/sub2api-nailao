import { describe, expect, it } from 'vitest'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import {
  buildPlazaRows,
  comparablePrice,
  CN_SEGMENT,
  createDomesticMatcher,
  groupSegment,
  isDomesticModel,
  isDomesticSection,
  offeringRate,
  officialPrice,
  officialIntervals,
  pricingCurrency,
  hasComparableOfferings,
  sortPlazaRows,
  paidPrice,
  rowSegment,
  sortPlatforms,
  tierLabel,
  type PlazaOffering
} from '../plazaDisplay'

const PER_MILLION = 1_000_000

function model(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'gpt-test',
    platform: 'openai',
    pricing: {
      billing_mode: 'token',
      input_price: 5e-6,
      output_price: 3e-5,
      cache_write_price: null,
      cache_read_price: 5e-7,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: []
    },
    official_pricing: {
      input_price: 5e-6,
      output_price: 3e-5,
      cache_write_price: null,
      cache_read_price: 5e-7
    },
    ...overrides
  }
}

function group(overrides: Partial<ModelPlazaGroup> = {}): ModelPlazaGroup {
  return {
    id: 1,
    name: 'Group A',
    description: '',
    platform: 'openai',
    subscription_type: 'standard',
    rate_multiplier: 0.1,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    long_context_pricing_enabled: true,
    models: [],
    ...overrides
  }
}

describe('buildPlazaRows', () => {
  it('lists a model once and picks the lowest paid price across groups', () => {
    const expensive = group({ id: 1, name: 'Expensive', rate_multiplier: 0.5, models: [model()] })
    const cheap = group({ id: 2, name: 'Cheap', rate_multiplier: 0.05, models: [model()] })

    const rows = buildPlazaRows([expensive, cheap], 'all')

    expect(rows).toHaveLength(1)
    expect(rows[0].offerings.map((o) => o.group.name)).toEqual(['Cheap', 'Expensive'])
    expect(rows[0].primary.group.name).toBe('Cheap')
  })

  it('keeps the personal rate as the primary effective rate', () => {
    const personal = group({
      id: 3,
      name: 'Personal',
      rate_multiplier: 0.3,
      user_rate_multiplier: 0.2,
      models: [model()]
    })

    const rows = buildPlazaRows([personal], 'all')

    expect(rows[0].primary.rate).toBe(0.2)
    expect(rows[0].primary.personal).toBe(true)
  })

  it('keeps only the selected group under the group lens', () => {
    const a = group({ id: 1, name: 'A', rate_multiplier: 0.1, models: [model({ name: 'a' })] })
    const b = group({ id: 2, name: 'B', rate_multiplier: 0.2, models: [model({ name: 'b' })] })

    const rows = buildPlazaRows([a, b], 2)

    expect(rows.map((row) => row.name)).toEqual(['b'])
    expect(rows[0].primary.group.id).toBe(2)
  })

  it('compares image billed models by their unit price', () => {
    const image = model({
      name: 'image-model',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: 0.04,
        image_output_price: null,
        per_request_price: null,
        intervals: []
      }
    })
    const offering: PlazaOffering = { group: group(), model: image, rate: 1, personal: false }

    expect(comparablePrice(offering)).toBeCloseTo(0.04)
  })
})

describe('paidPrice / offeringRate', () => {
  it('multiplies the token price by the group rate', () => {
    const offering: PlazaOffering = { group: group({ rate_multiplier: 0.035 }), model: model(), rate: 0.035, personal: false }

    expect(paidPrice(5e-6, offering)).toBe('$0.175')
  })

  it('uses the image rate only when the group enables an independent image rate', () => {
    const image = model({
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: 0.04,
        image_output_price: null,
        per_request_price: null,
        intervals: []
      }
    })
    const shared: PlazaOffering = {
      group: group({ rate_multiplier: 0.5, image_rate_independent: false, image_rate_multiplier: 2 }),
      model: image,
      rate: 0.5,
      personal: false
    }
    const independent: PlazaOffering = {
      ...shared,
      group: group({ rate_multiplier: 0.5, image_rate_independent: true, image_rate_multiplier: 2 })
    }

    expect(offeringRate(shared)).toBe(0.5)
    expect(offeringRate(independent)).toBe(2)
  })

  it('formats long official decimals without noise', () => {
    const offering: PlazaOffering = { group: group({ rate_multiplier: 1 }), model: model(), rate: 1, personal: false }

    expect(paidPrice(2.948069751e-6, offering)).toBe('$2.94807')
    expect(paidPrice(5e-6 * PER_MILLION, { ...offering, rate: 1 / PER_MILLION })).toBe('$5')
  })
})

describe('price currencies', () => {
  it('formats CNY prices without an exchange-rate conversion and preserves explicit USD', () => {
    const cn = model({ name: 'glm-test', pricing_currency: 'CNY' })
    const offer: PlazaOffering = { group: group(), model: cn, rate: 0.1, personal: false }
    expect(paidPrice(8e-6, offer)).toBe('¥0.8')
    expect(paidPrice(0, offer)).toBe('¥0')
    expect(paidPrice(null, offer)).toBe('-')
    expect(officialPrice(8e-6, 'CNY')).toBe('¥8')
    expect(officialPrice(1.4e-6)).toBe('$1.4')
    expect(pricingCurrency({ ...cn, pricing_currency: 'USD' })).toBe('USD')
    expect(pricingCurrency(model({ name: 'glm-test' }))).toBe('CREDIT')
    expect(pricingCurrency(model({ name: 'foreign-test' }))).toBe('CREDIT')
  })

  it('resolves official intervals only from same-name reference fields', () => {
    const reference = model({ official_pricing: {
      currency: 'CNY', input_price: 10e-6, output_price: 20e-6, cache_write_price: 4e-6,
      cache_write_1h_price: 8e-6, cache_read_price: 1e-6, image_input_price: 12e-6,
      intervals: [{ min_tokens: 0, max_tokens: null, input_price: null, output_price: 0,
        cache_write_price: 6e-6, cache_read_price: null, per_request_price: null, input_multiplier: 5 }],
    } })
    const tier = officialIntervals(reference)[0]
    expect(tier.input_price).toBe(10e-6)
    expect(tier.output_price).toBe(0)
    expect(tier.cache_write_price).toBe(6e-6)
    expect(tier.cache_write_1h_price).toBe(8e-6)
    expect(tier.cache_write_12h_price).toBeNull()
    expect(tier.image_input_price).toBe(12e-6)
  })

  it('never chooses a cheaper-looking amount in another currency', () => {
    const rows = buildPlazaRows([
      group({ id: 1, rate_multiplier: 1, models: [model({ pricing_currency: 'CNY' })] }),
      group({ id: 2, rate_multiplier: 0.1, models: [model({ pricing_currency: 'USD' })] }),
    ], 'all')
    expect(rows[0].primary.group.id).toBe(1)
    expect(hasComparableOfferings(rows[0])).toBe(false)
  })

  it('does not sort mixed official currencies as comparable numeric amounts', () => {
    const rows = buildPlazaRows([group({ models: [
      model({ name: 'a-model', official_pricing: { currency: 'CNY', input_price: null, output_price: 100e-6, cache_write_price: null, cache_read_price: null } }),
      model({ name: 'z-model', official_pricing: { currency: 'USD', input_price: null, output_price: 1e-6, cache_write_price: null, cache_read_price: null } }),
    ] })], 'all')
    expect(sortPlazaRows(rows).map((row) => row.name)).toEqual(['a-model', 'z-model'])
  })
})

describe('rowSegment', () => {
  it('moves domestic models served by OpenAI groups into the Chinese segment', () => {
    const rows = buildPlazaRows([group({ models: [model({ name: 'deepseek-v4-pro', platform: 'openai' })] })], 'all')

    expect(rowSegment(rows[0])).toBe(CN_SEGMENT)
  })

  it('keeps native DeepSeek groups under their own platform', () => {
    const rows = buildPlazaRows(
      [group({ platform: 'deepseek', models: [model({ name: 'deepseek-v4-pro', platform: 'deepseek' })] })],
      'all'
    )

    expect(rowSegment(rows[0])).toBe('deepseek')
  })

  it('leaves foreign models on OpenAI', () => {
    const rows = buildPlazaRows([group({ models: [model({ name: 'gpt-6.2-sol' })] })], 'all')

    expect(rowSegment(rows[0])).toBe('openai')
  })
})

describe('groupSegment', () => {
  it('moves an all-domestic OpenAI group into the Chinese segment', () => {
    const target = group({
      models: [model({ name: 'glm-5.3', platform: 'openai' }), model({ name: 'kimi-k3', platform: 'openai' })]
    })
    expect(groupSegment(target)).toBe(CN_SEGMENT)
  })

  it('keeps a native Zhipu group separate', () => {
    const target = group({ platform: 'zhipu', models: [model({ name: 'glm-5.3', platform: 'zhipu' })] })
    expect(groupSegment(target)).toBe('zhipu')
  })

  it('does not move a mixed OpenAI group', () => {
    const target = group({ models: [model({ name: 'gpt-6.2-sol' }), model({ name: 'glm-5.3' })] })
    expect(groupSegment(target)).toBe('openai')
  })
})

describe('domestic matcher', () => {
  it('uses the configured prefixes instead of the built-in list', () => {
    const isDomestic = createDomesticMatcher(['longcat', 'spark'])

    expect(isDomestic('longcat-1')).toBe(true)
    expect(isDomestic('SPARK-4')).toBe(true)
    expect(isDomestic('deepseek-v4-pro')).toBe(false)
  })

  it('falls back to the built-in list when the setting is empty', () => {
    expect(createDomesticMatcher([])('qwen3.8')).toBe(true)
    expect(createDomesticMatcher(null)('kimi-k3')).toBe(true)
    expect(isDomesticModel('glm-5.3')).toBe(true)
  })

  it('requires a non-letter after the prefix', () => {
    const isDomestic = createDomesticMatcher(['hy'])

    expect(isDomestic('hy3')).toBe(true)
    expect(isDomestic('hystrix')).toBe(false)
  })

  it('segments groups with the configured matcher', () => {
    const isDomestic = createDomesticMatcher(['longcat'])
    const custom = group({ models: [model({ name: 'longcat-1', platform: 'openai' })] })
    const legacy = group({ models: [model({ name: 'glm-5.3', platform: 'openai' })] })

    expect(groupSegment(custom, isDomestic)).toBe(CN_SEGMENT)
    expect(groupSegment(legacy, isDomestic)).toBe('openai')
  })
})

describe('isDomesticSection', () => {
  it('marks a section made only of domestic models', () => {
    const rows = buildPlazaRows(
      [group({ platform: 'deepseek', models: [model({ name: 'deepseek-v4-pro', platform: 'deepseek' })] })],
      'all'
    )

    expect(isDomesticSection(rows)).toBe(true)
  })

  it('rejects a section that contains a foreign model', () => {
    const rows = buildPlazaRows([group({ models: [model({ name: 'gpt-6.2-sol' })] })], 'all')

    expect(isDomesticSection(rows)).toBe(false)
  })

  it('rejects an empty section', () => {
    expect(isDomesticSection([])).toBe(false)
  })
})

describe('tierLabel / sortPlatforms', () => {
  it('prefers the backend tier label and falls back to token ranges', () => {
    expect(tierLabel({ min_tokens: 0, max_tokens: 272000, tier_label: '≤272K' } as never)).toBe('≤272K')
    expect(tierLabel({ min_tokens: 0, max_tokens: 272000 } as never)).toBe('≤272K')
    expect(tierLabel({ min_tokens: 272000, max_tokens: null } as never)).toBe('>272K')
  })

  it('keeps the known platform order and appends unknown ones', () => {
    expect(sortPlatforms(['zhipu', 'openai', 'custom', 'anthropic'])).toEqual([
      'openai',
      'anthropic',
      'zhipu',
      'custom'
    ])
  })
})
