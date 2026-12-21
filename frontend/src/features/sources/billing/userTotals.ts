/** Keep missing figures distinct from a confirmed zero in administrator views. */
export function formatUserTotal(amount: unknown): string {
  if (typeof amount !== 'number' || !Number.isFinite(amount)) return '—'
  if (amount > 0 && amount < 0.01) return '<$0.01'
  return `$${amount.toFixed(2)}`
}
