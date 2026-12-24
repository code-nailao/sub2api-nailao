import { apiClient } from '@/api/client'
import type { PaginatedResponse } from '@/types'

export const billingTypes = [
  'payment', 'admin_credit', 'redeem', 'bonus', 'affiliate',
  'usage', 'deduction', 'refund', 'invoice_fee', 'invoice_refund',
  'team_deposit', 'team_withdraw'
] as const
export type BillingType = typeof billingTypes[number]
export type Direction = 'all' | 'income' | 'expense'

export interface BillingQuery {
  start_date: string
  end_date: string
  type: BillingType | 'all'
  direction: Direction
  page: number
  page_size: number
}

export interface BillingItem {
  id: string
  type: BillingType
  amount: string
  occurred_at: string
  date: string
  order_id?: number
  invoice_id?: number
  requests?: number
}

export interface BillingData extends PaginatedResponse<BillingItem> {
  start_date: string
  end_date: string
  timezone: string
  summary: { income: string; expense: string; net: string }
}

export const maxPageSize = 100

// Compare calendar days independently of changes in the browser's UTC offset.
export function validBillingRange(start: string, end: string): boolean {
  const day = (date: string) => {
    if (date.startsWith('0000') || !/^\d{4}-\d{2}-\d{2}$/.test(date)) return NaN
    const time = Date.parse(date)
    return Number.isFinite(time) && new Date(time).toISOString().startsWith(date) ? time : NaN
  }
  const span = day(end) - day(start)
  return span >= 0 && span < 366 * 86400000
}

export async function getBilling(params: BillingQuery, signal: AbortSignal): Promise<BillingData> {
  const { data } = await apiClient.get<BillingData>('/billing', { params, signal })
  return data
}
