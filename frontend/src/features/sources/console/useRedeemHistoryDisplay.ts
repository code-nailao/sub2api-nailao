import { unref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RedeemHistoryItem } from '@/api/redeem'
import { formatPaymentAmount } from '@/components/payment/currency'

type HistoryItem = Pick<RedeemHistoryItem, 'type' | 'value' | 'notes' | 'validity_days'> & {
  group?: { name: string } | null
}

export function isInvoiceEntry(type: string) {
  return type === 'invoice_fee' || type === 'invoice_refund'
}

export function useRedeemHistoryDisplay() {
  const { t, locale } = useI18n()
  const isBalanceType = (type: string) => {
    return type === 'balance' || type === 'admin_balance' || type === 'affiliate_balance' || isInvoiceEntry(type)
  }

  const isSubscriptionType = (type: string) => {
    return type === 'subscription'
  }

  const isAdminAdjustment = (type: string) => {
    return type === 'admin_balance' || type === 'admin_concurrency'
  }

  const getHistoryItemTitle = (item: HistoryItem) => {
    if (isInvoiceEntry(item.type)) {
      const title = item.type === 'invoice_fee' ? t('common.invoiceFee') : t('common.invoiceRefund')
      // Only the invoice request number is public. Never fall back to a code or row ID.
      return item.notes && /^#\d+$/.test(item.notes) ? `${title} ${item.notes}` : title
    }
    if (item.type === 'balance') {
      return t('redeem.balanceAddedRedeem')
    } else if (item.type === 'affiliate_balance') {
      return t('redeem.balanceAddedAffiliate')
    } else if (item.type === 'admin_balance') {
      return item.value >= 0 ? t('redeem.balanceAddedAdmin') : t('redeem.balanceDeductedAdmin')
    } else if (item.type === 'concurrency') {
      return t('redeem.concurrencyAddedRedeem')
    } else if (item.type === 'admin_concurrency') {
      return item.value >= 0 ? t('redeem.concurrencyAddedAdmin') : t('redeem.concurrencyReducedAdmin')
    } else if (item.type === 'subscription') {
      return t('redeem.subscriptionAssigned')
    }
    return t('common.unknown')
  }

  const formatHistoryValue = (item: HistoryItem) => {
    if (isInvoiceEntry(item.type)) {
      const amount = formatPaymentAmount(item.value, 'CNY', unref(locale))
      return item.value > 0 ? `+${amount}` : amount
    }
    if (isBalanceType(item.type)) {
      const sign = item.value >= 0 ? '+' : ''
      return `${sign}$${item.value.toFixed(2)}`
    } else if (isSubscriptionType(item.type)) {
      // 订阅类型显示有效天数和分组名称
      const days = item.validity_days || Math.round(item.value)
      const groupName = item.group?.name || ''
      return groupName ? `${days}${t('redeem.days')} - ${groupName}` : `${days}${t('redeem.days')}`
    } else {
      const sign = item.value >= 0 ? '+' : ''
      return `${sign}${item.value} ${t('redeem.requests')}`
    }
  }

  const getHistoryIcon = (type: string) => {
    if (isInvoiceEntry(type)) return 'document'
    if (isBalanceType(type)) return 'dollar'
    return isSubscriptionType(type) ? 'badge' : 'bolt'
  }

  const getHistoryIconBg = ({ type, value }: HistoryItem) => {
    if (isBalanceType(type)) return value >= 0 ? 'bg-emerald-100 dark:bg-emerald-900/30' : 'bg-red-100 dark:bg-red-900/30'
    if (isSubscriptionType(type)) return 'bg-purple-100 dark:bg-purple-900/30'
    return value >= 0 ? 'bg-blue-100 dark:bg-blue-900/30' : 'bg-orange-100 dark:bg-orange-900/30'
  }

  const getHistoryColor = ({ type, value }: HistoryItem) => {
    if (isBalanceType(type)) return value >= 0 ? 'text-emerald-600 dark:text-emerald-400' : 'text-red-600 dark:text-red-400'
    if (isSubscriptionType(type)) return 'text-purple-600 dark:text-purple-400'
    return value >= 0 ? 'text-blue-600 dark:text-blue-400' : 'text-orange-600 dark:text-orange-400'
  }

  return {
    isBalanceType, isSubscriptionType, isAdminAdjustment, getHistoryItemTitle, formatHistoryValue,
    getHistoryIcon, getHistoryIconBg, getHistoryColor,
  }
}
