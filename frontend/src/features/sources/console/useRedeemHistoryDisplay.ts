import { useI18n } from 'vue-i18n'
import type { RedeemHistoryItem } from '@/api/redeem'

export function useRedeemHistoryDisplay() {
  const { t } = useI18n()
  const isBalanceType = (type: string) => {
    return type === 'balance' || type === 'admin_balance'
  }

  const isSubscriptionType = (type: string) => {
    return type === 'subscription'
  }

  const isAdminAdjustment = (type: string) => {
    return type === 'admin_balance' || type === 'admin_concurrency'
  }

  const getHistoryItemTitle = (item: RedeemHistoryItem) => {
    if (item.type === 'balance') {
      return t('redeem.balanceAddedRedeem')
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

  const formatHistoryValue = (item: RedeemHistoryItem) => {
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
  return { isBalanceType, isSubscriptionType, isAdminAdjustment, getHistoryItemTitle, formatHistoryValue }
}
