<template>
  <div :class="embedded ? 'h-full min-w-0' : 'card flex min-w-0 flex-col p-4'">
    <h3 v-if="!embedded" class="mb-4 flex min-h-[43px] items-center border-b border-gray-100 pb-3 text-sm font-semibold text-gray-900 dark:border-dark-700 dark:text-white">
      {{ t('admin.dashboard.tokenUsageTrend') }}
    </h3>
    <div v-if="loading" class="flex min-h-[12.5rem] flex-1 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div v-else-if="trendData.length > 0 && chartData" :class="embedded ? 'relative h-full' : 'relative min-h-[12.5rem] flex-1'">
      <!-- Let the panel shrink when a neighboring distribution switches from stacked to horizontal. -->
      <Line
        class="absolute inset-0"
        :data="chartData"
        :options="lineOptions"
        dataset-id-key="id"
        :aria-label="series?.label ?? t('admin.dashboard.tokenUsageTrend')"
      />
    </div>
    <div
      v-else
      class="flex min-h-[12.5rem] flex-1 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
    >
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, unref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS,
  type ChartOptions,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Title,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatDashboardSpend } from '@/features/sources/console/dashboard/spending'
import { tokenParts } from '@/features/sources/console/dashboard/tokens'
import { cacheHitPercent } from '@/features/sources/usage/cacheHitRate'
import type { TrendDataPoint } from '@/types'
import { useChartTheme } from '@/utils/chartTheme'
import { formatCost, useChartNumbers } from './chartFormat'

ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Title,
  Tooltip,
  Legend,
  Filler
)

const { t, locale } = useI18n()

const props = defineProps<{
  trendData: TrendDataPoint[]
  loading?: boolean
  embedded?: boolean
  series?: { key: 'total_tokens' | 'requests' | 'actual_cost'; label: string; color: string }
}>()

const theme = useChartTheme()
const { formatTokens, formatNumber } = useChartNumbers(locale)

// Keep the original labels if a locale bundle has not loaded yet.
const fallbackLabels = {
  input_tokens: 'Input',
  output_tokens: 'Output',
  cache_creation_tokens: 'Cache Creation',
  cache_read_tokens: 'Cache Read'
}
function chartLabel(key: string, fallback: string) {
  const translated = t(key)
  return translated === key ? fallback : translated
}

const chartData = computed(() => {
  if (!props.trendData?.length) return null

  const labels = props.trendData.map(d => d.date)
  const series = props.series
  const areas = series ? [series] : tokenParts.map(({ key, color, label }) => ({
    key, color, label: chartLabel(label, fallbackLabels[key])
  }))
  const datasets = areas.map(({ key, label, color }) => ({
    id: key,
    label,
    data: props.trendData.map(d => d[key]),
    borderColor: color,
    backgroundColor: `${color}20`,
    fill: true,
    tension: 0.3
  }))
  if (series) return { labels, datasets }

  return {
    labels,
    datasets: [
      ...datasets,
      {
        id: 'cache_hit_rate',
        label: chartLabel('usage.cacheHitRate', 'Cache Hit Rate'),
        data: props.trendData.map(d => cacheHitPercent(d) ?? (props.embedded ? null : 0)),
        borderColor: '#8b5cf6',
        backgroundColor: '#8b5cf620',
        borderDash: [5, 5],
        fill: false,
        tension: 0.3,
        yAxisID: 'yPercent'
      }
    ]
  }
})

const lineOptions = computed<ChartOptions<'line'>>(() => ({
  locale: unref(locale),
  animation: theme.value.animation,
  responsive: true,
  maintainAspectRatio: false,
  interaction: {
    intersect: false,
    mode: 'index'
  },
  plugins: {
    legend: {
      display: !props.series,
      position: 'top',
      labels: {
        color: theme.value.text,
        usePointStyle: true,
        pointStyle: 'circle',
        padding: 15,
        font: {
          size: 11
        }
      }
    },
    tooltip: {
      ...theme.value.tooltip,
      callbacks: {
        label: (context) => {
          if (typeof context.raw !== 'number') return ''
          if (props.series?.key === 'actual_cost') return `${context.dataset.label}: ${formatDashboardSpend(context.raw)}`
          if (props.series?.key === 'requests') return `${context.dataset.label}: ${formatNumber(context.raw)}`
          if (context.dataset.yAxisID === 'yPercent') {
            return `${context.dataset.label}: ${context.raw.toFixed(1)}%`
          }
          return `${context.dataset.label}: ${formatTokens(context.raw)}`
        },
        footer: (tooltipItems) => {
          const dataIndex = tooltipItems[0]?.dataIndex
          if (dataIndex !== undefined && props.trendData[dataIndex]) {
            const data = props.trendData[dataIndex]
            if (props.series?.key === 'total_tokens') return `${t('dashboard.requests')}: ${formatNumber(data.requests)}`
            if (props.series?.key === 'requests') return `${t('usage.totalTokens')}: ${formatTokens(data.total_tokens)}`
            if (props.series?.key === 'actual_cost') return `${t('dashboard.standard')}: ${formatDashboardSpend(data.cost)}`
            const actual = `${chartLabel('dashboard.actual', 'Actual')}: $${formatCost(data.actual_cost)}`
            const standard = `${chartLabel('dashboard.standard', 'Standard')}: $${formatCost(data.cost)}`
            return `${actual} | ${standard}`
          }
          return ''
        }
      }
    }
  },
  scales: {
    x: {
      border: { color: theme.value.grid },
      grid: { color: theme.value.grid },
      ticks: {
        color: theme.value.text,
        font: {
          size: 10
        },
        ...(props.embedded ? {} : { maxTicksLimit: 7, maxRotation: 25 })
      }
    },
    y: {
      border: { color: theme.value.grid },
      grid: { color: theme.value.grid },
      ticks: {
        precision: props.series?.key === 'requests' ? 0 : props.series?.key === 'actual_cost' ? 2 : undefined,
        color: theme.value.text,
        font: {
          size: 10
        },
        callback: (value: string | number) => props.series?.key === 'actual_cost'
          ? formatDashboardSpend(Number(value))
          : formatTokens(Number(value))
      }
    },
    yPercent: {
      display: !props.series,
      position: 'right',
      min: 0,
      max: 100,
      border: { color: theme.value.grid },
      grid: { color: theme.value.grid, drawOnChartArea: false },
      ticks: {
        color: theme.value.isDark ? '#c4b5fd' : '#6d28d9',
        font: {
          size: 10
        },
        callback: (value: string | number) => `${value}%`
      }
    }
  }
}))
</script>
