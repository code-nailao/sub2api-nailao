import { useI18n } from 'vue-i18n'
import type { BillingType } from './api'

const zh = {
  type: '流水类型',
  allTypes: '全部类型',
  types: {
    payment: '在线充值本金',
    admin_credit: '人工加款本金',
    redeem: '余额兑换',
    bonus: '赠送',
    affiliate: '返利转入',
    team_deposit: '转入团队',
    team_withdraw: '团队转回',
    usage: 'API 消费',
    deduction: '余额扣减',
    refund: '退款扣回',
    invoice_fee: '开票费',
    invoice_refund: '开票费退回'
  } satisfies Record<BillingType, string>,
  direction: '收支方向',
  all: '全部',
  income: '收入',
  expense: '支出',
  available: '当前可用余额',
  incomeTotal: '收入合计',
  expenseTotal: '支出合计',
  net: '净变动',
  scope: '按筛选条件汇总已有流水，赠送单列，API 消费按日汇总。',
  daily: '按日汇总',
  requests: '{count} 次付费请求',
  order: '订单 #{id}',
  invoice: '开票申请 #{id}',
  viewInvoice: '查看申请',
  redeemHistory: '兑换记录',
  viewUsage: '查看用量',
  invalidRange: '请选择有效的日期范围，含首尾最多 366 天。',
  empty: '没有符合条件的流水',
  reset: '重置筛选',
  failed: '账单加载失败',
  pageFailed: '第 {page} 页加载失败。',
  stale: '刷新失败，仍显示上次结果。',
  retry: '重试'
}

const en: typeof zh = {
  type: 'Transaction type',
  allTypes: 'All types',
  types: {
    payment: 'Top-up principal',
    admin_credit: 'Manual credit',
    redeem: 'Code redemption',
    bonus: 'Bonus credit',
    affiliate: 'Rebate transfer',
    team_deposit: 'Transfer to team',
    team_withdraw: 'Transfer from team',
    usage: 'API usage',
    deduction: 'Balance deduction',
    refund: 'Refund deduction',
    invoice_fee: 'Invoice fee',
    invoice_refund: 'Invoice fee refund'
  },
  direction: 'Transaction direction',
  all: 'All',
  income: 'Income',
  expense: 'Expenses',
  available: 'Available now',
  incomeTotal: 'Total income',
  expenseTotal: 'Total expenses',
  net: 'Net change',
  scope: 'Totals cover matching records only. Bonuses appear separately and API charges are grouped by day.',
  daily: 'Daily total',
  requests: '{count} paid request | {count} paid requests',
  order: 'Order #{id}',
  invoice: 'Invoice request #{id}',
  viewInvoice: 'View request',
  redeemHistory: 'Redemptions',
  viewUsage: 'View usage',
  invalidRange: 'Choose a valid date range of up to 366 days, including both dates.',
  empty: 'No matching transactions',
  reset: 'Reset filters',
  failed: 'Could not load balance history',
  pageFailed: 'Could not load page {page}.',
  stale: 'Refresh failed. Showing the last results.',
  retry: 'Retry'
}

export function useBillingI18n() {
  return useI18n({ useScope: 'local', messages: { zh, en } })
}
