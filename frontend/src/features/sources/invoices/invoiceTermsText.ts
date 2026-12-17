import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Invoice, InvoiceTerms } from '@/api/invoices'

const zh = {
  snapshot: '开票资料（申请时快照）',
  seller: '开票主体', item: '开票项目',
  category: { normal: '普通发票', special: '专用发票' },
  net: '不含税金额', rate: '税率', exempt: '免税', tax: '税额',
  feeRate: '开票费率', feeCharged: '已扣开票费', feeRefunded: '已退回开票费',
  chargedNote: '开票费已从账户余额单独扣除。开票金额仍为含税实收总额。',
  refundedNote: '开票费已全额退回账户余额。含税实收总额不变。',
  feeUnconfirmed: '开票费退款待核实', refundUnknown: '暂未确认退款，请核对余额明细并联系管理员。',
  rejectFee: (total: string, fee: string) =>
    `原开票金额为 ${total}（含税）。驳回后，仅将已扣的开票费 ${fee} 全额退回用户账户余额。`,
  noEmail: '未填写',
  estimate: (days: number) => `受理后预计 ${days} 个工作日开具`,
  confirm: '已核对开票主体、开票项目及税额'
}

const en: typeof zh = {
  snapshot: 'Invoice details as submitted',
  seller: 'Seller', item: 'Invoice item',
  category: { normal: 'Standard', special: 'Special VAT' },
  net: 'Net amount', rate: 'Tax rate', exempt: 'Exempt', tax: 'Tax amount',
  feeRate: 'Fee rate', feeCharged: 'Fee charged', feeRefunded: 'Fee refunded',
  chargedNote: 'The invoicing fee was deducted separately from the account balance. The invoice still covers the full payment including tax.',
  refundedNote: 'The invoicing fee was returned in full to the account balance. The payment including tax is unchanged.',
  feeUnconfirmed: 'Refund unconfirmed', refundUnknown: 'Check your balance history and contact support to verify the refund.',
  rejectFee: (total, fee) =>
    `The original invoice total is ${total} including tax. Rejection returns only the ${fee} invoicing fee to the user’s account balance.`,
  noEmail: 'Not provided',
  estimate: days => `Typically issued ${days} business ${days === 1 ? 'day' : 'days'} after acceptance.`,
  confirm: 'I have verified the seller, invoice item and tax amount.'
}

// Only the submitted snapshot records the actual charge, including rounding.
export function feeCents(terms: Invoice['terms']) {
  const cents = terms?.fee_cents ?? 0
  return cents > 0 ? cents : 0
}

export function useInvoiceTermsText() {
  const { locale } = useI18n({ useScope: 'global' })
  const termsText = computed(() => locale.value.startsWith('zh') ? zh : en)
  function taxRate(bps: InvoiceTerms['tax_bps']) {
    return bps === null ? termsText.value.exempt : `${bps / 100}%`
  }
  function feeLabel(status: Invoice['status'], terms: Invoice['terms']) {
    if (status !== 'rejected') return termsText.value.feeCharged
    return terms?.fee_refunded ? termsText.value.feeRefunded : termsText.value.feeUnconfirmed
  }
  function sellerName(kind: string) {
    const cn = locale.value.startsWith('zh')
    if (kind === 'default') return cn ? '普通开票主体' : 'Standard issuer'
    if (kind === 'tech') return cn ? '科技开票主体' : 'Technology issuer'
    return cn ? '开票主体' : 'Issuer'
  }
  return { termsText, taxRate, feeLabel, sellerName }
}
