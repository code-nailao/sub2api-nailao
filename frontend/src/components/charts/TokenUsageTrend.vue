<template>
  <div :class="embedded ? 'h-full min-w-0' : 'card flex min-w-0 flex-col p-4'">
    <h3 v-if="!embedded" class="mb-4 flex min-h-[43px] items-center border-b border-gray-100 pb-3 text-sm font-semibold text-gray-900 dark:border-dark-700 dark:text-white">
      {{ t('admin.dashboard.tokenUsageTrend') }}
    </h3>
    <div v-if="loading" class="flex min-h-[12.5rem] flex-1 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div v-else-if="trendData.length > 0 && chartData" :class="embedded ? 'relative h-full' : 'relative min-h-[12.5rem] flex-1'">
      <Line :data="chartData" :options="lineOptions" :aria-label="series?.label ?? t('admin.dashboard.tokenUsageTrend')" />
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
import { computed } from 'vue'
import { usePreferredReducedMotion } from '@vueuse/core'
import { formatDashboardSpend } from '@/features/sources/console/dashboard/spending'
import { useAppearance } from '@/features/sources/useAppearance'
import { cacheHitPercent } from '@/features/sources/usage/cacheHitRate'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS,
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
import type { TrendDataPoint } from '@/types'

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

const { t } = useI18n()

const props = defineProps<{
  trendData: TrendDataPoint[]
  loading?: boolean
  embedded?: boolean
  series?: { key: 'total_tokens' | 'requests' | 'actual_cost'; label: string; color: string }
}>()

const { isDark: isDarkMode, color } = useAppearance()
const reducedMotion = usePreferredReducedMotion()

const chartColors = computed(() => ({
  text: color.value === 'ink' ? (isDarkMode.value ? '#ccc' : '#555') : isDarkMode.value ? '#c5ccd6' : '#404957',
  grid: color.value === 'ink' ? (isDarkMode.value ? '#292929' : '#ebebeb') : isDarkMode.value ? '#282d35' : '#e1e5eb',
  input: '#3b82f6',
  output: '#10b981',
  cacheCreation: '#f59e0b',
  cacheRead: '#06b6d4',
  cacheHitRate: '#8b5cf6'
}))

const chartData = computed(() => {
  if (!props.trendData?.length) return null

  const labels = props.trendData.map((d) => d.date)
  const series = props.series
  if (series) {
    return {
      labels,
      datasets: [{
        label: series.label,
        data: props.trendData.map(d => d[series.key]),
        borderColor: series.color,
        backgroundColor: `${series.color}20`,
        fill: true,
        tension: 0.3
      }]
    }
  }
  return {
    labels,
    datasets: [
      {
        label: 'Input',
        data: props.trendData.map((d) => d.input_tokens),
        borderColor: chartColors.value.input,
        backgroundColor: `${chartColors.value.input}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Output',
        data: props.trendData.map((d) => d.output_tokens),
        borderColor: chartColors.value.output,
        backgroundColor: `${chartColors.value.output}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Cache Creation',
        data: props.trendData.map((d) => d.cache_creation_tokens),
        borderColor: chartColors.value.cacheCreation,
        backgroundColor: `${chartColors.value.cacheCreation}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Cache Read',
        data: props.trendData.map((d) => d.cache_read_tokens),
        borderColor: chartColors.value.cacheRead,
        backgroundColor: `${chartColors.value.cacheRead}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Cache Hit Rate',
        data: props.trendData.map(d => cacheHitPercent(d) ?? (props.embedded ? null : 0)),
        borderColor: chartColors.value.cacheHitRate,
        backgroundColor: `${chartColors.value.cacheHitRate}20`,
        borderDash: [5, 5],
        fill: false,
        tension: 0.3,
        yAxisID: 'yPercent'
      }
    ]
  }
})

const lineOptions = computed(() => ({
  // Draw the dashboard at its final coordinates. Keeping animation enabled for
  // active elements preserves the native hover and tooltip transitions.
  ...(reducedMotion.value === 'reduce' ? { animation: false as const } : props.embedded ? { animation: { duration: 0 } } : {}),
  responsive: true,
  maintainAspectRatio: false,
  interaction: {
    intersect: false,
    mode: 'index' as const
  },
  plugins: {
    legend: {
      display: !props.series,
      position: 'top' as const,
      labels: {
        color: chartColors.value.text,
        usePointStyle: true,
        pointStyle: 'circle',
        padding: 15,
        font: {
          size: 11
        }
      }
    },
    tooltip: {
      callbacks: {
        label: (context: any) => {
          if (context.raw == null) return ''
          if (props.series?.key === 'actual_cost') return `${context.dataset.label}: ${formatDashboardSpend(context.raw)}`
          if (props.series?.key === 'requests') return `${context.dataset.label}: ${context.raw.toLocaleString()}`
          if (context.dataset.yAxisID === 'yPercent') {
            return `${context.dataset.label}: ${context.raw.toFixed(1)}%`
          }
          return `${context.dataset.label}: ${formatTokens(context.raw)}`
        },
        footer: (tooltipItems: any) => {
          const dataIndex = tooltipItems[0]?.dataIndex
          if (dataIndex !== undefined && props.trendData[dataIndex]) {
            const data = props.trendData[dataIndex]
            if (props.series?.key === 'total_tokens') return `${t('dashboard.requests')}: ${data.requests.toLocaleString()}`
            if (props.series?.key === 'requests') return `${t('usage.totalTokens')}: ${formatTokens(data.total_tokens)}`
            if (props.series?.key === 'actual_cost') return `${t('dashboard.standard')}: ${formatDashboardSpend(data.cost)}`
            return `Actual: $${formatCost(data.actual_cost)} | Standard: $${formatCost(data.cost)}`
          }
          return ''
        }
      }
    }
  },
  scales: {
    x: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: {
          size: 10
        },
        ...(props.embedded ? {} : { maxTicksLimit: 7, maxRotation: 25 })
      }
    },
    y: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        precision: props.series?.key === 'requests' ? 0 : props.series?.key === 'actual_cost' ? 2 : undefined,
        color: chartColors.value.text,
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
      position: 'right' as const,
      min: 0,
      max: 100,
      grid: {
        drawOnChartArea: false
      },
      ticks: {
        color: chartColors.value.cacheHitRate,
        font: {
          size: 10
        },
        callback: (value: string | number) => `${value}%`
      }
    }
  }
}))

const formatTokens = (value: number): string => {
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const formatCost = (value: number): string => {
  if (value >= 1000) {
    return (value / 1000).toFixed(2) + 'K'
  } else if (value >= 1) {
    return value.toFixed(2)
  } else if (value >= 0.01) {
    return value.toFixed(3)
  }
  return value.toFixed(4)
}
</script>
