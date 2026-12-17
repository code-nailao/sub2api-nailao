import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const zh = {
  search: '搜索订单号', selectFirst: '请先选择可开票订单',
  paid: '实收本金', issued: '已开票', pending: '待审核', remaining: '剩余可开票',
  total: '所选可开票总额', partial: '部分已用', exhausted: '无剩余额度',
  bonus: '赠送', hint: '剩余金额可分次开票，赠送额度不计入。'
}

const en: typeof zh = {
  search: 'Order no.', selectFirst: 'Select an eligible order first',
  paid: 'Paid', issued: 'Invoiced', pending: 'Pending', remaining: 'Remaining',
  total: 'Available total', partial: 'Partially used', exhausted: 'None left',
  bonus: 'Bonus', hint: 'Invoice all or part of the remaining amount. Bonus credit is excluded.'
}

export function useInvoiceOrdersText() {
  const { locale } = useI18n({ useScope: 'global' })
  return computed(() => locale.value.startsWith('zh') ? zh : en)
}
