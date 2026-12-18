import { apiClient } from '@/api/client'

export type Outcome = 'completed' | 'failed' | 'canceled' | 'incomplete' | 'unknown'
type Source = 'timing' | 'usage' | 'error'
type Stage = 'read_body' | 'auth' | 'routing' | 'connect' | 'first_byte' | 'upstream'
  | 'first_token' | 'first_visible' | 'forward' | 'response' | 'total'

export interface ConnectionQuery {
  page: number
  page_size: number
  hours: number
  request_id?: string
  upstream_request_id?: string
  account_id?: number
  zero_output?: true
  errors_only?: true
}

interface Correlation {
  account_id: number | null
  upstream_request_id: string | null
}

export interface Connection extends Correlation {
  id: string
  created_at: string
  started_at: string | null
  request_id: string | null
  client_request_id: string | null
  usage_request_id: string | null
  model: string | null
  stream: boolean | null
  status_code: number | null
  upstream_status_code: number | null
  outcome: Outcome
  has_error: boolean
  zero_output: boolean | null
  input_tokens: number | null
  output_tokens: number | null
  billing_type: 'balance' | 'subscription' | null
  currency: 'USD' | 'CNY' | null
  actual_cost: string | null
  total_ms: number | null
  first_token_ms: number | null
  first_visible_ms: number | null
  attempt_count: number | null
  sources: Source[]
}

export interface ConnectionPage {
  items: Connection[]
  page: number
  page_size: number
  has_more: boolean
  truncated: boolean
}

interface Attempt extends Correlation {
  index: number
  status_code: number | null
  outcome: Outcome
  connect_ms: number | null
  first_byte_ms: number | null
  upstream_ms: number | null
  first_token_ms: number | null
  first_visible_ms: number | null
  forward_ms: number | null
}

interface ErrorEvent extends Correlation {
  at: string | null
  kind: string | null
  phase: string | null
  status_code: number | null
  upstream_status_code: number | null
}

export interface ConnectionDetail extends Connection {
  timeline: { stage: Stage; ms: number | null; source: Source | null }[]
  events: ErrorEvent[]
  attempts: Attempt[]
}

const endpoint = '/admin/connections'

export async function listConnections(params: ConnectionQuery, signal: AbortSignal) {
  const { data } = await apiClient.get<ConnectionPage>(endpoint, { params, signal })
  return data
}

export async function getConnection(id: string, signal: AbortSignal) {
  const { data } = await apiClient.get<ConnectionDetail>(`${endpoint}/${encodeURIComponent(id)}`, { signal })
  return data
}
