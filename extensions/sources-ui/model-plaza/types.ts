import type { ModelHubModel } from './hubTypes'

/** Public model-plaza display contracts, shared by Main and Portal. */
export const BILLING_MODE_TOKEN = 'token' as const
export const BILLING_MODE_PER_REQUEST = 'per_request' as const
export const BILLING_MODE_IMAGE = 'image' as const
export const BILLING_MODE_VIDEO = 'video' as const
export type BillingMode =
  | typeof BILLING_MODE_TOKEN
  | typeof BILLING_MODE_PER_REQUEST
  | typeof BILLING_MODE_IMAGE
  | typeof BILLING_MODE_VIDEO

export interface UserPricingInterval {
  min_tokens: number
  max_tokens: number | null
  tier_label?: string
  input_price: number | null
  output_price: number | null
  cache_write_price: number | null
  cache_write_1h_price?: number | null
  cache_write_12h_price?: number | null
  cache_read_price: number | null
  image_input_price?: number | null
  image_output_price?: number | null
  input_multiplier?: number | null
  output_multiplier?: number | null
  cache_write_multiplier?: number | null
  cache_read_multiplier?: number | null
  per_request_price: number | null
}

export interface UserSupportedModelPricing {
  billing_mode: BillingMode
  input_price: number | null
  output_price: number | null
  cache_write_price: number | null
  cache_write_1h_price?: number | null
  cache_write_12h_price?: number | null
  cache_read_price: number | null
  reasoning_effort_multipliers?: Record<string, number> | null
  image_input_price: number | null
  image_output_price: number | null
  per_request_price: number | null
  intervals: UserPricingInterval[]
}

export type OfficialPriceCurrency = 'CNY' | 'USD'
export type PriceCurrency = OfficialPriceCurrency | 'CREDIT'

/** 官方参考价，单价为每 Token；币种独立于渠道售价。 */
export interface PlazaOfficialPricing {
  /** 旧响应未注明时仍为系统目录 USD，不按模型名猜币种。 */
  currency?: OfficialPriceCurrency
  source_url?: string
  basis?: string
  verified_at?: string
  image_input_price?: number | null
  image_output_price?: number | null
  input_price: number | null
  output_price: number | null
  /** 5m 缓存写入（= LiteLLM cache_creation）。 */
  cache_write_price: number | null
  /** 1h 缓存写入（LiteLLM cache_creation_above_1hr），多数模型缺失。 */
  cache_write_1h_price?: number | null
  cache_write_12h_price?: number | null
  cache_read_price: number | null
  /** 官方长上下文阶梯（多档模型才有），不受分组开关影响。 */
  intervals?: UserPricingInterval[]
}

/**
 * 多档时的计价基准：
 * - whole_request：整单按所在档单价计价（目录阶梯、渠道区间）；
 * - marginal：仅超出阈值的部分按该档单价计价（平台旧规则）。
 */
export type PlazaLongContextBasis = 'whole_request' | 'marginal'

/** 分时倍率时段：配置时区当天 [start_time, end_time) 内整单实付乘 multiplier。 */
export interface PlazaTimePricingPeriod {
  start_time: string
  end_time: string
  multiplier: number
}

/** 计费会生效的分时倍率（仅倍率 ≠ 1 的时段，已按开始时间升序）。 */
export interface PlazaTimePricing {
  /** IANA 时区名，如 Asia/Shanghai。 */
  timezone: string
  /** true 时时段仅周一至周五生效，周末整天按标准价计费。 */
  weekdays_only?: boolean
  periods: PlazaTimePricingPeriod[]
}

export interface PlazaModel {
  /** 实际扣费单位；旧响应视为站内余额 CREDIT，不按模型分类推断币种。 */
  pricing_currency?: PriceCurrency
  name: string
  platform: string
  /** 实收口径的展示定价：档位可提供绝对单价或相对基础价倍率；均为标准时段价。 */
  pricing: UserSupportedModelPricing | null
  official_pricing: PlazaOfficialPricing | null
  /** 仅多档模型返回。 */
  long_context_basis?: PlazaLongContextBasis
  /** 仅配置了分时倍率的模型返回。 */
  time_pricing?: PlazaTimePricing
}

export type PlazaTool = 'search' | 'fetch' | 'ocr' | 'asr' | 'tts'

/** price is final. Legacy rows have no base price or rate. */
export interface PlazaToolPricing {
  tool: PlazaTool
  base_price?: number
  rate_multiplier?: number
  price: number
  unit: 'per_1k_requests' | 'per_1k_pages' | 'per_hour' | 'per_10k_chars'
  currency: 'CNY'
}

/** Decimal reference amounts are public display data, never a settlement instruction. */
export interface PlazaHubReferencePrice {
  unit: string
  variant?: string
  resolution?: string
  quality?: string
  usd: string
  /** Already reflects the effective group or personal rate. */
  credit: string
  estimated?: boolean
}

export interface PlazaHubModel extends Omit<ModelHubModel, 'pricing' | 'params'> {
  /** Reservation estimate already includes the applicable rate. */
  estimated_max_credit: number
  reference_prices?: PlazaHubReferencePrice[]
  units?: string[]
}

export interface ModelPlazaGroup {
  model_hub?: { icon?: string; models: PlazaHubModel[] }
  id: number
  name: string
  description: string
  platform: string
  /** 'standard' | 'subscription' */
  subscription_type: string
  rate_multiplier: number
  /** Final fixed rejection fee, independent of all normal usage multipliers. */
  upstream_rejection_billing_enabled?: boolean
  upstream_rejection_price?: number
  /** 登录且管理员为该用户配了专属倍率时返回；生效倍率 = user_rate ?? rate_multiplier。 */
  user_rate_multiplier?: number
  peak_rate_enabled: boolean
  peak_start: string
  peak_end: string
  peak_rate_multiplier: number
  is_exclusive: boolean
  /** 生图独立倍率：true 时图片计费模型的实付倍率取 image_rate_multiplier，不取分组/专属倍率。 */
  image_rate_independent: boolean
  image_rate_multiplier: number
  /** 视频独立倍率开启时，覆盖视频模型的分组/用户专属倍率。 */
  video_rate_independent: boolean
  video_rate_multiplier: number
  /** 分组是否启用长上下文阶梯计费；false 时实付列只展示最低档，官方阶梯仅供参考。 */
  long_context_pricing_enabled: boolean
  models: PlazaModel[]
  /** Omitted when the group does not offer tools. */
  tool_pricing?: PlazaToolPricing[]
}

export interface ModelPlazaResponse {
  /** 管理员配置的全局价格说明（Markdown）。 */
  description: string
  /** 管理员配置的国模分组说明；为空时前端回退到默认文案。 */
  cn_note?: string
  /** 管理员配置的国产模型识别前缀；为空时前端回退内置列表。 */
  cn_prefixes?: string[]
  groups: ModelPlazaGroup[]
}
