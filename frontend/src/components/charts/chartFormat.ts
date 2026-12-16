import { computed, unref, type Ref } from 'vue'

export function toFiniteNumber(value: unknown): number {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

// Keep the same compact units and precision in plots, tables and drill-downs.
export function useChartNumbers(locale: Ref<string>) {
  const numbers = computed(() => new Intl.NumberFormat(unref(locale)))
  const formatNumber = (value: number) => numbers.value.format(toFiniteNumber(value))
  const formatTokens = (value: number) => {
    if (value >= 1_000_000_000) return `${(value / 1_000_000_000).toFixed(2)}B`
    if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(2)}M`
    if (value >= 1_000) return `${(value / 1_000).toFixed(2)}K`
    return formatNumber(value)
  }
  return { formatNumber, formatTokens }
}

// Detail costs retain more precision than the dashboard's spend summary.
export function formatCost(value: number | null | undefined): string {
  const amount = toFiniteNumber(value)
  if (amount >= 1000) return (amount / 1000).toFixed(2) + 'K'
  if (amount >= 1) return amount.toFixed(2)
  if (amount >= 0.01) return amount.toFixed(3)
  return amount.toFixed(4)
}
