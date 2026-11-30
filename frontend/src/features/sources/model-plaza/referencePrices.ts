import { apiClient } from '@/api/client'

export const referencePriceKeys = [
  'input_price', 'output_price', 'cache_write_price', 'cache_write_1h_price',
  'cache_write_12h_price', 'cache_read_price', 'image_input_price', 'image_output_price'
] as const
export type ReferencePriceKey = typeof referencePriceKeys[number]
export type ReferencePrices = Record<ReferencePriceKey, number | null>
export interface ReferencePriceInterval extends ReferencePrices {
  min_tokens: number
  max_tokens: number | null
  tier_label?: string
}
export interface ReferencePriceEntry extends ReferencePrices {
  platform: string
  model: string
  currency: 'CNY' | 'USD'
  intervals?: ReferencePriceInterval[]
  source_url?: string
  basis?: string
  verified_at?: string
}
export interface ReferencePriceDocument { entries: ReferencePriceEntry[]; revision: string }
export interface ReferencePriceDraft extends Record<ReferencePriceKey, string> {
  id: number
  platform: string
  model: string
  currency: 'CNY' | 'USD'
  source_url: string
  basis: string
  verified_at: string
  intervalsText: string
  expanded: boolean
}

const endpoint = '/admin/settings/model-plaza-reference-prices'
let nextDraftId = 0
/** Shift the decimal exponent without multiplying floats or trimming valid digits. */
function shiftDecimal(value: string | number, exponent: number): number {
  const [coefficient, power = '0'] = String(value).toLowerCase().split('e')
  return Number(`${coefficient}e${Number(power) + exponent}`)
}

export const referencePricesAPI = {
  async get(): Promise<ReferencePriceDocument> {
    const { data } = await apiClient.get<ReferencePriceDocument>(endpoint)
    if (!Array.isArray(data?.entries) || typeof data.revision !== 'string') throw new Error('Invalid reference-price response')
    return data
  },
  async put(document: ReferencePriceDocument): Promise<ReferencePriceDocument> {
    const { data } = await apiClient.put<ReferencePriceDocument>(endpoint, document)
    if (!Array.isArray(data?.entries) || typeof data.revision !== 'string') throw new Error('Invalid reference-price response')
    return data
  }
}

export class ReferencePriceValidationError extends Error {
  constructor(public code: string, public row: number) { super(code) }
}

export function referencePriceDraft(entry?: ReferencePriceEntry): ReferencePriceDraft {
  const draft: ReferencePriceDraft = {
    id: ++nextDraftId, platform: entry?.platform ?? 'deepseek', model: entry?.model ?? '',
    currency: entry?.currency ?? 'CNY', source_url: entry?.source_url ?? '',
    basis: entry?.basis ?? '', verified_at: entry?.verified_at ?? '', expanded: false,
    intervalsText: '', input_price: '', output_price: '', cache_write_price: '',
    cache_write_1h_price: '', cache_write_12h_price: '', cache_read_price: '',
    image_input_price: '', image_output_price: ''
  }
  for (const key of referencePriceKeys) draft[key] = entry?.[key] == null ? '' : String(shiftDecimal(entry[key], 6))
  if (entry?.intervals?.length) {
    draft.intervalsText = JSON.stringify(entry.intervals.map(interval => {
      const scaled = { ...interval }
      for (const key of referencePriceKeys) {
        if (scaled[key] != null) scaled[key] = shiftDecimal(scaled[key], 6)
      }
      return scaled
    }), null, 2)
  }
  return draft
}

function parsePrice(value: unknown, row: number): number | null {
  if (value === null || value === undefined || value === '') return null
  if (typeof value !== 'number' && typeof value !== 'string') throw new ReferencePriceValidationError('invalidPrice', row)
  const raw = String(value).trim()
  if (raw === '') return null
  if (!/^(?:\d+(?:\.\d*)?|\.\d+)(?:e[+-]?\d+)?$/i.test(raw)) throw new ReferencePriceValidationError('invalidPrice', row)
  const number = Number(raw)
  if (!Number.isFinite(number) || number < 0) throw new ReferencePriceValidationError('invalidPrice', row)
  const perToken = shiftDecimal(raw, -6)
  if (!Number.isFinite(perToken) || number > 0 && perToken === 0) throw new ReferencePriceValidationError('invalidPrice', row)
  return perToken
}

function parseIntervals(raw: string, row: number): ReferencePriceInterval[] {
  if (!raw.trim()) return []
  let value: unknown
  try { value = JSON.parse(raw) } catch { throw new ReferencePriceValidationError('invalidIntervals', row) }
  if (!Array.isArray(value) || value.length > 32) throw new ReferencePriceValidationError('invalidIntervals', row)
  const allowed = new Set<string>(['min_tokens', 'max_tokens', 'tier_label', ...referencePriceKeys])
  let expectedMin: number | null = 0
  return value.map(interval => {
    if (!interval || typeof interval !== 'object' || Array.isArray(interval) || Object.keys(interval).some(key => !allowed.has(key))) {
      throw new ReferencePriceValidationError('invalidIntervals', row)
    }
    const min = interval.min_tokens, max = interval.max_tokens
    if (!Number.isSafeInteger(min) || min < 0 || min !== expectedMin ||
      !(max === null || Number.isSafeInteger(max) && max > min) ||
      interval.tier_label != null && typeof interval.tier_label !== 'string') {
      throw new ReferencePriceValidationError('invalidIntervals', row)
    }
    expectedMin = max
    const result = { min_tokens: min, max_tokens: max, tier_label: interval.tier_label ?? '' } as ReferencePriceInterval
    for (const key of referencePriceKeys) result[key] = parsePrice(interval[key], row)
    return result
  })
}

export function referencePricePayload(drafts: ReferencePriceDraft[], revision: string): ReferencePriceDocument {
  if (drafts.length > 1000) throw new ReferencePriceValidationError('tooMany', 1)
  const seen = new Set<string>()
  const entries = drafts.map((draft, index) => {
    const row = index + 1, platform = draft.platform.trim().toLowerCase(), model = draft.model.trim().toLowerCase()
    if (!/^[a-z0-9][a-z0-9_-]{0,49}$/.test(platform) || !/^[a-z0-9][a-z0-9._:/-]{0,255}$/.test(model)) {
      throw new ReferencePriceValidationError('invalidIdentity', row)
    }
    const identity = `${platform}:${model}`
    if (seen.has(identity)) throw new ReferencePriceValidationError('duplicate', row)
    seen.add(identity)
    if (draft.currency !== 'CNY' && draft.currency !== 'USD') throw new ReferencePriceValidationError('invalidPrice', row)
    const entry = { platform, model, currency: draft.currency } as ReferencePriceEntry
    for (const key of referencePriceKeys) entry[key] = parsePrice(draft[key], row)
    entry.intervals = parseIntervals(draft.intervalsText, row)
    if (!referencePriceKeys.some(key => entry[key] != null) && !entry.intervals.some(iv => referencePriceKeys.some(key => iv[key] != null))) {
      throw new ReferencePriceValidationError('emptyPrices', row)
    }
    entry.source_url = draft.source_url.trim()
    if (entry.source_url) {
      try {
        const url = new URL(entry.source_url)
        if (entry.source_url.length > 2048 || url.protocol !== 'https:' || url.username || url.password || url.search || url.hash) throw new Error()
      } catch { throw new ReferencePriceValidationError('invalidSource', row) }
    }
    entry.basis = draft.basis.trim()
    if (new TextEncoder().encode(entry.basis).length > 2000) throw new ReferencePriceValidationError('invalidBasis', row)
    entry.verified_at = draft.verified_at.trim()
    if (entry.verified_at && (entry.verified_at.length > 40 || !/^\d{4}-\d{2}-\d{2}(?:T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))?$/.test(entry.verified_at) || Number.isNaN(Date.parse(entry.verified_at)))) {
      throw new ReferencePriceValidationError('invalidDate', row)
    }
    return entry
  })
  return { entries, revision }
}
