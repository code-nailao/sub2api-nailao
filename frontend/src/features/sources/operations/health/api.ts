import { apiClient } from '@/api/client'

const base = '/admin/credential-guard'

export type HealthState = 'unknown' | 'healthy' | 'expired' | 'missing' | 'manual' | 'transient'
export type HealthScope = 'account' | 'group'
export type PolicyMode = 'on' | 'off' | 'inherit'

export interface HealthPolicy {
  mode: PolicyMode
  interval_minutes: number
  pause_on_invalid: boolean
  revision: number
  source_group_id?: number
}

export interface HealthAccount {
  account_id: number
  platform: string
  group_ids: number[]
  policy: HealthPolicy
  effective_policy: HealthPolicy
  schedulable: boolean
  state: HealthState
  reason: string
  upstream_auth: 'unknown'
  evidence_source: 'local_account_metadata'
  observed_at: string | null
  configured_expires_at: string | null
  next_check_at: string | null
  pause_possible: boolean
  last_action_kind: 'pause' | 'restore' | ''
  last_action_result: 'applied' | 'skipped' | 'unconfirmed' | ''
}

export interface HealthGroup {
  group_id: number
  policy: HealthPolicy
}

export interface HealthEvent {
  id: number
  account_id: number | null
  group_id: number | null
  actor_id: number | null
  kind: string
  previous_state: HealthState | null
  state: HealthState | null
  reason: string | null
  result: string | null
  policy_mode: PolicyMode | null
  interval_minutes: number | null
  pause_on_invalid: boolean | null
  policy_revision: number | null
  created_at: string
}

export interface HealthQuery {
  page: number
  page_size: number
  account_id?: number
  group_id?: number
  platform?: string
  state?: HealthState
}

export interface HealthTarget {
  id: number
  revision: number
}

export interface HealthPolicyInput {
  scope: HealthScope
  targets: HealthTarget[]
  mode: PolicyMode
  interval_minutes: number
  pause_on_invalid: boolean
}

interface HealthPage<T> {
  items: T[]
  total: number
}

interface HealthCheckResult {
  state: HealthState
  reason: string
  scheduling_result?: 'applied' | 'skipped'
}

export const healthAPI = {
  async accounts(params: HealthQuery, signal: AbortSignal) {
    return (await apiClient.get<HealthPage<HealthAccount>>(base, { params, signal })).data
  },
  async groups(params: HealthQuery, signal: AbortSignal) {
    return (await apiClient.get<HealthPage<HealthGroup>>(`${base}/groups`, { params, signal })).data
  },
  async events(params: HealthQuery, signal: AbortSignal) {
    return (await apiClient.get<HealthPage<HealthEvent>>(`${base}/events`, { params, signal })).data
  },
  async save(input: HealthPolicyInput) {
    return (await apiClient.put<{ changed: number }>(`${base}/policies`, input)).data
  },
  async check(id: number) {
    return (await apiClient.post<HealthCheckResult>(`${base}/accounts/${id}/check`)).data
  },
  async restore(id: number) {
    return (await apiClient.post<HealthCheckResult>(`${base}/accounts/${id}/restore`)).data
  },
}
