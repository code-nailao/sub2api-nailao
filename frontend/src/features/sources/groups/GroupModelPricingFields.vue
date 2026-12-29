<template>
  <div class="border-t border-gray-200 pt-4 mt-4 dark:border-dark-400">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0 flex-1 max-sm:basis-full">
        <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t("admin.groups.modelPricing.title") }}</h4>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t("admin.groups.modelPricing.description") }}</p>
      </div>
      <button type="button" class="btn btn-secondary shrink-0 whitespace-nowrap" @click="form.model_pricing.push(emptyGroupPricing())">
        <Icon name="plus" size="sm" class="mr-1" />{{ t("admin.groups.modelPricing.add") }}
      </button>
    </div>
    <label class="mt-3 flex items-start gap-2">
      <input v-model="form.long_context_pricing_enabled" type="checkbox" class="mt-0.5" />
      <span>
        <span class="block text-sm text-gray-700 dark:text-gray-300">{{ t('admin.groups.modelPricing.longContext') }}</span>
        <span class="block text-xs text-gray-500">{{ t('admin.groups.modelPricing.longContextHint') }}</span>
      </span>
    </label>
    <div class="group-pricing-entries mt-3 space-y-2 [overflow-wrap:anywhere]">
      <PricingEntryCard
        v-for="(entry, index) in form.model_pricing"
        :key="index"
        :entry="entry"
        :platform="platform"
        hide-token-intervals
        :enable-service-tiers="supportsGroupOpenAIFast(platform)"
        @update="form.model_pricing[index] = $event"
        @remove="form.model_pricing.splice(index, 1)"
      />
    </div>
    <DeepSeekToolsFields
      v-if="platform === 'deepseek'"
      v-model="form.deepseek_tools"
      :eligible="form.subscription_type === 'standard'"
    />
    <div v-if="platform === 'deepseek' && form.deepseek_tools.enabled" class="mt-3 space-y-2">
      <div v-if="form.toolPrices.legacy" class="space-y-2">
        <p class="text-xs text-gray-500">{{ t('deepseekTools.legacyHint') }}</p>
        <button type="button" class="btn btn-secondary" data-testid="convert-tools"
          :disabled="!(form.rate_multiplier > 0)" @click="migrateToolPrices(form.toolPrices, form.rate_multiplier)">
          {{ t('deepseekTools.convert') }}
        </button>
      </div>
      <p v-else class="text-xs text-gray-500">{{ t('deepseekTools.baseHint') }}</p>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label v-for="tool in groupTools" :key="tool" class="input-label min-w-0">
          {{ t(`deepseekTools.${tool}Price`) }}
          <input class="input mt-1" type="number" min="0" step="any"
            :data-testid="`price-${tool}`" :value="form.toolPrices.prices[tool]"
            :readonly="form.toolPrices.legacy" :placeholder="t('deepseekTools.notOffered')"
            :required="tool === 'search' || tool === 'fetch'"
            @input="form.toolPrices.prices[tool] = readPrice($event)" />
          <span v-if="!form.toolPrices.legacy && form.toolPrices.prices[tool] != null" class="mt-1 block break-words text-xs font-normal text-gray-500">
            {{ t('deepseekTools.preview', { rate: form.rate_multiplier, price: formatPrice(form.toolPrices.prices[tool], form.rate_multiplier) }) }}
          </span>
        </label>
      </div>
      <p class="text-xs text-gray-500">{{ t('deepseekTools.mediaPriceHint') }}</p>
    </div>
  </div>

  <UpstreamRejectionBillingFields
    v-if="platform === 'grok' || form.upstream_rejection_billing_enabled"
    v-model:enabled="form.upstream_rejection_billing_enabled"
    v-model:price="form.upstream_rejection_price"
    :eligible="platform === 'grok' && form.subscription_type === 'standard'"
    :id-prefix="mode"
  />

  <div
    v-if="platform === 'grok'"
    class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
  >
    <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-1">
      {{ t("admin.groups.explicitPricing.title") }}
    </h4>
    <p class="text-xs text-gray-500 dark:text-gray-400 mb-3">
      {{ t("admin.groups.explicitPricing.description") }}
    </p>
    <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
      <div v-for="price in explicitPrices" :key="price.field">
        <label class="input-label" :for="`${mode}-${price.id}`">{{ t(price.label) }}</label>
        <input
          :id="`${mode}-${price.id}`"
          v-model.number="form[price.field]"
          type="number"
          step="0.000001"
          min="0"
          class="input"
          :placeholder="t(price.field === 'search_price_per_1k'
            ? 'admin.groups.explicitPricing.pricePlaceholder' : 'admin.groups.voicePricing.pricePlaceholder')"
          :data-testid="`${mode}-${price.id}`"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { GroupPlatform } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import PricingEntryCard from '@/components/admin/channel/PricingEntryCard.vue'
import DeepSeekToolsFields from '@/components/admin/group/DeepSeekToolsFields.vue'
import UpstreamRejectionBillingFields from '@/components/admin/group/UpstreamRejectionBillingFields.vue'
import { supportsGroupOpenAIFast } from '@/views/admin/groupsOpenAIFast'
import { emptyGroupPricing, type GroupPricing } from './groupPricing'
import { groupTools, migrateToolPrices } from './deepSeekPricing'

function readPrice(event: Event) {
  const input = event.target as HTMLInputElement
  return input.value === '' ? null : input.valueAsNumber
}

function formatPrice(price: number | null, rate: number) {
  if (price == null || !(rate > 0)) return '—'
  return Number((price * rate).toPrecision(12)).toString()
}

defineProps<{ platform: GroupPlatform; mode: 'create' | 'edit' }>()
const form = defineModel<GroupPricing>({ required: true })
const { t } = useI18n()

const explicitPrices = [
  { field: 'search_price_per_1k', id: 'search-price', label: 'admin.groups.explicitPricing.searchPricePer1k' },
  { field: 'audio_realtime_price_per_min', id: 'audio-realtime-price', label: 'admin.groups.voicePricing.audioRealtimePerMin' },
  { field: 'audio_tts_price_per_million_chars', id: 'audio-tts-price', label: 'admin.groups.voicePricing.audioTtsPerMillionChars' },
  { field: 'audio_stt_price_per_hour', id: 'audio-stt-price', label: 'admin.groups.voicePricing.audioSttPerHour' }
] as const
</script>

<style scoped>
/* The shared pricing card clips its animated body. Stack the models and billing
   mode when the two controls would be wider than the group dialog. */
@media (max-width: 479px) {
  .group-pricing-entries :deep(.collapsible-inner > .flex:first-child) {
    flex-direction: column;
  }

  .group-pricing-entries :deep(.collapsible-inner > .flex:first-child > div) {
    width: 100%;
  }
}
</style>
