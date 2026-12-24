import { apiClient } from '@/api/client'
import type { QualitySummary } from './api'

export interface QualityVisibility {
  revision: number
  probe_excluded_group_ids: number[]
  metrics_excluded_group_ids: number[]
}

// Optional on older quality-batch responses. The server resolves effective
// memberships in one snapshot; never infer these flags from a group label.
export interface QualityVisibilityRow extends QualitySummary {
  probe_hidden?: boolean
  metrics_hidden?: boolean
}

const path = '/admin/accounts/quality-visibility'

function checked(data: QualityVisibility) {
  const valid = (ids: number[]) => Array.isArray(ids) && new Set(ids).size === ids.length &&
    ids.every(id => Number.isSafeInteger(id) && id > 0)
  if (!Number.isSafeInteger(data?.revision) || data.revision < 0 ||
    !valid(data.probe_excluded_group_ids) || !valid(data.metrics_excluded_group_ids)) {
    throw new Error('Invalid quality visibility response')
  }
  return data
}

export const visibilityAPI = {
  async get() {
    const { data } = await apiClient.get<QualityVisibility>(path)
    return checked(data)
  },
  async save(input: QualityVisibility) {
    const { data } = await apiClient.put<QualityVisibility>(path, input)
    return checked(data)
  }
}
