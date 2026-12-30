<template>
  <div
    class="flex min-w-0 flex-1"
    :class="wrap
      ? '@container flex-wrap items-center gap-x-1.5 gap-y-1'
      : 'items-start justify-between gap-3'"
  >
    <div
      :class="wrap ? 'contents' : 'flex min-w-0 flex-1 flex-col items-start'"
      :title="description || undefined"
    >
      <!-- Keep enough room for a readable name. If the rate pair is wider
           than the remaining space, move it to the next line as one unit. -->
      <div :class="wrap ? 'flex min-w-0 flex-[1_0_40%]' : 'contents'">
        <GroupBadge
          :name="name"
          :platform="platform"
          :model-hub="modelHub"
          :subscription-type="subscriptionType"
          :show-rate="false"
          :truncate="!wrap"
          class="groupOptionItemBadge"
          :class="wrap && 'max-w-full text-left font-semibold! [&>span]:text-balance @max-[17rem]:gap-1 @max-[17rem]:px-1.5'"
          :title="wrap ? name : undefined"
        />
      </div>
      <span
        v-if="description"
        :class="wrap ? 'order-last' : 'mt-1.5'"
        class="w-full whitespace-pre-line [overflow-wrap:anywhere] text-left text-xs leading-relaxed text-gray-500 dark:text-gray-400 line-clamp-3"
      >
        {{ description }}
      </span>
    </div>

    <div :class="wrap ? 'contents' : 'flex shrink-0 items-center gap-2 pt-0.5'">
      <div :class="wrap ? 'contents' : 'flex shrink-0 flex-col items-end gap-1'">
        <div class="flex items-center gap-2" :class="wrap && 'ml-auto max-w-full self-start @max-[19rem]:gap-1.5'">
          <slot name="signal" />
          <span
            v-if="rateMultiplier !== undefined"
            class="inline-flex items-center whitespace-nowrap rounded-full px-3 py-1 text-xs font-semibold"
            :class="[ratePillClass, wrap && 'min-w-0 flex-wrap justify-end @max-[19rem]:px-2']"
          >
            <template v-if="hasCustomRate">
              <span class="mr-1 line-through opacity-50">{{ rateMultiplier }}x</span>
              <span class="font-bold">{{ userRateMultiplier }}x</span>
            </template>
            <span v-else-if="wrap">
              {{ rateMultiplier }}x <span class="@max-[17rem]:sr-only">{{ t('admin.groups.rateLabel') }}</span>
            </span>
            <template v-else>
              {{ rateMultiplier }}x {{ t('admin.groups.rateLabel') }}
            </template>
          </span>
        </div>
        <span
          v-if="hasPeakRate"
          :class="wrap ? 'order-last max-w-full rounded-md px-2 text-left [overflow-wrap:anywhere]' : 'whitespace-nowrap rounded-full px-3'"
          class="inline-flex items-center bg-amber-50 py-1 text-xs font-semibold text-amber-700 dark:bg-amber-900/20 dark:text-amber-300"
          :title="peakRateTitle"
        >
          {{ peakRateText }}
        </span>
      </div>
      <svg
        v-if="showCheckmark && selected"
        class="h-4 w-4 shrink-0 text-primary-600 dark:text-primary-400"
        :class="wrap && 'order-first mt-1 self-start'"
        fill="none"
        stroke="currentColor"
        viewBox="0 0 24 24"
        stroke-width="2"
      >
        <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
      </svg>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from './GroupBadge.vue'
import type { SubscriptionType, GroupPlatform, ModelHubGroup } from '@/types'
import { useAppStore } from '@/stores/app'
import { groupBadgeClass } from '@/utils/platformColors'
import { formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'

const { t } = useI18n()

interface Props {
  name: string
  platform: GroupPlatform
  modelHub?: ModelHubGroup
  subscriptionType?: SubscriptionType
  rateMultiplier?: number
  userRateMultiplier?: number | null
  peakRateEnabled?: boolean
  peakStart?: string
  peakEnd?: string
  peakRateMultiplier?: number
  description?: string | null
  selected?: boolean
  showCheckmark?: boolean
  wrap?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  subscriptionType: 'standard',
  selected: false,
  showCheckmark: true,
  userRateMultiplier: null,
  peakRateEnabled: false
})

// Whether user has a custom rate different from default
const hasCustomRate = computed(() => {
  return (
    props.userRateMultiplier !== null &&
    props.userRateMultiplier !== undefined &&
    props.rateMultiplier !== undefined &&
    props.userRateMultiplier !== props.rateMultiplier
  )
})

const appStore = useAppStore()

const hasPeakRate = computed(() => {
  return Boolean(props.peakRateEnabled && props.peakStart && props.peakEnd)
})

const peakRateText = computed(() => {
  return formatPeakRateWindow(
    {
      peak_rate_enabled: props.peakRateEnabled,
      peak_start: props.peakStart,
      peak_end: props.peakEnd,
      peak_rate_multiplier: props.peakRateMultiplier
    },
    serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset)
  )
})

const peakRateTitle = computed(() => {
  return t('common.peakRateTooltip', { window: peakRateText.value })
})

const ratePillClass = computed(() => {
  if (props.wrap) return groupBadgeClass(props.modelHub ? undefined : props.platform, props.subscriptionType === 'subscription')
  // Keep the original palette in the non-wrapping administrative lists.
  return ['anthropic', 'openai', 'gemini'].includes(props.platform)
    ? groupBadgeClass(props.platform)
    : 'bg-violet-50 text-violet-700 dark:bg-violet-900/20 dark:text-violet-400'
})
</script>

<style scoped>
/* Bold the group name inside GroupBadge when used in dropdown option */
.groupOptionItemBadge :deep(span.truncate) {
  font-weight: 600;
}
</style>
