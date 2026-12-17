import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

export const invoiceAmountKeys = ['paid', 'issued', 'pending', 'remaining'] as const

const zh = {
  requests: '开票申请', orders: '订单额度', search: '搜索用户邮箱或订单号', eligibility: '开票资格',
  partial: '部分已用', user: '用户邮箱', paid: '实收', issued: '已开', pending: '待审', remaining: '剩余额度', exhausted: '无剩余额度',
  allocations: '订单分配', allocated: { pending: '本次占用', issued: '本次开票', rejected: '原申请金额' },
  released: '申请已驳回，不再占用订单额度。'
}

const en: typeof zh = {
  requests: 'Invoice requests', orders: 'Order balances', search: 'Search by email or order number', eligibility: 'Invoice eligibility',
  partial: 'Partially used', user: 'User email', paid: 'Paid', issued: 'Invoiced', pending: 'Pending', remaining: 'Remaining', exhausted: 'None left',
  allocations: 'Order allocations', allocated: { pending: 'Reserved for this request', issued: 'On this invoice', rejected: 'Originally requested' },
  released: 'This rejected request no longer reserves any amount.'
}

export function useInvoiceAmountText() {
  const { locale } = useI18n({ useScope: 'global' })
  return computed(() => locale.value.startsWith('zh') ? zh : en)
}
