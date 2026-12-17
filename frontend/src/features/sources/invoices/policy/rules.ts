import type { InvoicePolicy, InvoiceRule } from '@/api/invoices'

export const MAX_RULES = 32
export const SELLER_TYPES = ['default', 'tech'] as const satisfies readonly InvoiceRule['seller'][]
export type RuleEditor = { mode: 'add' } | { mode: 'edit' | 'copy', rule: InvoiceRule }
export type RuleDraft = Omit<InvoiceRule, 'seller'> & { seller?: InvoiceRule['seller'] }

export function validSeller(value: unknown): value is InvoiceRule['seller'] {
  return SELLER_TYPES.some(type => type === value)
}

export function parseRateBps(percent: string): number | undefined {
  const match = /^(\d+)(?:\.(\d{1,2}))?$/.exec(percent.trim())
  if (!match) return
  const bps = Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0'))
  if (bps <= 10000) return bps
}

export function validFeeBps(value: unknown) {
  return value === undefined || (typeof value === 'number' && Number.isInteger(value) && value >= 0 && value <= 10000)
}

export function validLabel(value: string, max: number) {
  return typeof value === 'string' && !!value.trim() && [...value.trim()].length <= max && !/\p{Cc}/u.test(value.trim())
}

export function duplicateRule(rules: InvoiceRule[], candidate: RuleDraft) {
  return rules.some(rule => rule.id !== candidate.id && rule.category === candidate.category &&
    rule.seller === candidate.seller && rule.item.trim() === candidate.item.trim())
}

export function hasNormalRule(rules: InvoiceRule[]) {
  return !rules.length || rules.some(rule => rule.enabled && rule.category === 'normal')
}

function validRule(rule: InvoiceRule) {
  if (typeof rule?.id !== 'string' || !/^[A-Za-z0-9_-]{1,64}$/.test(rule.id) ||
    !validSeller(rule.seller) || !validLabel(rule.item, 60) || typeof rule.enabled !== 'boolean' ||
    !validFeeBps(rule.fee_bps) || (rule.category !== 'normal' && rule.category !== 'special')) return false
  const rate = rule.tax_bps
  if (rate === null || rate === 0) return rule.category === 'normal'
  return Number.isInteger(rate) && rate > 0 && rate <= 10000
}

// A PUT replaces the whole policy. A partial read must never become an editable default.
export function validPolicy(policy: InvoicePolicy) {
  return typeof policy?.revision === 'string' && !!policy.revision.trim() &&
    Number.isInteger(policy.processing_days) && policy.processing_days >= 0 && policy.processing_days <= 90 &&
    Array.isArray(policy.rules) && policy.rules.length <= MAX_RULES &&
    policy.rules.every(validRule) && new Set(policy.rules.map(rule => rule.id)).size === policy.rules.length &&
    !policy.rules.some(rule => duplicateRule(policy.rules, rule)) && hasNormalRule(policy.rules)
}
