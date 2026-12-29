import { describe, expect, it } from 'vitest'
import type { ModelPlazaGroup, PlazaToolPricing } from '@/api/modelPlaza'
import { buildPlazaRows } from '../plazaDisplay'
import { buildPlazaCsv } from '../plazaExport'
import { buildPlazaToolRows, filterPlazaToolRows, formatPlazaToolPrice } from '../../../../../../extensions/sources-ui/model-plaza/plazaTools'

const names = {
  search: '联网搜索 Search', fetch: '网页抓取 Fetch', ocr: '文字识别 OCR',
  asr: '语音识别 ASR', tts: '语音合成 TTS'
}

function group(overrides: Partial<ModelPlazaGroup> = {}): ModelPlazaGroup {
  return {
    id: 1, name: 'Tool group', description: '', platform: 'deepseek', subscription_type: 'standard',
    rate_multiplier: 0.1, user_rate_multiplier: 0.01,
    peak_rate_enabled: true, peak_start: '08:00', peak_end: '20:00', peak_rate_multiplier: 4,
    is_exclusive: false, image_rate_independent: true, image_rate_multiplier: 2,
    video_rate_independent: true, video_rate_multiplier: 3, long_context_pricing_enabled: true,
    models: [], ...overrides
  }
}

const asr: PlazaToolPricing = { tool: 'asr', price: 0.987, unit: 'per_hour', currency: 'CNY' }

it('distinguishes a tiny positive quote from a free tool', () => {
  expect(formatPlazaToolPrice(4e-9)).toBe('< ¥0.00000001')
  expect(formatPlazaToolPrice(0)).toBe('¥0.00')
  expect(formatPlazaToolPrice(1e-8)).toBe('¥0.00000001')
  expect(formatPlazaToolPrice(0.376875)).toBe('¥0.376875')
})

describe('fixed tool pricing', () => {
  it('does not apply group, personal, peak or media multipliers', () => {
    const rows = buildPlazaToolRows([group({ tool_pricing: [asr] })])
    expect(rows[0].pricing.price).toBe(0.987)
    expect(formatPlazaToolPrice(rows[0].pricing.price)).toBe('¥0.987')
  })

  it('keeps free tools and omits unavailable, invalid or mismatched units', () => {
    const rows = buildPlazaToolRows([group({ tool_pricing: [
      { tool: 'search', price: 0, unit: 'per_1k_requests', currency: 'CNY' },
      { ...asr, price: Number.NaN },
      { ...asr, price: -1 },
      { ...asr, unit: 'per_1k_pages' }
    ] })])
    expect(rows.map(row => row.pricing.tool)).toEqual(['search'])
    expect(formatPlazaToolPrice(rows[0].pricing.price)).toBe('¥0.00')
    expect(buildPlazaToolRows([group()])).toEqual([])
  })

  it('applies group, platform, identifier and translated-name filters together', () => {
    const rows = buildPlazaToolRows([
      group({ tool_pricing: [asr] }),
      group({ id: 2, name: 'Other group', tool_pricing: [{ tool: 'tts', price: 2.34, unit: 'per_10k_chars', currency: 'CNY' }] })
    ])
    expect(filterPlazaToolRows(rows, 1, 'deepseek', 'ASR', names).map(row => row.group.id)).toEqual([1])
    expect(filterPlazaToolRows(rows, 'all', 'deepseek', '语音合成', names).map(row => row.group.id)).toEqual([2])
    expect(filterPlazaToolRows(rows, 'all', 'all', 'deepseek-asr', names)).toHaveLength(1)
    expect(filterPlazaToolRows(rows, 2, 'deepseek', 'asr', names)).toEqual([])
    expect(filterPlazaToolRows(rows, 'all', 'openai', '', names)).toEqual([])
  })

  it('does not manufacture model rows or alter their CSV output', () => {
    const original = group()
    const withTools = group({ tool_pricing: [asr] })
    expect(buildPlazaRows([withTools], 'all')).toEqual(buildPlazaRows([original], 'all'))
    expect(buildPlazaCsv(buildPlazaRows([withTools], 'all'), 'view'))
      .toBe(buildPlazaCsv(buildPlazaRows([original], 'all'), 'view'))
  })
})
