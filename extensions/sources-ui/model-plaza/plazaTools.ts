import type { ModelPlazaGroup, PlazaTool, PlazaToolPricing } from './types'
import { groupSegment, isDomesticModel, type DomesticMatcher } from './plazaDisplay'

export interface PlazaToolRow {
  key: string
  group: ModelPlazaGroup
  pricing: PlazaToolPricing
}

export type PlazaToolNames = Record<PlazaTool, string>

const toolUnits: Record<PlazaTool, PlazaToolPricing['unit']> = {
  search: 'per_1k_requests',
  fetch: 'per_1k_requests',
  ocr: 'per_1k_pages',
  asr: 'per_hour',
  tts: 'per_10k_chars'
}

const jsonHeader = `  -H 'Content-Type: application/json'`
const toolRequestArgs: Record<PlazaTool, string[]> = {
  search: [jsonHeader, `  -d '{"query":"Vue documentation","count":3}'`],
  fetch: [jsonHeader, `  -d '{"url":"https://YOUR_PUBLIC_PAGE"}'`],
  ocr: ["  -F 'file=@document.pdf'", "  -F 'purpose=text_recognition'"],
  asr: ["  -F 'file=@audio.wav'"],
  tts: [jsonHeader, `  -d '{"text":"Hello","format":"wav"}'`, '  --fail --output speech.wav']
}

export function plazaToolRequest(tool: PlazaTool) {
  return { method: 'POST', endpoint: `/v1/tools/${tool}` } as const
}

export function plazaToolCurl(tool: PlazaTool): string {
  const { method, endpoint } = plazaToolRequest(tool)
  return [
    `curl -X ${method} "$YOUR_MAIN_ORIGIN${endpoint}"`,
    '  -H "Authorization: Bearer $YOUR_API_KEY"',
    ...toolRequestArgs[tool]
  ].join(' \\\n')
}

/** Keep tool quantities out of the token-model price and export pipeline. */
export function buildPlazaToolRows(groups: ModelPlazaGroup[]): PlazaToolRow[] {
  return groups.flatMap((group) => (group.model_hub ? [] : group.tool_pricing ?? [])
    .filter((pricing) =>
      pricing.currency === 'CNY' &&
      Object.prototype.hasOwnProperty.call(toolUnits, pricing.tool) &&
      toolUnits[pricing.tool] === pricing.unit &&
      Number.isFinite(pricing.price) && pricing.price >= 0
    )
    .map((pricing) => ({ key: `${group.id}:${pricing.tool}`, group, pricing })))
}

export function filterPlazaToolRows(
  rows: PlazaToolRow[],
  groupId: number | 'all',
  platform: string,
  search: string,
  names: PlazaToolNames,
  isDomestic: DomesticMatcher = isDomesticModel
): PlazaToolRow[] {
  const query = search.trim().toLowerCase()
  return rows.filter(({ group, pricing }) =>
    (groupId === 'all' || group.id === groupId) &&
    (platform === 'all' || groupSegment(group, isDomestic) === platform) &&
    (!query || `deepseek-${pricing.tool} ${names[pricing.tool]}`.toLowerCase().includes(query))
  )
}

export function formatPlazaToolPrice(price: number): string {
  if (price > 0 && price < 1e-8) return '< ¥0.00000001'
  return `¥${new Intl.NumberFormat('zh-CN', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 8
  }).format(price)}`
}
