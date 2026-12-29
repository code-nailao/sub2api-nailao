import type { AdminGroup, DeepSeekToolPricing } from '@/types'

export const toolUnits = {
  search: 'per_1k_requests', fetch: 'per_1k_requests', ocr: 'per_1k_pages',
  asr: 'per_hour', tts: 'per_10k_chars'
} as const
type Tool = keyof typeof toolUnits
export const groupTools = Object.keys(toolUnits) as Tool[]

export function readToolPrices(group?: AdminGroup) {
  const cfg = group?.deepseek_tools
  const prices: Record<Tool, number | null> = {
    search: null, fetch: null, ocr: null, asr: null, tts: null
  }
  if (group?.platform !== 'deepseek') return { legacy: false, prices }
  const entries = group.model_pricing?.filter((p): p is DeepSeekToolPricing => p.billing_mode === 'tool') ?? []
  if (entries.length) {
    for (const tool of groupTools) {
      prices[tool] = entries.find(p => p.models[0] === `deepseek-tools-${tool}`)?.tool_price ?? null
    }
    return { legacy: false, prices }
  }
  prices.search = group.search_price_per_1k ?? null
  prices.fetch = cfg?.fetch_price_per_1k ?? null
  prices.ocr = cfg?.ocr_price_per_1k_pages ?? null
  prices.asr = cfg?.asr_price_per_hour ?? null
  prices.tts = cfg?.tts_price_per_10k_chars ?? null
  return { legacy: groupTools.some(tool => prices[tool] != null), prices }
}

export type ToolPrices = ReturnType<typeof readToolPrices>

export function migrateToolPrices(draft: ToolPrices, rate: number) {
  if (!draft.legacy || !Number.isFinite(rate) || rate <= 0) return
  for (const tool of groupTools) {
    const price = draft.prices[tool]
    if (price != null) draft.prices[tool] = price / rate
  }
  draft.legacy = false
}

export function toolPricingEntries(draft: ToolPrices): DeepSeekToolPricing[] {
  if (draft.legacy) return []
  return groupTools.flatMap(tool => {
    const price = draft.prices[tool]
    if (price == null) return []
    return [{
      platform: 'deepseek' as const, models: [`deepseek-tools-${tool}`] as [string],
      billing_mode: 'tool' as const, tool_unit: toolUnits[tool], tool_price: price
    }]
  })
}
