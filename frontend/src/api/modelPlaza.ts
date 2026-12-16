/**
 * Model Plaza API（公开端点，可匿名访问）
 * 以分组为中心的模型价目：分组信息 + 模型渠道定价 + LiteLLM 官方参考价。
 * 带 token 请求时后端会额外返回专属分组与用户专属倍率。
 */

import { apiClient } from './client'
import { readPrefetchedPlaza } from '@/features/sources/prefetch/publicPlaza'
import type { ModelPlazaResponse } from '../../../extensions/sources-ui/model-plaza/types'
export type {
  ModelPlazaGroup,
  ModelPlazaResponse,
  PlazaLongContextBasis,
  PlazaModel,
  PlazaOfficialPricing,
  PlazaTimePricing,
  PlazaTimePricingPeriod,
  PlazaTool,
  PlazaToolPricing
} from '../../../extensions/sources-ui/model-plaza/types'

/** 获取模型广场数据。开关未启用时后端返回 404。 */
export async function getModelPlaza(options?: { signal?: AbortSignal }): Promise<ModelPlazaResponse> {
  // A caller with its own cancellation signal must retain control over its request.
  const prefetched = !options?.signal && readPrefetchedPlaza()
  if (prefetched) {
    const catalog = await prefetched
    if (catalog) return catalog
  }
  const { data } = await apiClient.get<ModelPlazaResponse>('/model-plaza', {
    signal: options?.signal
  })
  return data
}

export const modelPlazaAPI = { getModelPlaza }

export default modelPlazaAPI
