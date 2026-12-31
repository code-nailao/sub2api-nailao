import { apiClient } from '@/api/client'

export const defaultProbeMinutes = 3
export const metricWindowHours = [1, 3, 6, 12, 24] as const
export const defaultMetricWindowHours = 6

export interface ProbeQuestion {
  code: string
  title: string
  prompt: string
  answer: string
}

export interface ProbeBank {
  id: number
  name: string
  category: string
  version: string
  revision: number
  questions: ProbeQuestion[]
  updated_at: string
}

export type BankInput = Omit<ProbeBank, 'id' | 'updated_at'>

export interface ProbePlan {
  bank_id: number
  bank_ids?: number[]
  isolated_at?: string | null
  model: string
  enabled: boolean
  interval_minutes: number
  revision: number
  next_run_at: string | null
  paused_reason: string
  guard_enabled: boolean
  isolated: boolean
  wrong_streak: number
  correct_streak: number
}

export type PlanInput = Pick<ProbePlan, 'bank_id' | 'bank_ids' | 'model' | 'enabled' | 'interval_minutes' | 'revision' | 'guard_enabled'>

export interface ProbeRun {
  id: number
  account_id: number
  bank_id: number
  bank_ids?: number[]
  model: string
  actual_model: string
  format: string
  status: 'running' | 'passed' | 'incorrect' | 'error' | 'unknown'
  guard_action: string
  source: 'manual' | 'scheduled'
  draw_no: number
  started_at: string
  first_token_ms: number | null
  duration_ms: number | null
  error_code: string
  bank_name: string
  bank_version: string
  bank_revision: number
  reviewed_at: string | null
  category: string
  question: ProbeQuestion
  output: string
  usage?: {
    // The upstream input count already includes cache reads.
    input_tokens: number
    output_tokens: number
    total_tokens: number
    cache_read_tokens?: number
    cache_write_tokens?: number
  }
}

export interface ProbeDefaults {
  bank_ids: number[]
  model: string
  interval_minutes: number
  guard_enabled: boolean
  revision: number
}
export type ProbeExistingAction = 'interval' | 'replace' | 'enable' | 'disable' | 'guard_on' | 'guard_off'
export interface ProbeBatchInput extends Omit<ProbeDefaults, 'revision'> {
  all_openai: boolean
  after_account_id?: number
  account_ids: number[]
  group_ids?: number[]
  create_missing: boolean
  existing_action?: ProbeExistingAction
}
export interface ProbeBatchItem {
  account_id: number
  name: string
  action: 'create' | 'update' | 'skip'
  existing_action?: ProbeExistingAction
  changed_fields?: string[]
  reason: '' | 'unsupported' | 'unavailable' | 'busy' | 'unknown' | 'paused' | 'no_plan' | 'unchanged' | 'model_unavailable'
    | 'isolated' | 'disabled' | 'excluded'
  // Resulting status, but the interval *before* this change (zero if no plan).
  enabled: boolean
  interval_minutes: number
}
export interface ProbeGroupScope {
  groups: { id: number; name: string }[]
  account_count: number
  scope_id: string
}
export interface ProbeBatchSummary {
  group_scope?: ProbeGroupScope
  items: ProbeBatchItem[]
  creates: number
  updates: number
  skips: number
  daily_runs: number
}

export interface ProbeBatchPreview extends ProbeBatchSummary {
  change_id: string
  next_after_id?: number
}

export interface ProbeDetails {
  defaults?: ProbeDefaults
  plan: ProbePlan | null
  history: ProbeRun[]
  models: string[]
}

export interface AccountQualityMetrics {
  avg_tps: number | null
  cache_rate: number | null
  error_rate_5m: number | null
  error_rate: number | null
  burst_rate: number | null
  tps_samples: number
  cache_samples: number
  requests_5m: number
  errors_5m: number
  requests: number
  errors: number
  stream_samples: number
  bursts: number
}

export type ProbePoint = Pick<ProbeRun, 'status' | 'started_at' | 'model' | 'first_token_ms' | 'duration_ms'> & { reviewed?: boolean; error_code?: 'timeout' | 'upstream_408' | 'upstream_504' | '' }
export type MetricStatus = 'ok' | 'timeout' | 'busy' | 'limit' | 'error'

export interface QualitySummary {
  metrics_status?: MetricStatus
  metrics: AccountQualityMetrics | null
  recent: ProbePoint[]
  scheduled: boolean
  paused_reason: string
  guard_enabled: boolean
  isolated: boolean
  wrong_streak: number
  correct_streak: number
  next_run_at: string | null
}

export interface MetricsRow {
  metrics_hidden?: boolean
  metrics_status?: MetricStatus
  metrics: (AccountQualityMetrics & { as_of?: string; stale?: boolean }) | null
}

export interface MetricsBatch {
  rows: Record<number, MetricsRow>
  as_of: string
  metrics_unavailable: boolean
  window_hours: number
}

export interface QualityBatch {
  rows: Record<number, QualitySummary>
  as_of: string
  metrics_unavailable: boolean
}

const base = '/admin/accounts'
const banks = base + '/probe-banks'
const probe = (id: number) => base + '/' + id + '/quality-probe'

export const qualityAPI = {
  async defaults() {
    const { data } = await apiClient.get<ProbeDefaults>(base + '/probe-defaults')
    return data
  },
  async saveDefaults(input: ProbeDefaults) {
    const { data } = await apiClient.put<ProbeDefaults>(base + '/probe-defaults', input)
    return data
  },
  async previewPlans(input: ProbeBatchInput) {
    const { data } = await apiClient.post<ProbeBatchPreview>(base + '/probe-plans/preview', input)
    return data
  },
  async applyPlans(input: ProbeBatchInput, changeID: string) {
    const { data } = await apiClient.post<ProbeBatchPreview>(base + '/probe-plans/apply', {
      ...input, change_id: changeID, confirm_cost: true
    })
    return data
  },
  async batch(ids: number[], includeMetrics: boolean, signal: AbortSignal) {
    const { data } = await apiClient.post<QualityBatch>(base + '/quality-batch', {
      account_ids: ids, include_metrics: includeMetrics
    }, { signal })
    return data
  },
  async metricsBatch(ids: number[], windowHours: number, signal: AbortSignal) {
    const { data } = await apiClient.post<MetricsBatch>(base + '/quality-metrics-batch', {
      account_ids: ids, window_hours: windowHours
    }, { signal })
    return data
  },
  async banks() {
    const { data } = await apiClient.get<ProbeBank[]>(banks)
    return data
  },
  async saveBank(id: number | null, input: BankInput) {
    const response = id == null
      ? await apiClient.post<ProbeBank>(banks, input)
      : await apiClient.put<ProbeBank>(banks + '/' + id, input)
    return response.data
  },
  async removeBank(id: number, revision: number) {
    await apiClient.delete(banks + '/' + id, { params: { revision } })
  },
  async details(accountID: number) {
    const { data } = await apiClient.get<ProbeDetails>(probe(accountID))
    return data
  },
  async savePlan(accountID: number, input: PlanInput) {
    const { data } = await apiClient.put<ProbePlan>(probe(accountID) + '/plan', { ...input, confirm_cost: input.enabled })
    return data
  },
  async acknowledge(accountID: number, runID: number) {
    await apiClient.post(probe(accountID) + '/' + runID + '/acknowledge')
  },
  async run(accountID: number, input: Pick<ProbePlan, 'bank_id' | 'bank_ids' | 'model'>) {
    // A refreshed auth session may replay the same transport request. Reuse
    // the client operation id so it never triggers a second upstream call.
    const key = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
    const { data } = await apiClient.post<ProbeRun>(probe(accountID) + '/run', {
      ...input, request_key: key, confirm_cost: true
    }, { timeout: 110000 })
    return data
  }
}
