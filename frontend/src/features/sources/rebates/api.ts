import { apiClient } from '@/api/client'
import type { PaginatedResponse } from '@/types'

export const statuses = ['credited', 'frozen', 'transferred', 'withdrawn'] as const
export const sources = ['order', 'unknown', 'transfer', 'withdraw'] as const

export interface RebateRecord {
  created_at: string
  amount: string
  status: typeof statuses[number]
  source_type: typeof sources[number]
  frozen_until?: string
  invitee_email?: string
  invitee_username?: string
}

interface Query {
  page: number
  page_size: number
  source_user_id?: number
  status?: RebateRecord['status']
  source_type?: RebateRecord['source_type']
  start_at?: string
  end_at?: string
}

export async function getRebateRecords(params: Query, signal: AbortSignal) {
  const { data } = await apiClient.get<PaginatedResponse<RebateRecord>>('/user/aff/records', { params, signal })
  return data
}
