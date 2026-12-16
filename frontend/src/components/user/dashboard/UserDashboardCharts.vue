<template>
  <section class="card" :aria-busy="loading" :aria-label="t('dashboard.usageTrend')">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-4 py-3 dark:border-dark-700">
      <div class="tabs dashboard-segments metric-switch" role="group" :aria-label="t('dashboard.metric')">
        <button
          v-for="(label, key) in metrics"
          :key="key"
          type="button"
          class="tab"
          :class="{ 'tab-active': metric === key }"
          :aria-pressed="metric === key"
          @click="metric = key"
        >{{ t(label) }}</button>
      </div>
      <div class="flex min-w-0 flex-wrap items-center gap-2" role="group" :aria-label="t('dashboard.timeRange')">
        <DateRangePicker :start-date="startDate" :end-date="endDate" @change="applyRange" />
        <div class="flex items-center gap-2">
          <div class="tabs dashboard-segments" role="group" :aria-label="t('dashboard.granularity')">
            <button v-for="unit in (['day', 'hour'] as const)" :key="unit" type="button"
              class="tab" :class="{ 'tab-active': granularity === unit }"
              :aria-pressed="granularity === unit" @click="granularity = unit">
              {{ t(`dashboard.${unit}`) }}
            </button>
          </div>
          <button
            type="button"
            class="btn btn-secondary size-[var(--su-control-height)] p-0"
            :disabled="refreshing"
            :aria-busy="refreshing"
            :title="t('common.refresh')"
            :aria-label="t('common.refresh')"
            @click="$emit('refresh')"
          >
            <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': refreshing && !!snapshot }" aria-hidden="true" />
          </button>
        </div>
      </div>
    </div>

    <span v-if="loading && !snapshot" class="sr-only" role="status">{{ t('common.loading') }}</span>
    <p v-if="invalidRange" class="px-4 pt-3 text-sm text-red-700 dark:text-red-300" role="alert">{{ t('dashboard.invalidRange') }}</p>
    <div class="relative">
      <DashboardLoadError
        v-if="failed"
        class="absolute inset-x-4 z-10"
        :class="snapshot ? 'top-0 -translate-y-1/2' : 'top-4'"
        :compact="!!snapshot"
        :message="t('dashboard.chartsFailed')"
        :retained="!!snapshot"
        @retry="$emit('retry')"
      />
      <div class="grid lg:grid-cols-[minmax(0,1.75fr)_minmax(17rem,1fr)]" :class="{ invisible: failed && !snapshot }">
        <div class="trend-panel min-w-0 p-4 sm:p-5">
          <div class="trend-heading mb-4 flex min-h-7 items-center justify-between gap-x-3">
            <h2 class="shrink-0 text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.usageTrend') }}</h2>
            <div v-if="trend.length" class="flex min-w-0 flex-1 items-baseline gap-2 text-right text-xs text-gray-500 dark:text-dark-400">
              <span class="flex-1 truncate">{{ metricLabel }}</span>
              <strong class="min-w-[3.25rem] shrink-0 text-lg font-semibold tabular-nums text-gray-900 dark:text-white" :title="formatValue(total, true)">{{ formatValue(total) }}</strong>
            </div>
          </div>
          <div v-if="trend.length" class="h-56">
            <TokenUsageTrend :key="metric" embedded :trend-data="trend" :series="series" />
          </div>
          <div v-else-if="!snapshot" class="trend-placeholder console-placeholder h-56" aria-hidden="true" />
          <div v-else class="placeholder">{{ t('dashboard.noDataAvailable') }}</div>
        </div>
        <div class="min-w-0 border-t border-gray-100 p-4 dark:border-dark-700 sm:p-5 lg:border-l lg:border-t-0">
          <div class="mb-4 flex min-h-7 items-center gap-x-2">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.modelRanking') }}</h2>
            <span class="flex-1 truncate text-right text-xs text-gray-500 dark:text-dark-400">{{ metricLabel }} / {{ t('dashboard.share') }}</span>
          </div>
          <ol v-if="ranking.length" :key="valueKey" class="h-56 space-y-3 overflow-y-auto pr-1" :aria-label="t('dashboard.modelRanking')" :tabindex="ranking.length > 5 ? 0 : undefined">
            <li v-for="(row, index) in ranking" :key="row.model" class="flex gap-2 text-[13px] tabular-nums">
              <span class="min-w-4 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ index + 1 }}</span>
              <div class="min-w-0 flex-1">
                <div class="flex items-baseline justify-between gap-2 leading-5">
                  <span class="truncate font-medium text-gray-900 dark:text-white" :title="row.model">{{ row.model }}</span>
                  <span class="shrink-0" :title="rankingHint(row)">
                    {{ formatValue(row.value) }}
                    <span class="ml-1 inline-block min-w-12 text-right text-xs text-gray-500 dark:text-dark-400">{{ row.share.toFixed(1) }}%</span>
                  </span>
                </div>
                <div class="mt-2 h-1 rounded-full bg-gray-100 dark:bg-dark-700" aria-hidden="true">
                  <div v-if="metric === 'details' && row.value" class="flex h-full overflow-hidden rounded-full" :style="{ width: `${row.share}%` }">
                    <span v-for="part in tokenParts" :key="part.key" :style="{ flex: row[part.key] ?? 0, backgroundColor: part.color }" />
                  </div>
                  <div v-else class="h-full rounded-full bg-primary-600 dark:bg-primary-400" :style="{ width: `${row.share}%` }" />
                </div>
              </div>
            </li>
          </ol>
          <div v-else-if="!snapshot" class="rank-placeholder console-placeholder h-56 space-y-3 pr-1" aria-hidden="true">
            <div v-for="i in 5" :key="i" class="ml-6 pt-1.5">
              <div class="flex h-2.5 justify-between"><span class="w-2/5" /><span class="w-1/5" /></div>
              <span class="mt-3 block h-1" />
            </div>
          </div>
          <div v-else class="placeholder">{{ t('dashboard.noDataAvailable') }}</div>
        </div>
      </div>
    </div>
    <slot name="activity" :metric="valueKey" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import type { UsageDashboardSnapshotV2Response } from '@/api/usage'
import type { ModelStat } from '@/types'
import { formatDashboardSpend } from '@/features/sources/console/dashboard/spending'
import { tokenBreakdown, tokenParts } from '@/features/sources/console/dashboard/tokens'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Icon from '@/components/icons/Icon.vue'
import DashboardLoadError from '@/features/sources/console/dashboard/DashboardLoadError.vue'
import { resolvePalette, useAppearance } from '@/features/sources/useAppearance'
import { formatCompactNumber, formatNumberLocaleString } from '@/utils/format'

const props = defineProps<{
  snapshot?: UsageDashboardSnapshotV2Response
  loading: boolean
  failed: boolean
  refreshing: boolean
}>()
const startDate = defineModel<string>('startDate', { required: true })
const endDate = defineModel<string>('endDate', { required: true })
const granularity = defineModel<'day' | 'hour'>('granularity', { required: true })
defineEmits<{ refresh: []; retry: [] }>()
const { t } = useI18n()
const { color, isDark } = useAppearance()
const invalidRange = ref(false)

// The list and snapshot endpoints have different defaults for missing bounds.
function applyRange(range: { startDate: string; endDate: string }) {
  invalidRange.value = !range.startDate || !range.endDate || range.startDate > range.endDate
  if (invalidRange.value) return
  startDate.value = range.startDate
  endDate.value = range.endDate
}

const metrics = { total_tokens: 'dashboard.totalUsage', details: 'dashboard.tokenDetails', requests: 'dashboard.requests', actual_cost: 'dashboard.spending' }
const metric = ref<keyof typeof metrics>('total_tokens')
const trend = computed(() => props.snapshot?.trend ?? [])
const valueKey = computed(() => metric.value === 'details' ? 'total_tokens' : metric.value)
const metricLabels = { total_tokens: 'usage.totalTokens', requests: 'dashboard.requests', actual_cost: 'dashboard.actualCharge' }
const metricLabel = computed(() => t(metricLabels[valueKey.value]))
const series = computed(() => metric.value === 'details' ? undefined : {
  key: valueKey.value,
  label: metricLabel.value,
  color: resolvePalette(color.value).colors[isDark.value ? 400 : 600],
})
const total = computed(() => trend.value.reduce((sum, point) => sum + (point[valueKey.value] ?? 0), 0))
const ranking = computed(() => {
  const models = props.snapshot?.models ?? []
  const key = valueKey.value
  const sum = models.reduce((acc, model) => acc + (model[key] ?? 0), 0)
  return models.map(model => {
    const value = model[key] ?? 0
    return { ...model, value, share: sum > 0 ? value / sum * 100 : 0 }
  }).sort((a, b) => b.value - a.value || a.model.localeCompare(b.model))
})

function rankingHint(row: ModelStat) {
  if (metric.value === 'actual_cost') return `${t('dashboard.standard')} ${formatDashboardSpend(row.cost)}`
  if (metric.value === 'details') return tokenBreakdown(row, t)
  return formatNumberLocaleString(row[valueKey.value] ?? 0)
}

function formatValue(value: number, exact = false) {
  if (metric.value === 'actual_cost') return formatDashboardSpend(value)
  return exact ? formatNumberLocaleString(value) : formatCompactNumber(value)
}
</script>

<style scoped>
.dashboard-segments {
  max-width: 100%;
  min-height: var(--su-control-height);
  border-radius: var(--su-panel-radius);
  background: var(--console-soft);
}
.dashboard-segments .tab {
  padding: .25rem .625rem;
  font-size: .8125rem;
  border-radius: var(--su-control-radius);
  transition: color var(--su-transition), background-color var(--su-transition);
}
.trend-panel { container-type: inline-size; }
.trend-placeholder {
  background: repeating-linear-gradient(to bottom, var(--console-line) 0 1px, transparent 1px 32px);
  background-clip: content-box;
  padding: 8px 1.75rem 1rem 3rem;
  opacity: .7;
}
.rank-placeholder span { border-radius: 2px; background: var(--console-soft); }
@media (max-width: 26rem) {
  .dashboard-segments .tab { padding-inline: .375rem; }
}
@media (max-width: 24rem) {
  .metric-switch { display: grid; width: 100%; grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .metric-switch .tab { min-height: var(--su-control-height); }
}
@media (prefers-reduced-motion: reduce) {
  .dashboard-segments .tab { transition: none; }
}

@container (max-width: 19rem) {
  .trend-heading { column-gap: .25rem; }
  .trend-heading strong { font-size: 1rem; }
}
.placeholder { @apply flex h-56 items-center justify-center text-sm text-gray-500 dark:text-dark-400; }
</style>
