import { apiClient } from '@/api/client'
import type { PaginatedResponse } from '@/types'

export const channelKinds = ['primary_email', 'email', 'webhook', 'wecom', 'dingtalk', 'feishu', 'bark'] as const
export const metrics = ['balance', 'quota_5h', 'quota_7d'] as const
export const recordEvents = [
  'alert', 'recovery', 'failure', 'test', 'notifications_enabled', 'notifications_disabled',
  'channel_created', 'channel_updated', 'channel_deleted', 'rule_created', 'rule_updated', 'rule_deleted'
] as const
export const recordStatuses = ['pending', 'retry', 'sending', 'sent', 'failed', 'cancelled', 'uncertain', 'recorded'] as const

export type ChannelKind = typeof channelKinds[number]
export type NoticeMetric = typeof metrics[number]
export type NoticeSection = 'overview' | 'channels' | 'rules' | 'records'
export type NoticeScope = 'account' | 'group'
export type NoticeConfig = { enabled: boolean; revision: number; enabled_at?: string }
export type NoticeTarget = { id: number; name: string }

export interface NoticeOverview {
  config: NoticeConfig
  channels: number
  enabled_channels: number
  rules: number
  enabled_rules: number
  active_incidents: number
  queued: number
  uncertain: number
}

export interface NoticeChannelInput {
  revision: number
  name: string
  kind: ChannelKind
  enabled: boolean
  destination_secret?: string
  secret?: string
}

export interface NoticeChannel extends Omit<NoticeChannelInput, 'destination_secret' | 'secret'> {
  id: number
  configured: boolean
  signed: boolean
  updated_at: string
}

export interface NoticeRuleInput {
  revision: number
  scope: NoticeScope
  target_id: number
  metric: NoticeMetric
  threshold: string
  unit: string
  enabled: boolean
  notify_recovery: boolean
  notify_failure: boolean
  cooldown_minutes: number
  channel_ids: number[]
}

export interface NoticeRule extends NoticeRuleInput {
  id: number
  target_name?: string
  updated_at: string
}

export interface NoticeRecord {
  id: string
  source: 'account_ops' | 'wallet'
  event: typeof recordEvents[number]
  status: typeof recordStatuses[number]
  actor_id?: number
  channel_id?: number
  rule_id?: number
  scope?: NoticeScope
  target_id?: number
  subject_key?: string
  account_ids?: number[]
  metric?: NoticeMetric
  unit?: string
  value?: string
  observed_at?: string
  result_code?: string
  attempts: number
  created_at: string
  updated_at: string
}

export type NoticeListParams = { page: number; page_size: number } & Record<string, number | string>

const root = '/admin/account-ops'

async function list<T>(resource: string, params: NoticeListParams, signal?: AbortSignal) {
  const { data } = await apiClient.get<PaginatedResponse<T>>(`${root}/${resource}`, { params, signal })
  return data
}

export const noticeAPI = {
  async overview(signal?: AbortSignal) {
    const { data } = await apiClient.get<NoticeOverview>(`${root}/overview`, { signal })
    return data
  },
  async settings(revision: number, enabled: boolean) {
    const { data } = await apiClient.put<NoticeConfig>(`${root}/settings`, { revision, enabled })
    return data
  },
  channels: (params: NoticeListParams, signal?: AbortSignal) => list<NoticeChannel>('channels', params, signal),
  rules: (params: NoticeListParams, signal?: AbortSignal) => list<NoticeRule>('rules', params, signal),
  targets: (params: NoticeListParams, signal?: AbortSignal) => list<NoticeTarget>('targets', params, signal),
  records: (params: NoticeListParams, signal?: AbortSignal) => list<NoticeRecord>('records', params, signal),
  async saveChannel(id: number, input: NoticeChannelInput) {
    const { data } = id
      ? await apiClient.put<NoticeChannel>(`${root}/channels/${id}`, input)
      : await apiClient.post<NoticeChannel>(`${root}/channels`, input)
    return data
  },
  async deleteChannel(id: number, revision: number) {
    await apiClient.delete(`${root}/channels/${id}`, { data: { revision } })
  },
  async testChannel(id: number, revision: number, requestId: string) {
    const { data } = await apiClient.post<NoticeRecord>(`${root}/channels/${id}/test`, {
      revision, request_id: requestId, confirm: true
    })
    return data
  },
  async saveRule(id: number, input: NoticeRuleInput) {
    const { data } = id
      ? await apiClient.put<NoticeRule>(`${root}/rules/${id}`, input)
      : await apiClient.post<NoticeRule>(`${root}/rules`, input)
    return data
  },
  async deleteRule(id: number, revision: number) {
    await apiClient.delete(`${root}/rules/${id}`, { data: { revision } })
  }
}

export function noticeErrorMarker(error: unknown, fallback: string) {
  if (typeof error !== 'object' || error === null) return fallback
  const { code, reason } = error as { code?: string; reason?: string }
  const known = [
    'NOTICE_INPUT', 'NOTICE_SCOPE', 'NOTICE_DESTINATION', 'NOTICE_CONFLICT', 'NOTICE_NOT_FOUND',
    'NOTICE_LIMIT', 'NOTICE_UNAVAILABLE', 'NOTICE_TEST_WAIT', 'STEP_UP_TOTP_NOT_ENABLED',
    'STEP_UP_ADMIN_API_KEY_FORBIDDEN', 'STEP_UP_UNAVAILABLE', 'STEP_UP_REQUIRED'
  ]
  return [reason, code].find((value) => value && known.includes(value)) ?? fallback
}
