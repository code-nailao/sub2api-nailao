import type { PlazaTranslate } from './tableMessages'
import type { PlazaHubModel, PlazaHubReferencePrice } from './types'

const units = new Set([
  'second', 'minute', 'million_tokens', 'image', 'million_characters', 'request',
  'megapixel_second', 'search_unit'
])
const variants = new Set([
  'video', 'video_with_audio', 'video_without_audio', 'video_input', 'reference',
  'input', 'output', 'audio', 'reference_image', 'minimum'
])

function decimal(value: unknown): value is string {
  return typeof value === 'string' && value.length <= 96 && /^(0|[1-9]\d*)(\.\d+)?$/.test(value)
}

// Reject incomplete prices instead of interpreting absent amounts as zero.
// Export only public fields, even if an old client cached additional metadata.
export function hubReferencePrices(hub: PlazaHubModel): PlazaHubReferencePrice[] {
  if (!Array.isArray(hub.reference_prices)) return []
  const result: PlazaHubReferencePrice[] = []
  for (const item of hub.reference_prices) {
    if (!item || !units.has(item.unit) || !decimal(item.usd) || !decimal(item.credit)) continue
    const { unit, variant, resolution, quality, usd, credit, estimated } = item
    if (variant !== undefined && variant !== '' && !variants.has(variant)) continue
    if (resolution !== undefined && (typeof resolution !== 'string' || !/^\d{1,5}(?:p|K)$/.test(resolution))) continue
    if (quality !== undefined && (typeof quality !== 'string' || !/^[a-z][a-z\d_-]{0,31}$/.test(quality))) continue
    if (estimated !== undefined && typeof estimated !== 'boolean') continue
    result.push({
      unit, usd, credit, ...(variant && { variant }), ...(resolution && { resolution }),
      ...(quality && { quality }), ...(estimated !== undefined && { estimated })
    })
  }
  return result
}

export function hubPriceUnit(price: PlazaHubReferencePrice, t: PlazaTranslate): string {
  return t(`modelPlaza.hub.priceUnits.${price.unit}`)
}

export function hubPriceVariant(price: PlazaHubReferencePrice, t: PlazaTranslate): string {
  if (!price.variant) return ''
  const variant = price.variant === 'video_input' && price.unit === 'second' && !price.estimated
    ? 'input_seconds' : price.variant
  return t(`modelPlaza.hub.variants.${variant}`)
}

const seconds = new Intl.NumberFormat('en-US', { maximumSignificantDigits: 4, useGrouping: false })
const other = new Intl.NumberFormat('en-US', { maximumSignificantDigits: 8, useGrouping: false })

export function formatHubPrice(amount: string, unit: string): string {
  return (unit === 'second' ? seconds : other).format(Number(amount))
}
