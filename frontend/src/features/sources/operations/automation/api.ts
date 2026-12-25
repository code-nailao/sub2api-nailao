import { apiClient } from '@/api/client'

export const authTypes = ['oauth', 'apikey', 'setup-token', 'upstream', 'bedrock', 'service_account'] as const
export type AuthType = typeof authTypes[number]

export interface TemplatePolicy {
  enabled: boolean
  auth_type: AuthType
  concurrency: number
  priority: number
  load_factor: number
}

export interface AutomationConfig {
  revision: number
  changed_at: string
  timer_enabled: boolean
  templates: TemplatePolicy[]
  promotion: { enabled: boolean; group_ids: number[]; successes: number; step: number; maximum: number; cooldown_minutes: number }
  ranking: { enabled: boolean; fallback_enabled: boolean; group_ids: number[]; window_minutes: number; minimum_samples: number; effect_weight: number; rate_weight: number; minimum_quota_percent: number; maximum_load_percent: number }
  admission: { enabled: boolean; model: string; bank_ids: number[]; group_ids: number[]; maximum_age_minutes: number }
}

export interface Option { id: number; name: string }
export interface AutomationOptions { groups: Option[]; banks: Option[] }
export interface AutomationAccount extends Option { auth_type: AuthType; schedulable: boolean }
export type ScheduleMode = 'relative' | 'at' | 'weekly'
export interface AutomationSchedule {
  mode: ScheduleMode
  time_zone: string
  at_local?: string
  after_minutes?: number
  duration_minutes?: number
  weekdays?: number[]
  start_minute?: number
  end_minute?: number
}
export interface PlanRequest { account_id: number; schedule: AutomationSchedule }
export interface AutomationPreview {
  account_id: number
  policy_revision: number
  schedulable: boolean
  group_ids: number[]
  group_risks: number[]
  time_zone: string
  execute_at: string
  restore_at: string | null
  can_save: boolean
  reason: string
  issued_at: string
  confirmation: string
}
export interface AutomationPlan {
  id: number
  account_id: number
  actor_id: number
  revision: number
  policy_revision: number
  kind: 'timer' | 'admission'
  state: string
  reason: string
  group_ids: number[]
  schedule?: AutomationSchedule
  probe_model?: string
  probe_bank_ids?: number[]
  execute_at: string | null
  restore_at: string | null
  created_at: string
  updated_at: string
}
export interface AuditRecord {
  id: number
  plan_id: number | null
  account_id: number | null
  actor_id: number | null
  policy_revision: number
  action: string
  reason: string
  previous_concurrency: number | null
  new_concurrency: number | null
  created_at: string
}
export interface AutomationQuery {
  page: number
  page_size: number
  account_id?: number
  state?: string
  kind?: string
  action?: string
  auth_type?: string
  search?: string
}
export interface AutomationPage<T> { items: T[]; total: number; pages: number; page: number; page_size: number }

const base = '/admin/ops-automation'
const get = async <T>(url: string, signal?: AbortSignal, params?: AutomationQuery): Promise<T> =>
  (await apiClient.get<T>(base + url, { signal, params })).data

export const automationAPI = {
  config: (signal?: AbortSignal) => get<AutomationConfig>('/config', signal),
  options: (signal?: AbortSignal) => get<AutomationOptions>('/options', signal),
  accounts: (params: AutomationQuery, signal?: AbortSignal) => get<AutomationPage<AutomationAccount>>('/accounts', signal, params),
  plans: (params: AutomationQuery, signal?: AbortSignal) => get<AutomationPage<AutomationPlan>>('/plans', signal, params),
  audit: (params: AutomationQuery, signal?: AbortSignal) => get<AutomationPage<AuditRecord>>('/audit', signal, params),
  async saveConfig(config: AutomationConfig) {
    return (await apiClient.put<AutomationConfig>(base + '/config', config)).data
  },
  async preview(request: PlanRequest, signal: AbortSignal) {
    return (await apiClient.post<AutomationPreview>(base + '/plans/preview', request, { signal })).data
  },
  async create(request: PlanRequest, preview: AutomationPreview) {
    return (await apiClient.post<AutomationPlan>(base + '/plans', { ...request, issued_at: preview.issued_at, confirmation: preview.confirmation, confirm: true })).data
  },
  async update(item: AutomationPlan, action: 'cancel' | 'restore') {
    return (await apiClient.post<AutomationPlan>(`${base}/plans/${item.id}/${action}`, { revision: item.revision, confirm: true })).data
  },
}
