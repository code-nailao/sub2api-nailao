<template>
  <!-- 图片生成计费配置 -->
  <div
    v-if="supportsImagePricingPlatform(platform)"
    class="border-t pt-4"
  >
    <label
      class="block mb-2 font-medium text-gray-700 dark:text-gray-300"
    >
      {{ t(imagePricingI18nKey(platform, "title")) }}
    </label>
    <p class="text-xs text-gray-500 dark:text-gray-400 mb-3">
      {{ t(imagePricingI18nKey(platform, "description")) }}
    </p>
    <div class="mb-4 grid grid-cols-1 gap-3 md:grid-cols-2">
      <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input
          v-model="form.allow_image_generation"
          type="checkbox"
          class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
        />
        {{ t(imagePricingI18nKey(platform, "allowImageGeneration")) }}
      </label>
      <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input
          v-model="form.image_rate_independent"
          type="checkbox"
          class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
        />
        {{ t(imagePricingI18nKey(platform, "independentMultiplier")) }}
      </label>
      <label
        v-if="
          form.allow_image_generation &&
          (platform === 'composite' || platform === 'openai')
        "
        class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300"
      >
        <input
          v-model="form.image_count_billing"
          type="checkbox"
          class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
        />
        {{ t("admin.groups.imagePricing.perImageBilling") }}
      </label>
    </div>
    <div
      v-if="form.image_rate_independent"
      class="mb-4"
    >
      <label class="input-label">{{
        t(imagePricingI18nKey(platform, "imageMultiplier"))
      }}</label>
      <input
        v-model.number="form.image_rate_multiplier"
        type="number"
        step="0.0001"
        min="0"
        class="input"
        placeholder="1"
      />
    </div>
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div v-for="tier in imagePricingTiers" :key="tier.key" class="min-w-0">
        <label class="input-label" :for="tier.key">{{ tier.label }} ($)</label>
        <input
          :id="tier.key"
          v-model.number="form[tier.key]"
          type="number"
          step="0.001"
          min="0"
          class="input"
          :placeholder="getImagePricePlaceholder(platform, tier.key)"
        />
      </div>
    </div>
    <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">
      {{ t(imagePricingI18nKey(platform, "modeHint")) }}
    </p>
    <div class="mt-2 rounded-lg bg-gray-50 p-3 text-xs text-gray-700 dark:bg-gray-800 dark:text-gray-300">
      <div class="mb-1 font-medium">
        {{ t(imagePricingI18nKey(platform, "finalPricePreview")) }}
      </div>
      <div class="grid grid-cols-2 gap-2 break-words sm:grid-cols-4">
        <div
          v-for="item in imagePreview"
          :key="item.label"
        >
          {{ item.label }}: {{ item.value }}
        </div>
      </div>
    </div>
    <div v-if="platform === 'gemini' && form.allow_image_generation" class="mt-4 border-t border-dashed border-gray-200 pt-4 dark:border-dark-700">
      <label
        class="flex items-center gap-2 text-sm font-medium text-gray-700 dark:text-gray-300"
      >
        <input
          v-model="form.allow_batch_image_generation"
          type="checkbox"
          class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
        />
        {{ t("admin.groups.imagePricing.allowBatchImageGeneration") }}
      </label>
      <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
        {{ t("admin.groups.imagePricing.batchSectionHint") }}
      </p>
      <div
        v-if="form.allow_batch_image_generation"
        class="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2"
      >
        <div>
          <label class="input-label">{{
            t("admin.groups.imagePricing.batchDiscountMultiplier")
          }}</label>
          <input
            v-model.number="form.batch_image_discount_multiplier"
            type="number"
            step="0.0001"
            min="0"
            class="input"
            placeholder="0.5"
          />
        </div>
        <div>
          <label class="input-label">{{
            t("admin.groups.imagePricing.batchHoldMultiplier")
          }}</label>
          <input
            v-model.number="form.batch_image_hold_multiplier"
            type="number"
            step="0.0001"
            min="0"
            class="input"
            placeholder="0.6"
          />
        </div>
      </div>
    </div>
    <p
      v-else-if="platform !== 'gemini'"
      class="mt-4 border-t border-dashed border-gray-200 pt-4 text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400"
    >
      {{ t("admin.groups.imagePricing.batchGeminiOnlyHint") }}
    </p>
  </div>

  <!-- 视频生成计费配置（仅 Grok 平台） -->
  <div
    v-if="supportsVideoPricingPlatform(platform)"
    class="border-t pt-4"
  >
    <label
      class="block mb-2 font-medium text-gray-700 dark:text-gray-300"
    >
      {{ t(videoPricingI18nKey("title")) }}
    </label>
    <p class="text-xs text-gray-500 dark:text-gray-400 mb-3">
      {{ t(videoPricingI18nKey("description")) }}
    </p>
    <div class="mb-4">
      <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input
          v-model="form.video_rate_independent"
          type="checkbox"
          class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
        />
        {{ t(videoPricingI18nKey("independentMultiplier")) }}
      </label>
    </div>
    <div
      v-if="form.video_rate_independent"
      class="mb-4"
    >
      <label class="input-label">{{
        t(videoPricingI18nKey("videoMultiplier"))
      }}</label>
      <input
        v-model.number="form.video_rate_multiplier"
        type="number"
        step="0.0001"
        min="0"
        class="input"
        placeholder="1"
      />
    </div>
    <div class="grid grid-cols-3 gap-3">
      <div v-for="tier in videoPricingTiers" :key="tier.key" class="min-w-0">
        <label class="input-label" :for="tier.key">{{ tier.label }} ($/s)</label>
        <input
          :id="tier.key"
          v-model.number="form[tier.key]"
          type="number"
          step="0.001"
          min="0"
          class="input"
          :placeholder="getVideoPricePlaceholder(platform, tier.key)"
        />
      </div>
    </div>
    <div
      class="mt-4 border-t border-dashed border-gray-200 pt-4 dark:border-dark-700"
      :data-testid="`${mode}-grok-video-model-prices`"
    >
      <p class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t("admin.groups.videoPricing.modelOverridesTitle") }}
      </p>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
        {{ t("admin.groups.videoPricing.modelOverridesDescription") }}
      </p>
      <div class="mt-3 space-y-3">
        <div
          v-for="family in videoModelPriceFamilyRows(form.video_model_prices)"
          :key="family.key"
          class="grid gap-2 sm:grid-cols-[minmax(0,1fr)_repeat(3,minmax(0,7rem))] sm:items-end"
        >
          <div class="min-w-0 break-all pb-1 font-mono text-xs text-gray-700 dark:text-gray-300">
            {{ family.label }}
          </div>
          <label
            v-for="resolution in grokVideoPriceResolutions"
            :key="resolution.key"
            class="block"
          >
            <span class="mb-1 block text-xs text-gray-500 dark:text-gray-400">
              {{ resolution.label }} ($/s)
            </span>
            <input
              v-model.number="form.video_model_prices[family.key][resolution.key]"
              type="number"
              step="0.001"
              min="0"
              class="input"
              :data-testid="`${mode}-grok-video-price-${family.key}-${resolution.key}`"
            />
          </label>
        </div>
      </div>
    </div>
    <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">
      {{ t(videoPricingI18nKey("modeHint")) }}
    </p>
    <div class="mt-2 rounded-lg bg-gray-50 p-3 text-xs text-gray-700 dark:bg-gray-800 dark:text-gray-300">
      <div class="mb-1 font-medium">
        {{ t(videoPricingI18nKey("finalPricePreview")) }}
      </div>
      <div class="grid grid-cols-3 gap-2 break-words">
        <div
          v-for="item in videoPreview"
          :key="item.label"
        >
          {{ item.label }}: {{ item.value }}
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GroupPlatform } from '@/types'
import {
  getDefaultImagePreviewPrice, getDefaultVideoPreviewPrice, getImagePricePlaceholder,
  getVideoPricePlaceholder, imagePricingI18nKey, videoPricingI18nKey,
  supportsImagePricingPlatform, supportsVideoPricingPlatform
} from '@/views/admin/groupsImagePricing'
import { grokVideoPriceResolutions, videoModelPriceFamilyRows } from '@/views/admin/groupsVideoModelPricing'
import { previewPrice, type GroupPricing } from './groupPricing'

const props = defineProps<{ platform: GroupPlatform; mode: 'create' | 'edit' }>()
const form = defineModel<GroupPricing>({ required: true })
const { t } = useI18n()

const imagePricingTiers = [
  { key: 'image_price_1k', label: '1K', optional: false },
  { key: 'image_price_2k', label: '2K', optional: false },
  { key: 'image_price_4k', label: '4K', optional: false },
  { key: 'image_price_8k', label: '8K', optional: true },
] as const

const videoPricingTiers = [
  { key: 'video_price_480p', label: '480p' },
  { key: 'video_price_720p', label: '720p' },
  { key: 'video_price_1080p', label: '1080p' },
] as const

const imagePreview = computed(() => {
  const pricing = form.value
  const rate = pricing.image_rate_independent ? pricing.image_rate_multiplier : pricing.rate_multiplier
  return imagePricingTiers.flatMap(({ key, label, optional }) => {
    const value = previewPrice(
      pricing[key], getDefaultImagePreviewPrice(props.platform, key), rate,
      optional ? null : t('admin.groups.imagePricing.notConfigured')
    )
    return value === null ? [] : [{ label, value }]
  })
})

const videoPreview = computed(() => {
  const pricing = form.value
  const rate = pricing.video_rate_independent ? pricing.video_rate_multiplier : pricing.rate_multiplier
  return videoPricingTiers.map(({ key, label }) => ({
    label,
    value: previewPrice(pricing[key], getDefaultVideoPreviewPrice(props.platform, key), rate,
      t('admin.groups.videoPricing.notConfigured'))
  }))
})
</script>
