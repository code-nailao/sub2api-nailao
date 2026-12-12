<template>
  <section class="card" :aria-busy="loading" :aria-label="t('dashboard.usageTrend')">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-4 py-3 dark:border-dark-700">
      <div class="dashboard-segments" role="group" :aria-label="t('dashboard.metric')">
        <button
          v-for="(label, key) in metrics"
          :key="key"
          type="button"
          :aria-pressed="metric === key"
          @click="metric = key"
        >{{ t(label) }}</button>
      </div>
      <div class="flex flex-wrap items-center gap-2" role="group" :aria-label="t('dashboard.timeRange')">
        <DateRangePicker :start-date="startDate" :end-date="endDate" @change="applyRange" />
        <div class="flex items-center gap-2">
          <div class="dashboard-segments" role="group" :aria-label="t('dashboard.granularity')">
            <button v-for="unit in (['day', 'hour'] as const)" :key="unit" type="button" :aria-pressed="granularity === unit" @click="granularity = unit">
              {{ t(`dashboard.${unit}`) }}
            </button>
          </div>
          <button
            type="button"
            class="btn btn-secondary h-9 w-9 !p-0"
            :disabled="refreshing"
            :title="t('common.refresh')"
            :aria-label="t('common.refresh')"
            @click="$emit('refresh')"
          >
            <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': refreshing }" aria-hidden="true" />
          </button>
        </div>
      </div>
    </div>

    <p v-if="invalidRange" class="px-4 pt-3 text-sm text-red-700 dark:text-red-300" role="alert">{{ t('dashboard.invalidRange') }}</p>
    <DashboardLoadError
      v-if="failed"
      class="m-4"
      :message="t('dashboard.chartsFailed')"
      :retained="!!snapshot"
      @retry="$emit('retry')"
    />
    <div v-if="snapshot || !failed" class="grid lg:grid-cols-[minmax(0,1.75fr)_minmax(17rem,1fr)]">
      <div class="min-w-0 p-4 sm:p-5">
        <div class="mb-4 flex min-h-7 flex-wrap items-center justify-between gap-x-3">
          <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.usageTrend') }}</h2>
          <div v-if="trend.length" class="flex items-baseline gap-2 text-xs text-gray-500 dark:text-dark-400">
            {{ metricLabel }}
            <strong class="text-lg font-semibold tabular-nums text-gray-900 dark:text-white">{{ formatValue(total) }}</strong>
          </div>
        </div>
        <div class="relative h-56">
          <Line v-if="trend.length" :data="chartData" :options="options" :aria-label="`${t('dashboard.usageTrend')} · ${metricLabel}`" />
          <div v-else class="placeholder">
            <LoadingSpinner v-if="loading && !snapshot" size="md" />
            <span v-else-if="snapshot">{{ t('dashboard.noDataAvailable') }}</span>
          </div>
        </div>
      </div>
      <div class="min-w-0 border-t border-gray-100 p-4 dark:border-dark-700 sm:p-5 lg:border-l lg:border-t-0">
        <div class="mb-4 flex min-h-7 flex-wrap items-center justify-between gap-x-3">
          <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.modelRanking') }}</h2>
          <span class="text-xs text-gray-500 dark:text-dark-400">{{ metricLabel }} / {{ t('dashboard.share') }}</span>
        </div>
        <ol v-if="ranking.length" class="max-h-56 space-y-3 overflow-y-auto pr-1 lg:h-56" :aria-label="t('dashboard.modelRanking')" :tabindex="ranking.length > 5 ? 0 : undefined">
          <li v-for="(row, index) in ranking" :key="row.model" class="flex gap-2 text-[13px] tabular-nums">
            <span class="min-w-4 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ index + 1 }}</span>
            <div class="min-w-0 flex-1">
              <div class="flex items-baseline justify-between gap-2 leading-5">
                <span class="truncate font-medium text-gray-900 dark:text-white" :title="row.model">{{ row.model }}</span>
                <span class="shrink-0" :title="metric === 'actual_cost' ? `${t('dashboard.standard')} $${formatCostFixed(row.cost)}` : formatValue(row.value, true)">
                  {{ formatValue(row.value) }}
                  <span class="ml-1 inline-block min-w-12 text-right text-xs text-gray-500 dark:text-dark-400">{{ row.share.toFixed(1) }}%</span>
                </span>
              </div>
              <div class="mt-2 h-1 rounded-full bg-gray-100 dark:bg-dark-700" aria-hidden="true">
                <div class="h-full rounded-full bg-primary-600 dark:bg-primary-400" :style="{ width: `${row.share}%` }" />
              </div>
            </div>
          </li>
        </ol>
        <div v-else class="placeholder">
          <LoadingSpinner v-if="loading && !snapshot" size="md" />
          <span v-else-if="snapshot">{{ t('dashboard.noDataAvailable') }}</span>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CategoryScale, Chart, Filler, LinearScale, LineElement, PointElement, Tooltip, type ChartOptions } from 'chart.js'
import { Line } from 'vue-chartjs'
import type { UsageDashboardSnapshotV2Response } from '@/api/usage'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import DashboardLoadError from '@/features/sources/console/dashboard/DashboardLoadError.vue'
import { resolvePalette, useAppearance } from '@/features/sources/useAppearance'
import { formatCompactNumber, formatCostFixed, formatNumberLocaleString, formatTokensK } from '@/utils/format'

Chart.register(CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Filler)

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

const metrics = { actual_cost: 'dashboard.spending', requests: 'dashboard.requests', total_tokens: 'dashboard.tokens' }
const metric = ref<keyof typeof metrics>('actual_cost')
const metricLabel = computed(() => t(metric.value === 'actual_cost' ? 'dashboard.actualCharge' : metrics[metric.value]))
const trend = computed(() => props.snapshot?.trend ?? [])
const total = computed(() => trend.value.reduce((sum, point) => sum + point[metric.value], 0))
const ranking = computed(() => {
  const models = props.snapshot?.models ?? []
  const sum = models.reduce((acc, model) => acc + model[metric.value], 0)
  return models.map(model => {
    const value = model[metric.value]
    return { model: model.model, cost: model.cost, value, share: sum > 0 ? value / sum * 100 : 0 }
  }).sort((a, b) => b.value - a.value || a.model.localeCompare(b.model))
})

function formatValue(value: number, exact = false) {
  if (metric.value === 'actual_cost') return `$${formatCostFixed(value)}`
  if (metric.value === 'total_tokens' && !exact) return formatTokensK(value)
  return formatNumberLocaleString(value)
}

const chartData = computed(() => {
  const accent = resolvePalette(color.value).colors[isDark.value ? 400 : 600]
  return {
    labels: trend.value.map(point => point.date),
    datasets: [{
      label: metricLabel.value,
      data: trend.value.map(point => point[metric.value]),
      borderColor: accent,
      backgroundColor: `${accent}1a`,
      pointBackgroundColor: accent,
      borderWidth: 2,
      pointRadius: trend.value.length <= 14 ? 3 : 0,
      pointHoverRadius: 4,
      fill: true,
      cubicInterpolationMode: 'monotone' as const,
    }],
  }
})

const options = computed<ChartOptions<'line'>>(() => {
  const text = isDark.value ? '#acacaf' : '#68686b'
  const currency = metric.value === 'actual_cost'
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: false,
    interaction: { mode: 'index', intersect: false },
    plugins: {
      legend: { display: false },
      tooltip: { displayColors: false, callbacks: {
        label: context => context.parsed.y == null ? '' : `${metricLabel.value}  ${formatValue(context.parsed.y, true)}`,
      } },
    },
    scales: {
      x: {
        border: { display: false },
        grid: { display: false },
        ticks: {
          color: text, maxTicksLimit: 7, maxRotation: 0, autoSkipPadding: 12,
          callback(value) {
            const label = this.getLabelForValue(Number(value))
            return startDate.value === endDate.value && granularity.value === 'hour' ? label.slice(11) : label.slice(5)
          },
        },
      },
      y: {
        beginAtZero: true,
        border: { display: false },
        grid: { color: isDark.value ? '#ffffff18' : '#0000000f' },
        ticks: {
          color: text, maxTicksLimit: 6, precision: currency ? undefined : 0,
          callback: value => currency ? `$${value}` : formatCompactNumber(Number(value)),
        },
      },
    },
  }
})
</script>

<style scoped>
.dashboard-segments { @apply inline-flex shrink-0 rounded-lg bg-gray-100 p-1 dark:bg-dark-700/60; }
.dashboard-segments button { @apply min-h-7 shrink-0 whitespace-nowrap rounded-md px-2 text-[13px] sm:px-3 font-medium text-gray-500 hover:text-gray-900 dark:text-dark-400 dark:hover:text-white; }
.dashboard-segments button[aria-pressed="true"] { @apply bg-white text-primary-700 shadow-sm dark:bg-dark-800 dark:text-primary-400; }
.placeholder { @apply flex h-56 items-center justify-center text-sm text-gray-500 dark:text-dark-400; }
</style>
