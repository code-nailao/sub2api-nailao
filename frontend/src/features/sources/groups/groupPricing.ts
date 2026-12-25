import type { AdminGroup, GroupPlatform, GroupModelPricing } from '@/types'
import { validGroupRate } from './groupRate'
import { groupTools, readToolPrices, toolPricingEntries } from './deepSeekPricing'
import { defaultDeepSeekTools } from '@/utils/deepseekTools'
import { isValidRejectionAmount } from '@/utils/upstreamRejection'
import { createVideoModelPricesForm, serializeVideoModelPrices } from '@/views/admin/groupsVideoModelPricing'
import {
  isProfitControlPlatform, profitDecimalToPercent, profitPercentToDecimal, validateProfitControlFormState
} from '@/views/admin/groupsProfitControl'
import type { PricingFormEntry } from '@/components/admin/channel/types'
import {
  apiIntervalsToForm,
  createDefaultTimePricingForm,
  formIntervalsToAPI,
  formReasoningEffortMultipliersToAPI,
  mTokToPerToken,
  perTokenToMTok,
  toNullableNumber,
  validateReasoningEffortMultipliers,
} from '@/components/admin/channel/types'
import type { ChannelModelPricing } from '@/api/admin/channels'

export type PricingTranslate = Parameters<typeof validateReasoningEffortMultipliers>[1]

function optionalTierMultiplier(value: number | string | null | undefined, t: PricingTranslate): number | null {
  if (value == null || value === '') return null
  const number = Number(value)
  if (!Number.isFinite(number) || number <= 0) throw new Error(t('admin.channels.form.tierMultiplierInvalid'))
  return number
}

export const emptyGroupPricing = (): PricingFormEntry => ({
  models: [],
  billing_mode: 'token',
  input_price: null,
  output_price: null,
  cache_write_price: null,
  cache_write_1h_price: null,
  cache_write_12h_price: null,
  cache_read_price: null,
  fast_multiplier: null,
  ultrafast_multiplier: null,
  flex_multiplier: null,
  reasoning_effort_multipliers: null,
  image_input_price: null,
  image_output_price: null,
  per_request_price: null,
  intervals: [],
  time_pricing: createDefaultTimePricingForm(),
})

const groupPricingFromAPI = (
  pricing: GroupModelPricing[] | undefined,
): PricingFormEntry[] =>
  (pricing || []).filter((entry): entry is ChannelModelPricing => entry.billing_mode !== 'tool').map((entry) => ({
    models: [...(entry.models || [])],
    billing_mode: entry.billing_mode || 'token',
    input_price: perTokenToMTok(entry.input_price),
    output_price: perTokenToMTok(entry.output_price),
    cache_write_price: perTokenToMTok(entry.cache_write_price),
    cache_write_1h_price: perTokenToMTok(entry.cache_write_1h_price),
    cache_write_12h_price: perTokenToMTok(entry.cache_write_12h_price),
    cache_read_price: perTokenToMTok(entry.cache_read_price),
    fast_multiplier: entry.fast_multiplier,
    ultrafast_multiplier: entry.ultrafast_multiplier,
    flex_multiplier: entry.flex_multiplier,
    reasoning_effort_multipliers: entry.reasoning_effort_multipliers
      ? { ...entry.reasoning_effort_multipliers }
      : null,
    image_input_price: perTokenToMTok(entry.image_input_price),
    image_output_price: perTokenToMTok(entry.image_output_price),
    per_request_price: entry.per_request_price,
    intervals: apiIntervalsToForm(entry.intervals || []),
    time_pricing: createDefaultTimePricingForm(),
  }))

const groupPricingToAPI = (
  pricing: PricingFormEntry[],
  platform: string,
  t: PricingTranslate,
): ChannelModelPricing[] =>
  pricing
    .filter((entry) => entry.models.length > 0)
    .map((entry) => ({
      platform,
      models: entry.models,
      billing_mode: entry.billing_mode,
      input_price: mTokToPerToken(entry.input_price),
      output_price: mTokToPerToken(entry.output_price),
      cache_write_price: mTokToPerToken(entry.cache_write_price),
      cache_write_1h_price: mTokToPerToken(entry.cache_write_1h_price),
      cache_write_12h_price: mTokToPerToken(entry.cache_write_12h_price),
      cache_read_price: mTokToPerToken(entry.cache_read_price),
      fast_multiplier: optionalTierMultiplier(entry.fast_multiplier, t),
      ultrafast_multiplier: optionalTierMultiplier(entry.ultrafast_multiplier, t),
      flex_multiplier: optionalTierMultiplier(entry.flex_multiplier, t),
      reasoning_effort_multipliers: formReasoningEffortMultipliersToAPI(
        entry.reasoning_effort_multipliers,
      ),
      image_input_price: mTokToPerToken(entry.image_input_price),
      image_output_price: mTokToPerToken(entry.image_output_price),
      per_request_price: toNullableNumber(entry.per_request_price),
      intervals:
        entry.billing_mode === 'token'
          ? []
          : formIntervalsToAPI(entry.intervals || []),
      time_pricing: null,
    }))

export function createGroupPricing(group?: AdminGroup) {
  return {
    rate_multiplier: group?.rate_multiplier ?? 1,
    existingZeroRate: group?.rate_multiplier === 0,
    subscription_type: group?.subscription_type || 'standard',
    daily_limit_usd: group?.daily_limit_usd ?? null,
    weekly_limit_usd: group?.weekly_limit_usd ?? null,
    monthly_limit_usd: group?.monthly_limit_usd ?? null,
    peak_rate_enabled: group?.peak_rate_enabled ?? false,
    peak_start: group?.peak_start ?? '',
    peak_end: group?.peak_end ?? '',
    peak_rate_multiplier: group?.peak_rate_multiplier ?? 1,
    profit_control_enabled: group?.profit_control_enabled ?? false,
    profit_min_margin_percent: profitDecimalToPercent(group?.profit_min_margin),
    profit_safety_buffer_percent: profitDecimalToPercent(group?.profit_safety_buffer),
    long_context_pricing_enabled: group?.long_context_pricing_enabled ?? true,
    model_pricing: groupPricingFromAPI(group?.model_pricing),
    toolPrices: readToolPrices(group),
    allow_image_generation: group?.allow_image_generation ?? false,
    allow_batch_image_generation: group?.allow_batch_image_generation ?? false,
    image_count_billing: group?.image_count_billing ?? false,
    image_rate_independent: group?.image_rate_independent ?? false,
    image_rate_multiplier: group?.image_rate_multiplier ?? 1,
    batch_image_discount_multiplier: group?.batch_image_discount_multiplier ?? 0.5,
    batch_image_hold_multiplier: group?.batch_image_hold_multiplier ?? 0.6,
    image_price_1k: group ? group.image_price_1k : null,
    image_price_2k: group ? group.image_price_2k : null,
    image_price_4k: group ? group.image_price_4k : null,
    image_price_8k: group?.image_price_8k ?? null,
    video_rate_independent: group?.video_rate_independent ?? false,
    video_rate_multiplier: group?.video_rate_multiplier ?? 1,
    video_price_480p: group ? group.video_price_480p : null,
    video_price_720p: group ? group.video_price_720p : null,
    video_price_1080p: group ? group.video_price_1080p : null,
    video_model_prices: createVideoModelPricesForm(group?.video_model_prices),
    upstream_rejection_billing_enabled: group?.upstream_rejection_billing_enabled ?? false,
    upstream_rejection_price: (group?.upstream_rejection_price ?? 0.1) as number | string,
    web_search_price_per_call: group?.web_search_price_per_call ?? null,
    deepseek_tools: { ...defaultDeepSeekTools(), ...group?.deepseek_tools },
    search_price_per_1k: group?.search_price_per_1k ?? null,
    audio_realtime_price_per_min: group?.audio_realtime_price_per_min ?? null,
    audio_tts_price_per_million_chars: group?.audio_tts_price_per_million_chars ?? null,
    audio_stt_price_per_hour: group?.audio_stt_price_per_hour ?? null
  }
}
export type GroupPricing = ReturnType<typeof createGroupPricing>

export function resetDisabledBatchImagePricing(form: GroupPricing, platform: GroupPlatform) {
  if (platform !== 'gemini' || !form.allow_image_generation) {
    form.allow_batch_image_generation = false
  }
  if (!form.allow_batch_image_generation) {
    form.batch_image_discount_multiplier = 0.5
    form.batch_image_hold_multiplier = 0.6
  }
  if (
    !form.allow_image_generation ||
    (platform !== 'composite' && platform !== 'openai')
  ) {
    form.image_count_billing = false
  }
}

export function validateGroupPricing(form: GroupPricing, platform: GroupPlatform, t: PricingTranslate) {
  if (!validGroupRate(form.rate_multiplier) && !(form.existingZeroRate && form.rate_multiplier === 0)) {
    return { message: t('admin.groups.ratePrecision') }
  }
  const profitError = validateProfitControlFormState({ platform, ...form })
  if (profitError) return { message: t(`admin.groups.profitControl.${profitError}`) }
  if (form.upstream_rejection_billing_enabled && (platform !== 'grok' || form.subscription_type !== 'standard')) {
    return { message: t('upstreamRejection.eligibleOnly') }
  }
  if (!isValidRejectionAmount(form.upstream_rejection_price, form.upstream_rejection_billing_enabled)) {
    return { message: t('upstreamRejection.invalidPrice'), field: 'rejection-price' }
  }
  if (platform === 'deepseek' && form.subscription_type === 'standard') {
    const { prices } = form.toolPrices
    if (form.deepseek_tools.enabled && (prices.search == null || prices.fetch == null)) {
      return { message: t('deepseekTools.requiredPrices') }
    }
    if (groupTools.some(tool => {
      const value = prices[tool]
      return value != null && (!Number.isFinite(value) || value < 0 || !Number.isFinite(value * form.rate_multiplier))
    })) return { message: t('deepseekTools.invalidPrice') }
    if (form.model_pricing.some(entry => entry.models.some(model => /^deepseek-tools-(search|fetch|ocr|asr|tts)$/i.test(model.trim())))) {
      return { message: t('deepseekTools.reservedTool') }
    }
  }
  for (const entry of form.model_pricing) {
    const error = validateReasoningEffortMultipliers(entry.reasoning_effort_multipliers, t)
    if (error) return { message: `${entry.models.join(', ') || t('admin.channels.form.unnamed')}: ${error}` }
  }
  return null
}

function optionalLimit(value: number | string | null) {
  const parsed = Number(value)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : null
}

const normalizeRateMultiplier = (
  value: number | string | null | undefined,
): number => {
  if (value === null || value === undefined || value === '') {
    return 1
  }
  const parsed = Number(value)
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : 1
}

export function groupPricingPayload(pricing: GroupPricing, platform: GroupPlatform, editing: boolean, t: PricingTranslate) {
  const form = { ...pricing }
  resetDisabledBatchImagePricing(form, platform)
  const {
    profit_min_margin_percent, profit_safety_buffer_percent, video_model_prices, toolPrices, existingZeroRate,
    ...fields
  } = form
  const videoPrices = serializeVideoModelPrices(video_model_prices)
  const metered = platform === 'deepseek' && form.subscription_type === 'standard' && !toolPrices.legacy
  const modelPricing: GroupModelPricing[] = groupPricingToAPI(form.model_pricing, platform, t)
  if (metered) {
    modelPricing.push(...toolPricingEntries(toolPrices))
    // The old search column needs the API's clear sentinel on migration.
    form.search_price_per_1k = null
    fields.deepseek_tools = { ...defaultDeepSeekTools(), enabled: form.deepseek_tools.enabled,
      auto_inject: form.deepseek_tools.auto_inject, account_id: form.deepseek_tools.account_id }
  }
  // A cleared numeric input is ''. On update null leaves an existing price untouched,
  // so the API needs -1 to clear it. An explicit zero remains free in both modes.
  const price = (value: number | '' | null) =>
    value === '' || value === null ? (editing ? -1 : null) : value

  return {
    ...fields,
    // Omission preserves a historical zero without submitting a new free rate.
    rate_multiplier: editing && existingZeroRate && form.rate_multiplier === 0 ? undefined : form.rate_multiplier,
    daily_limit_usd: optionalLimit(form.daily_limit_usd),
    weekly_limit_usd: optionalLimit(form.weekly_limit_usd),
    monthly_limit_usd: optionalLimit(form.monthly_limit_usd),
    model_pricing: modelPricing,
    profit_control_enabled: isProfitControlPlatform(platform) && form.profit_control_enabled,
    profit_min_margin: profitPercentToDecimal(profit_min_margin_percent),
    profit_safety_buffer: profitPercentToDecimal(profit_safety_buffer_percent),
    upstream_rejection_price: Number(form.upstream_rejection_price),
    peak_rate_multiplier: normalizeRateMultiplier(form.peak_rate_multiplier),
    batch_image_discount_multiplier: normalizeRateMultiplier(form.batch_image_discount_multiplier),
    batch_image_hold_multiplier: normalizeRateMultiplier(form.batch_image_hold_multiplier),
    image_rate_multiplier: normalizeRateMultiplier(form.image_rate_multiplier),
    video_rate_multiplier: normalizeRateMultiplier(form.video_rate_multiplier),
    ...(editing || Object.keys(videoPrices).length ? { video_model_prices: videoPrices } : {}),
    image_price_1k: price(form.image_price_1k),
    image_price_2k: price(form.image_price_2k),
    image_price_4k: price(form.image_price_4k),
    image_price_8k: price(form.image_price_8k),
    video_price_480p: price(form.video_price_480p),
    video_price_720p: price(form.video_price_720p),
    video_price_1080p: price(form.video_price_1080p),
    search_price_per_1k: price(form.search_price_per_1k),
    audio_realtime_price_per_min: price(form.audio_realtime_price_per_min),
    audio_tts_price_per_million_chars: price(form.audio_tts_price_per_million_chars),
    audio_stt_price_per_hour: price(form.audio_stt_price_per_hour),
    web_search_price_per_call: price(form.web_search_price_per_call)
  }
}

// The web search default follows the per-call price used by the API.
export const defaultWebSearchPrice = 0.01

export function previewPrice(
  value: number | string | null, fallback: number | null, rate: number | string | null, unavailable: string | null
) {
  const parsed = Number(value)
  const base = value == null || value === '' || !Number.isFinite(parsed) || parsed < 0 ? fallback : parsed
  const multiplier = rate == null || rate === '' || !Number.isFinite(Number(rate)) ? 1 : Number(rate)
  if (base === null) return unavailable
  const price = base * multiplier
  if (!Number.isFinite(price) || price < 0) return unavailable
  return `$${price.toFixed(6).replace(/0+$/, '').replace(/\.$/, '')}`
}
