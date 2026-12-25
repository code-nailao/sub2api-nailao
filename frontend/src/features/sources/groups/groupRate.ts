// Both database columns are NUMERIC(10,4). Tool amounts use their own units.
const scale = 10_000

export function validGroupRate(value: unknown): value is number {
  return typeof value === 'number' && value >= 0.0001 && value <= 999999.9999 &&
    Math.round(value * scale) / scale === value
}

// Check the typed digits before conversion. For example, an extra nonzero
// digit beyond Number precision would otherwise silently disappear.
export function readGroupRate(field: HTMLInputElement): number | null {
  if (field.value === '') return field.validity.badInput ? Number.NaN : null
  const value = field.valueAsNumber
  if (!Number.isFinite(value)) return Number.NaN
  // Keep ordinary invalid drafts visible so the administrator can correct them.
  if (!validGroupRate(value) && value !== 0) return value
  const [mantissa, exponent = '0'] = field.value.toLowerCase().split('e')
  const decimalPlaces = (mantissa.split('.')[1] ?? '').length - Number(exponent)
  const trailingZeros = mantissa.replace('.', '').match(/0+$/)?.[0].length ?? 0
  if (decimalPlaces - trailingZeros > 4 && /[1-9]/.test(mantissa)) return Number.NaN
  return value
}

// Work with scaled integers. Products in the valid range are below 2^53.
// An out-of-range or fractional result must reject the whole adjustment.
export function multiplyGroupRate(rate: number, factor: number): number | null {
  if (!validGroupRate(rate) || !validGroupRate(factor)) return null
  const product = Math.round(rate * scale) * Math.round(factor * scale)
  if (!Number.isSafeInteger(product) || product % scale !== 0) return null
  const result = product / (scale * scale)
  return validGroupRate(result) ? result : null
}
