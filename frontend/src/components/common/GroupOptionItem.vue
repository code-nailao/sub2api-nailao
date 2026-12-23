<template>
  <div class="flex min-w-0 flex-1 items-start justify-between gap-3" :class="{ 'compact-option': compact }">
    <!-- Left: name + description -->
    <div
      class="flex min-w-0 flex-1 flex-col items-start"
      :title="description || undefined"
    >
      <!-- Row 1: platform badge (name bold) -->
      <GroupBadge
        :name="name"
        :platform="platform"
        :subscription-type="subscriptionType"
        :show-rate="false"
        :truncate="!compact"
        class="groupOptionItemBadge"
        :class="compact && 'max-w-full items-start! text-left'"
        :title="compact ? name : undefined"
      />
      <!-- Row 2: description with top spacing -->
      <span
        v-if="description"
        :class="compact && 'option-description'"
        class="mt-1.5 w-full whitespace-pre-line [overflow-wrap:anywhere] text-left text-xs leading-relaxed text-gray-500 dark:text-gray-400 line-clamp-3"
      >
        {{ description }}
      </span>
    </div>

    <!-- Right: rate pill + checkmark (vertically centered to first row) -->
    <div class="flex items-center gap-2" :class="compact ? 'min-w-0 max-w-[48%] shrink-0' : 'shrink-0 pt-0.5'">
      <div class="flex flex-col items-end gap-1" :class="compact ? 'min-w-0' : 'shrink-0'">
        <!-- Rate pill (platform color) -->
        <span
          v-if="rateMultiplier !== undefined"
          :class="compact
            ? 'inline-flex max-w-full flex-wrap items-center justify-end text-right text-[13px] font-medium leading-5 text-highlighted tabular-nums [overflow-wrap:anywhere]'
            : ['inline-flex items-center whitespace-nowrap rounded-full px-3 py-1 text-xs font-semibold', ratePillClass]"
        >
          <template v-if="hasCustomRate">
            <span class="mr-1 line-through opacity-50">{{ rateMultiplier }}{{ compact ? '×' : 'x' }}</span>
            <span class="font-bold">{{ userRateMultiplier }}{{ compact ? '×' : 'x' }}</span>
          </template>
          <template v-else-if="compact">
            <span class="sr-only">{{ t('admin.groups.rateLabel') }} </span>{{ rateMultiplier }}×
          </template>
          <template v-else>
            {{ rateMultiplier }}x {{ t('admin.groups.rateLabel') }}
          </template>
        </span>
        <slot name="signal" />
        <span
          v-if="hasPeakRate"
          :class="compact
            ? 'max-w-full rounded-md px-1.5 text-right [overflow-wrap:anywhere]'
            : 'whitespace-nowrap rounded-full px-3'"
          class="inline-flex items-center bg-amber-50 py-1 text-xs font-semibold text-amber-700 dark:bg-amber-900/20 dark:text-amber-300"
          :title="peakRateTitle"
        >
          {{ peakRateText }}
        </span>
      </div>
      <!-- Checkmark -->
      <svg
        v-if="showCheckmark && selected"
        class="h-4 w-4 shrink-0 text-primary-600 dark:text-primary-400"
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
import type { SubscriptionType, GroupPlatform } from '@/types'
import { useAppStore } from '@/stores/app'
import { formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'

const { t } = useI18n()

interface Props {
  name: string
  platform: GroupPlatform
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
  compact?: boolean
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

// Rate pill color matches platform badge color
const ratePillClass = computed(() => {
  switch (props.platform) {
    case 'anthropic':
      return 'bg-amber-50 text-amber-700 dark:bg-amber-900/20 dark:text-amber-400'
    case 'openai':
      return 'bg-green-50 text-green-700 dark:bg-green-900/20 dark:text-green-400'
    case 'gemini':
      return 'bg-sky-50 text-sky-700 dark:bg-sky-900/20 dark:text-sky-400'
    default: // antigravity and others
      return 'bg-violet-50 text-violet-700 dark:bg-violet-900/20 dark:text-violet-400'
  }
})
</script>

<style scoped>
/* Bold the group name inside GroupBadge when used in dropdown option */
.groupOptionItemBadge :deep(span.truncate) {
  font-weight: 600;
}

/* In the key picker the brand belongs to the icon. The current rate and
   occasional status each get their own line, never two competing numbers. */
.compact-option .groupOptionItemBadge {
  background: transparent;
  padding: 0;
  gap: 0.5rem;
  line-height: 1.25rem;
}
.compact-option .groupOptionItemBadge :deep(span) {
  color: var(--ui-text-highlighted);
  font-size: 0.875rem;
  font-weight: 500;
}
.compact-option .groupOptionItemBadge :deep(svg) {
  margin-top: 0.125rem;
  flex: none;
  width: 1rem;
  height: 1rem;
}
.compact-option .option-description {
  margin-top: 0.25rem;
  padding-inline-start: 1.5rem;
}
</style>
