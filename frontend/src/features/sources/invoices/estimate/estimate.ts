// Parse the two decimal places as digits. Multiplying a floating-point amount can lose a cent.
export function parseCents(input: string): number | undefined {
  const match = /^(\d*)(?:\.(\d{0,2}))?$/.exec(input.trim())
  if (!match || (!match[1] && !match[2])) return undefined
  const value = Number(match[1] + (match[2] ?? '').padEnd(2, '0'))
  return Number.isSafeInteger(value) ? value : undefined
}

const basis = 10_000

function validRate(value: number | undefined) {
  return value !== undefined && Number.isInteger(value) && value >= 0 && value <= basis ? value : undefined
}

export function parseRateBps(input: string) {
  return validRate(parseCents(input))
}

// Only the intermediate product can exceed the safe integer range. Both ratios are at most one.
function roundCents(cents: number, multiplier: number, divisor: number) {
  const product = BigInt(cents) * BigInt(multiplier)
  return Number((product + BigInt(divisor) / 2n) / BigInt(divisor))
}

export function estimateFeeCents(cents: number, bps: number) {
  return roundCents(cents, bps, basis)
}

export type EstimateInput = {
  balance: string
  serviceRate: string
  // An empty or invalid manual rate is unknown. Only an explicit null means tax-exempt.
  taxBps: number | null | undefined
} & (
  | { mode?: 'credit', total: string, bonus: string }
  | { mode: 'direct', received: string }
)

function receipt(input: EstimateInput) {
  // Fees and credit multipliers can make an online CNY receipt differ from posted credit.
  if (input.mode === 'direct') return { paid: parseCents(input.received), exceedsTotal: false }

  const total = parseCents(input.total)
  const bonus = parseCents(input.bonus)
  const exceedsTotal = total !== undefined && bonus !== undefined && bonus > total
  const paid = total !== undefined && bonus !== undefined && !exceedsTotal ? total - bonus : undefined
  return { total, bonus, exceedsTotal, paid }
}

export function estimateInvoice(input: EstimateInput) {
  const amounts = receipt(input)
  const { paid } = amounts
  const balance = parseCents(input.balance)
  const serviceBps = parseRateBps(input.serviceRate.trim() || '0')
  const taxBps = input.taxBps === null ? null : validRate(input.taxBps)

  // Round the net once per combined payment, then assign the remainder to tax.
  const net = paid !== undefined && taxBps !== undefined
    ? roundCents(paid, basis, basis + (taxBps ?? 0)) : undefined
  const tax = paid !== undefined && net !== undefined ? paid - net : undefined

  const fee = paid !== undefined && serviceBps !== undefined
    ? estimateFeeCents(paid, serviceBps) : undefined
  const remaining = balance !== undefined && fee !== undefined ? balance - fee : undefined
  const shortfall = remaining !== undefined && remaining < 0 ? -remaining : 0

  return { ...amounts, balance, taxBps, serviceBps, net, tax, fee, remaining, shortfall }
}
