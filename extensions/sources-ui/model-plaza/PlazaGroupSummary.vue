<template>
  <div
    v-if="group"
    data-plaza-group-summary
    class="rounded-xl bg-gray-50 px-4 py-3 text-xs text-gray-600 dark:bg-dark-800/70 dark:text-dark-300"
  >
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <span class="min-w-0 break-words font-semibold text-gray-900 dark:text-white">{{ group.name }}</span>
      <span class="rounded-full bg-emerald-500/10 px-2 py-0.5 font-mono font-semibold text-emerald-700 dark:text-emerald-300">
        ×{{ effectiveRate(group) }}
      </span>
      <span v-if="savedPercent" class="text-emerald-600 dark:text-emerald-400">
        {{ t('modelPlaza.toolbar.saved', { percent: savedPercent }) }}
      </span>
      <span v-if="group.user_rate_multiplier != null && group.user_rate_multiplier !== group.rate_multiplier" class="text-amber-600 dark:text-amber-400">
        {{ t('modelPlaza.toolbar.personalRate', { rate: group.rate_multiplier }) }}
      </span>
      <span v-if="group.subscription_type === 'subscription'" class="rounded-md bg-violet-50 px-1.5 py-0.5 font-medium text-violet-600 dark:bg-violet-900/20 dark:text-violet-400">
        {{ t('modelPlaza.badges.subscription') }}
      </span>
      <span v-if="group.is_exclusive" class="rounded-md bg-purple-50 px-1.5 py-0.5 font-medium text-purple-600 dark:bg-purple-900/20 dark:text-purple-400">
        {{ t('modelPlaza.badges.exclusive') }}
      </span>
      <span v-if="peakWindow" class="text-amber-600 dark:text-amber-400">
        {{ t('modelPlaza.detail.peakNote', { window: peakWindow, multiplier: group.peak_rate_multiplier }) }}
      </span>
      <span v-if="group.image_rate_independent">
        {{ t('modelPlaza.toolbar.imageRate', { rate: group.image_rate_multiplier }) }}
      </span>
      <span v-if="group.video_rate_independent">
        {{ t('modelPlaza.toolbar.videoRate', { rate: group.video_rate_multiplier }) }}
      </span>
      <span v-if="group.long_context_pricing_enabled === false" class="text-gray-500 dark:text-dark-400">
        {{ t('modelPlaza.detail.longContextDisabledNote') }}
      </span>
    </div>
    <p v-if="group.description" class="mt-1.5 break-words text-gray-500 dark:text-dark-400">{{ group.description }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { formatPeakRateWindow, serverTimezoneLabel } from './peak-rate'
import { effectiveRate } from './plazaDisplay'
import { translatePlazaTable, type PlazaTranslate } from './tableMessages'
import type { ModelPlazaGroup } from './types'

const props = defineProps<{
  group: ModelPlazaGroup | null
  serverUtcOffset?: string | null
  translate?: PlazaTranslate
}>()

const savedPercent = computed(() => {
  if (!props.group) return ''
  const rate = effectiveRate(props.group)
  if (!(rate > 0) || rate >= 1) return ''
  return String(Math.round((1 - rate) * 1000) / 10)
})

const peakWindow = computed(() => formatPeakRateWindow(props.group, serverTimezoneLabel(props.serverUtcOffset)))

function t(key: string, values?: Record<string, string | number>): string {
  return (props.translate ?? translatePlazaTable)(key, values)
}
</script>
