// Round only the display value. Sub-cent usage must stay distinguishable from free usage.
const dollars = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' })

export function formatDashboardSpend(value: number) {
  return value > 0 && value < 0.01 ? '<$0.01' : dollars.format(value)
}
