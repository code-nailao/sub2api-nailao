import { apiClient } from '@/api/client'
import type { ModelHubGroup, ModelHubModel, ModelHubParams } from '@/types'

export interface HubModel extends ModelHubModel {
  discovered_params?: ModelHubParams
}

export interface HubCatalog extends ModelHubGroup {
  models: HubModel[]
  group_id: number
  name?: string
  revision: number
  synced_at?: string
  paused: boolean
}

export interface ReviewTask {
  id: string
  group_id: number
  model: string
  capability: string
  state: string
  has_upstream_id: boolean
  created_at: string
  reason: string
  hold: number
}
export interface ReviewPage {
  items: ReviewTask[]
  next_cursor: string
}
export interface ReviewRequest {
  action: 'query' | 'bind' | 'release'
  upstream_id?: string
  reason: string
}
export interface ReviewResult { ok: true }

const base = '/admin/model-hub'

export const modelHubAdmin = {
  async list() {
    const { data } = await apiClient.get<HubCatalog[]>(`${base}/groups`)
    return data
  },

  async sync({ group_id }: HubCatalog) {
    // Discovery may use the server's full 90-second deadline.
    const { data } = await apiClient.post<HubCatalog>(`${base}/groups/${group_id}/sync`, undefined, { timeout: 95000 })
    return data
  },

  async save({ group_id, revision, paused, models }: HubCatalog) {
    const { data } = await apiClient.put<HubCatalog>(`${base}/groups/${group_id}`, {
      revision, paused,
      models: models.map(({ id, capability, enabled, verified, max_cost, params }) => ({
        id, capability, enabled, verified, max_cost, params
      }))
    })
    return data
  },

  async reviewList(before?: string) {
    const url = `${base}/review`
    const { data } = before
      ? await apiClient.get<ReviewPage>(url, { params: { before } })
      : await apiClient.get<ReviewPage>(url)
    return data
  },

  async review(id: string, { action, reason, upstream_id }: ReviewRequest) {
    const { data } = await apiClient.post<ReviewResult>(`${base}/review/${encodeURIComponent(id)}`, {
      action, reason: reason.trim(),
      ...(action === 'bind' && { upstream_id: upstream_id?.trim() })
    })
    return data
  }
}
