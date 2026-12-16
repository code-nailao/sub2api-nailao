import type { CreditSource } from '@/api/invoiceCredits'

export function positiveInteger(value: number): boolean {
  return Number.isSafeInteger(value) && value > 0
}

// Keep the input as text until both fractional digits are in the integer.
export function parseCents(input: string): number | null {
  const match = /^(\d+)(?:\.(\d{1,2}))?$/.exec(input.trim())
  if (!match) return null
  const cents = Number(match[1] + (match[2] ?? '').padEnd(2, '0'))
  return positiveInteger(cents) ? cents : null
}

export function formatCents(cents: number | null | undefined): string {
  if (cents == null || !Number.isSafeInteger(cents) || cents < 0) return '—'
  const digits = String(cents).padStart(3, '0')
  return digits.slice(0, -2) + '.' + digits.slice(-2)
}

export function creditAmounts(source: CreditSource, paid: string, principal: string, credited?: number) {
  if (source === 'gift') {
    return { paid: 0, principal: 0, bonus: credited, total: credited }
  }

  const principalCents = parseCents(principal)
  const paidCents = parseCents(paid)
  if (principalCents === null) return { paid: paidCents, principal: null, bonus: null, total: null }

  // One percent of the historical CNY principal, rounded half up to a whole cent.
  const bonus = Math.floor(principalCents / 100) + (principalCents % 100 >= 50 ? 1 : 0)
  const total = principalCents + bonus
  return {
    paid: paidCents,
    principal: principalCents,
    bonus,
    total: positiveInteger(total) ? total : null,
  }
}
