import { currencySymbol, normalizePaymentCurrency } from '@/components/payment/currency'

export function hasPositivePricingAmount(amount: string | undefined): boolean {
  return !!amount && /^\d+(?:\.\d+)?$/.test(amount) && /[1-9]/.test(amount)
}

/** Preserve every server digit. Intl only localizes the integer and currency layout. */
export function formatPricingAmount(amount: string, currency: string, locale?: string): string {
  const code = normalizePaymentCurrency(currency)
  const [integer, fraction = ''] = amount.split('.')
  try {
    const localizeCurrency = { style: 'currency', currency: code, currencyDisplay: 'narrowSymbol' } as const
    const digits = Math.max(fraction.length, new Intl.NumberFormat(locale, localizeCurrency).resolvedOptions().minimumFractionDigits ?? 0)
    const formatter = new Intl.NumberFormat(locale, { ...localizeCurrency, minimumFractionDigits: digits, maximumFractionDigits: digits })
    return formatter.formatToParts(BigInt(integer)).map((part) =>
      part.type === 'fraction' ? fraction.padEnd(digits, '0') : part.value,
    ).join('')
  } catch {
    return `${currencySymbol(code)} ${amount}`
  }
}
