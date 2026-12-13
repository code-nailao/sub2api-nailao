<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="relative">
        <span v-if="!stats && !overviewError" class="sr-only" role="status">{{ t('common.loading') }}</span>
        <MetricGrid class="overview-metrics" :columns="4" :rows="2" :loading="!stats" :failed="!stats && overviewError">
          <template v-if="stats">
            <MetricCell icon="key" :label="t('admin.dashboard.apiKeys')" :value="stats.total_api_keys">
              <template #detail>
                <span class="text-green-700 dark:text-green-400">{{ stats.active_api_keys }} {{ t('common.active') }}</span>
              </template>
            </MetricCell>
            <MetricCell icon="server" :label="t('admin.dashboard.accounts')" :value="stats.total_accounts">
              <template #detail>
                <div class="flex flex-wrap gap-x-2">
                  <span class="text-green-700 dark:text-green-400">{{ stats.normal_accounts }} {{ t('common.active') }}</span>
                  <span v-if="stats.error_accounts > 0" class="text-red-600 dark:text-red-400">{{ stats.error_accounts }} {{ t('common.error') }}</span>
                  <span v-if="stats.ratelimit_accounts > 0" class="text-amber-700 dark:text-amber-400">{{ stats.ratelimit_accounts }} {{ t('admin.accounts.status.rateLimited') }}</span>
                  <span v-if="stats.overload_accounts > 0" class="text-red-600 dark:text-red-400">{{ stats.overload_accounts }} {{ t('admin.accounts.status.overloaded') }}</span>
                </div>
              </template>
            </MetricCell>
            <MetricCell icon="chart" :label="t('admin.dashboard.todayRequests')" :value="stats.today_requests">
              <template #detail>{{ t('common.total') }}: {{ formatNumber(stats.total_requests) }}</template>
            </MetricCell>
            <MetricCell icon="userPlus" :label="t('admin.dashboard.users')" :value="`+${stats.today_new_users}`" tone="success">
              <template #detail>{{ t('common.total') }}: {{ formatNumber(stats.total_users) }}</template>
            </MetricCell>
            <MetricCell icon="cube" :label="t('admin.dashboard.todayTokens')" :value="formatTokens(stats.today_tokens)">
              <template #detail>
                <dl class="token-costs">
                  <dt>{{ t('admin.dashboard.actual') }}</dt>
                  <dd class="text-green-700 dark:text-green-400">${{ formatCost(stats.today_actual_cost) }}</dd>
                  <dt>{{ t('admin.dashboard.accountCost') }}</dt>
                  <dd class="text-orange-700 dark:text-orange-400">${{ formatCost(stats.today_account_cost) }}</dd>
                  <dt>{{ t('admin.dashboard.standard') }}</dt>
                  <dd>${{ formatCost(stats.today_cost) }}</dd>
                </dl>
              </template>
            </MetricCell>
            <MetricCell icon="database" :label="t('admin.dashboard.totalTokens')" :value="formatTokens(stats.total_tokens)">
              <template #detail>
                <dl class="token-costs">
                  <dt>{{ t('admin.dashboard.actual') }}</dt>
                  <dd class="text-green-700 dark:text-green-400">${{ formatCost(stats.total_actual_cost) }}</dd>
                  <dt>{{ t('admin.dashboard.accountCost') }}</dt>
                  <dd class="text-orange-700 dark:text-orange-400">${{ formatCost(stats.total_account_cost) }}</dd>
                  <dt>{{ t('admin.dashboard.standard') }}</dt>
                  <dd>${{ formatCost(stats.total_cost) }}</dd>
                </dl>
              </template>
            </MetricCell>
            <MetricCell icon="bolt" :label="t('admin.dashboard.performance')">
              {{ formatTokens(stats.rpm) }} <span class="text-xs font-normal tracking-normal text-[var(--console-muted)]">RPM</span>
              <template #detail>
                <span class="mr-1 text-sm font-semibold text-[var(--console-text)]">{{ formatTokens(stats.tpm) }}</span> TPM
              </template>
            </MetricCell>
            <MetricCell icon="clock" :label="t('admin.dashboard.avgResponse')" :value="formatDuration(stats.average_duration_ms)">
              <template #detail>{{ stats.active_users }} {{ t('admin.dashboard.activeUsers') }}</template>
            </MetricCell>
          </template>
        </MetricGrid>
        <div v-if="!stats && overviewError" class="card absolute inset-0 flex flex-col items-center justify-center gap-3 p-4" data-testid="dashboard-overview-error">
          <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('admin.dashboard.failedToLoad') }}</p>
          <button type="button" class="btn btn-secondary" @click="loadOverview">{{ t('admin.dashboard.retry') }}</button>
        </div>
      </div>

      <!-- Quick Actions -->
      <div class="card p-4" data-testid="dashboard-quick-actions">
        <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
          <h2 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.dashboard.quickActions') }}
          </h2>
          <div v-if="overviewError && stats" class="flex items-center gap-2 text-sm" data-testid="dashboard-overview-error">
            <p role="alert" class="text-red-600 dark:text-red-400">{{ t('admin.dashboard.refreshFailed') }}</p>
            <button type="button" class="underline" @click="loadOverview">{{ t('admin.dashboard.retry') }}</button>
          </div>
        </div>
        <div class="overview-actions grid grid-cols-2 gap-3">
          <button
            type="button"
            class="group flex items-center gap-3 rounded-lg bg-gray-50 p-3 text-left transition-colors hover:bg-emerald-50 dark:bg-dark-800/50 dark:hover:bg-emerald-900/20"
            @click="router.push('/admin/groups')"
          >
            <span class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-lg bg-emerald-100 text-emerald-600 dark:bg-emerald-900/30 dark:text-emerald-400">
              <Icon name="grid" size="md" :stroke-width="2" />
            </span>
            <span class="min-w-0 flex-1">
              <span class="block text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.dashboard.groupPricing') }}
              </span>
              <span class="block text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.dashboard.groupPricingDesc') }}
              </span>
            </span>
            <Icon name="chevronRight" size="sm" class="text-gray-400 group-hover:text-emerald-500" />
          </button>
          <button
            v-if="canUseBatchImage"
            type="button"
            class="group flex items-center gap-3 rounded-lg bg-gray-50 p-3 text-left transition-colors hover:bg-sky-50 dark:bg-dark-800/50 dark:hover:bg-sky-900/20"
            @click="router.push('/batch-image')"
          >
            <span class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-lg bg-sky-100 text-sky-600 dark:bg-sky-900/30 dark:text-sky-400">
              <Icon name="sparkles" size="md" :stroke-width="2" />
            </span>
            <span class="min-w-0 flex-1">
              <span class="block text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.dashboard.batchImage') }}
              </span>
              <span class="block text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.dashboard.batchImageDesc') }}
              </span>
            </span>
            <Icon name="chevronRight" size="sm" class="text-gray-400 group-hover:text-sky-500" />
          </button>
        </div>
      </div>

      <!-- Charts Section -->
      <div class="space-y-6">
        <!-- Date Range Filter -->
        <div class="card p-4">
          <div class="flex flex-wrap items-center gap-4">
            <div class="flex items-center gap-2">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300"
                >{{ t('admin.dashboard.timeRange') }}:</span
              >
              <DateRangePicker
                v-model:start-date="startDate"
                v-model:end-date="endDate"
                @change="onDateRangeChange"
              />
            </div>
            <button type="button" @click="refreshDashboard" :disabled="overviewLoading || chartsLoading" class="btn btn-secondary">
              {{ t('common.refresh') }}
            </button>
            <div class="ml-auto flex items-center gap-2">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300"
                >{{ t('admin.dashboard.granularity') }}:</span
              >
              <div class="w-28">
                <Select
                  v-model="granularity"
                  :options="granularityOptions"
                  @change="queueCharts(['trend', 'users'], true)"
                />
              </div>
            </div>
          </div>
        </div>

        <!-- Charts Grid -->
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <div class="space-y-3">
            <div v-if="distributionChart === 'models' && modelsError" class="card flex flex-wrap items-center justify-between gap-3 p-4" data-testid="dashboard-models-error">
              <p role="alert" class="text-sm text-red-600 dark:text-red-400">
                {{ t(modelStats ? 'admin.dashboard.sectionRefreshFailed' : 'admin.dashboard.sectionLoadFailed', { section: t('admin.dashboard.modelDistribution') }) }}
              </p>
              <button type="button" class="btn btn-secondary" @click="queueCharts(['models'])">
                {{ t('admin.dashboard.retry') }}
              </button>
            </div>
            <div v-if="distributionChart === 'ranking' && rankingError" class="card flex flex-wrap items-center justify-between gap-3 p-4" data-testid="dashboard-ranking-error">
              <p role="alert" class="text-sm text-red-600 dark:text-red-400">
                {{ t(rankingData ? 'admin.dashboard.sectionRefreshFailed' : 'admin.dashboard.sectionLoadFailed', { section: t('admin.dashboard.spendingRankingTitle') }) }}
              </p>
              <button type="button" class="btn btn-secondary" @click="queueCharts(['ranking'])">
                {{ t('admin.dashboard.retry') }}
              </button>
            </div>
            <ModelDistributionChart
              :model-stats="modelStats ?? []"
              :enable-ranking-view="true"
              :ranking-items="rankingData?.ranking ?? []"
              :ranking-total-actual-cost="rankingData?.total_actual_cost"
              :ranking-total-requests="rankingData?.total_requests"
              :ranking-total-tokens="rankingData?.total_tokens"
              :loading="modelsLoading && !modelStats"
              :model-error="modelsError && !modelStats"
              :ranking-loading="rankingLoading && !rankingData"
              :ranking-error="rankingError && !rankingData"
              :start-date="startDate"
              :end-date="endDate"
              @view-change="onDistributionViewChange"
              @ranking-click="goToUserUsage"
            >
              <template #freshness>
                <div class="mb-3 min-h-4 text-xs text-gray-500 dark:text-gray-400">
                  <time v-if="distributionGeneratedAt" :datetime="distributionGeneratedAt" data-testid="dashboard-distribution-generated-at">
                    {{ statisticsCalculatedAt(distributionGeneratedAt) }}
                  </time>
                </div>
              </template>
            </ModelDistributionChart>
          </div>
          <div class="space-y-3">
            <div v-if="trendError" class="card flex flex-wrap items-center justify-between gap-3 p-4" data-testid="dashboard-trend-error">
              <p role="alert" class="text-sm text-red-600 dark:text-red-400">
                {{ t(trendData ? 'admin.dashboard.sectionRefreshFailed' : 'admin.dashboard.sectionLoadFailed', { section: t('admin.dashboard.tokenUsageTrend') }) }}
              </p>
              <button type="button" class="btn btn-secondary" @click="queueCharts(['trend'])">
                {{ t('admin.dashboard.retry') }}
              </button>
            </div>
            <TokenUsageTrend v-if="!trendError || trendData" :trend-data="trendData ?? []" :loading="trendLoading && !trendData" />
          </div>
        </div>

        <!-- User Usage Trend (Full Width) -->
        <div class="card p-4">
          <div class="mb-4 flex items-center justify-between gap-3">
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.dashboard.recentUsage') }} (Top 12)</h3>
            <div class="flex gap-1" role="group" :aria-label="t('admin.dashboard.recentUsage')">
              <button v-for="metric in (['tokens', 'actual_cost'] as const)" :key="metric" type="button"
                class="rounded px-2 py-1 text-xs" :class="userTrendMetric === metric ? 'bg-blue-600 text-white' : 'text-gray-600 dark:text-gray-300'"
                :aria-pressed="userTrendMetric === metric" @click="setUserTrendMetric(metric)">
                {{ t(metric === 'tokens' ? 'admin.dashboard.tokens' : 'admin.dashboard.actualSpending') }}
              </button>
            </div>
          </div>
          <div class="mb-3 min-h-4 text-xs text-gray-500 dark:text-gray-400">
            <time v-if="usersResponse?.generated_at" :datetime="usersResponse.generated_at" data-testid="dashboard-users-generated-at">
              {{ statisticsCalculatedAt(usersResponse.generated_at) }}
            </time>
          </div>
          <div v-if="userTrendError" class="mb-4 flex flex-wrap items-center justify-between gap-3" data-testid="dashboard-users-error">
            <p role="alert" class="text-sm text-red-600 dark:text-red-400">
              {{ t(userTrend ? 'admin.dashboard.sectionRefreshFailed' : 'admin.dashboard.sectionLoadFailed', { section: t('admin.dashboard.userUsageTrend') }) }}
            </p>
            <button type="button" class="btn btn-secondary" @click="queueCharts(['users'])">
              {{ t('admin.dashboard.retry') }}
            </button>
          </div>
          <div v-if="!userTrendError || userTrend" class="h-64">
            <div v-if="userTrendLoading && !userTrend" class="flex h-full items-center justify-center">
              <LoadingSpinner size="md" />
            </div>
            <Line v-else-if="userTrendChartData" :data="userTrendChartData" :options="lineOptions" />
            <div
              v-else
              class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400"
            >
              {{ t('admin.dashboard.noDataAvailable') }}
            </div>
          </div>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, shallowRef, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { adminAPI } from '@/api/admin'
import type { UserUsageTrendPoint, UserSpendingRankingItem } from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Select from '@/components/common/Select.vue'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'
import { formatDateTimeToMinute } from '@/utils/format'

import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'

// Register Chart.js components
ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
)

const { t } = useI18n()
const router = useRouter()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()
const userTrendMetric = ref<'tokens' | 'actual_cost'>('tokens')
const rankingLimit = 12
const distributionChart = ref<'models' | 'ranking'>('models')
const statisticsCalculatedAt = (time: string) => t('admin.dashboard.statisticsCalculatedAt', { time: formatDateTimeToMinute(time) })

// Helper function to format date in local timezone
const formatLocalDate = (date: Date): string => {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLocalDate(start),
    end: formatLocalDate(end)
  }
}

// Date range
const granularity = ref<'day' | 'hour'>('hour')
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)

const overviewParams = {
  // Keep the snapshot's full statistics, including account cost, without running charts.
  include_stats: true,
  include_trend: false,
  include_model_stats: false,
  include_group_stats: false,
  include_users_trend: false
}
const dateParams = () => ({ start_date: startDate.value, end_date: endDate.value })
const trendParams = () => ({ ...dateParams(), granularity: granularity.value })

function createSection<T>(read: (signal: AbortSignal) => Promise<T>) {
  const data = shallowRef<T | null>(null)
  const loading = ref(false)
  const error = ref(false)
  let request: AbortController | undefined

  const prepare = (reset: boolean) => {
    request?.abort()
    loading.value = true
    error.value = false
    if (reset) data.value = null
  }

  const abort = (reset = false) => {
    request?.abort()
    request = undefined
    loading.value = false
    if (reset) {
      error.value = false
      data.value = null
    }
  }

  const run = async () => {
    const current = new AbortController()
    request = current
    try {
      const result = await read(current.signal)
      if (!current.signal.aborted) data.value = result
    } catch {
      if (!current.signal.aborted) error.value = true
    } finally {
      if (request === current) {
        request = undefined
        if (!current.signal.aborted) loading.value = false
      }
    }
  }

  return { data, loading, error, prepare, run, abort }
}

const overview = createSection(async signal => {
  const response = await adminAPI.dashboard.getSnapshotV2(overviewParams, signal)
  if (!response.stats) throw new Error('Dashboard statistics missing')
  return response.stats
})
const charts = {
  trend: createSection(async signal => (await adminAPI.dashboard.getUsageTrend(trendParams(), signal)).trend ?? []),
  models: createSection(signal => adminAPI.dashboard.getModelStats({ ...dateParams(), model_source: 'requested' }, signal)),
  users: createSection(signal => adminAPI.dashboard.getUserUsageTrend({ ...trendParams(), limit: rankingLimit, metric: userTrendMetric.value }, signal)),
  ranking: createSection(signal => adminAPI.dashboard.getUserSpendingRanking({ ...dateParams(), limit: rankingLimit }, signal))
}
const { data: stats, loading: overviewLoading, error: overviewError } = overview
const { data: trendData, loading: trendLoading, error: trendError } = charts.trend
const { data: modelsResponse, loading: modelsLoading, error: modelsError } = charts.models
const { data: usersResponse, loading: userTrendLoading, error: userTrendError } = charts.users
const { data: rankingData, loading: rankingLoading, error: rankingError } = charts.ranking
const modelStats = computed(() => modelsResponse.value ? modelsResponse.value.models ?? [] : null)
const userTrend = computed(() => usersResponse.value ? usersResponse.value.trend ?? [] : null)
const distributionGeneratedAt = computed(() => charts[distributionChart.value].data.value?.generated_at)

// The unfiltered plots can each scan usage logs. Keep them in one lane, with
// the overview independent, so the initial page does not compete with every plot.
type ChartSection = keyof typeof charts
const allCharts: ChartSection[] = ['trend', 'models', 'users', 'ranking']
const visibleCharts = (): ChartSection[] => ['trend', distributionChart.value, 'users']
const pendingCharts = new Set<ChartSection>()
let activeChart: ChartSection | undefined
let disposed = false
const chartsLoading = computed(() => allCharts.some(chart => charts[chart].loading.value))

const loadNextChart = async () => {
  if (disposed || activeChart !== undefined) return
  const next = pendingCharts.values().next().value
  if (!next) return
  pendingCharts.delete(next)
  activeChart = next
  await charts[next].run()
  activeChart = undefined
  void loadNextChart()
}

const queueCharts = (sections: ChartSection[], reset = false) => {
  for (const section of sections) {
    const chart = charts[section]
    if (!reset && chart.loading.value) continue
    chart.prepare(reset)
    if (reset) pendingCharts.delete(section)
    pendingCharts.add(section)
  }
  void loadNextChart()
}

const cancelChart = (section: ChartSection, reset = false) => {
  pendingCharts.delete(section)
  charts[section].abort(reset)
}

const onDistributionViewChange = (view: 'model_distribution' | 'spending_ranking') => {
  const next = view === 'spending_ranking' ? 'ranking' : 'models'
  if (next === distributionChart.value) return
  cancelChart(distributionChart.value)
  distributionChart.value = next
  if (!charts[next].data.value) queueCharts([next])
}

// Granularity options for Select component
const granularityOptions = computed(() => [
  { value: 'day', label: t('admin.dashboard.day') },
  { value: 'hour', label: t('admin.dashboard.hour') }
])

// Dark mode detection
const isDarkMode = computed(() => {
  return document.documentElement.classList.contains('dark')
})

// Chart colors
const chartColors = computed(() => ({
  text: isDarkMode.value ? '#e5e7eb' : '#374151',
  grid: isDarkMode.value ? '#374151' : '#e5e7eb'
}))

// Line chart options (for user trend chart)
const lineOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: {
    intersect: false,
    mode: 'index' as const
  },
  plugins: {
    legend: {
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
      itemSort: (a: any, b: any) => {
        const aValue = typeof a?.raw === 'number' ? a.raw : Number(a?.parsed?.y ?? 0)
        const bValue = typeof b?.raw === 'number' ? b.raw : Number(b?.parsed?.y ?? 0)
        return bValue - aValue
      },
      callbacks: {
        label: (context: any) => {
          return `${context.dataset.label}: ${formatUserTrendValue(Number(context.raw))}`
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
        }
      }
    },
    y: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: {
          size: 10
        },
        callback: (value: string | number) => formatUserTrendValue(Number(value))
      }
    }
  }
}))

// User trend chart data
const userTrendChartData = computed(() => {
  if (!userTrend.value?.length) return null

  const getDisplayName = (point: UserUsageTrendPoint): string => {
    const username = point.username?.trim()
    if (username) {
      return username
    }

    const email = point.email?.trim()
    if (email) {
      return email
    }

    return t('admin.redeem.userPrefix', { id: point.user_id })
  }

  // Group by user_id to avoid merging different users with the same display name
  const userGroups = new Map<number, { name: string; data: Map<string, number> }>()
  const allDates = new Set<string>()

  userTrend.value.forEach((point) => {
    allDates.add(point.date)
    const key = point.user_id
    if (!userGroups.has(key)) {
      userGroups.set(key, { name: getDisplayName(point), data: new Map() })
    }
    userGroups.get(key)!.data.set(point.date, userTrendMetric.value === 'tokens' ? point.tokens : point.actual_cost)
  })

  const sortedDates = Array.from(allDates).sort()
  const colors = [
    '#3b82f6',
    '#10b981',
    '#f59e0b',
    '#ef4444',
    '#8b5cf6',
    '#ec4899',
    '#14b8a6',
    '#f97316',
    '#6366f1',
    '#84cc16',
    '#06b6d4',
    '#a855f7'
  ]

  const datasets = Array.from(userGroups.values()).map((group, idx) => ({
    label: group.name,
    data: sortedDates.map((date) => group.data.get(date) || 0),
    borderColor: colors[idx % colors.length],
    backgroundColor: `${colors[idx % colors.length]}20`,
    fill: false,
    tension: 0.3
  }))

  return {
    labels: sortedDates,
    datasets
  }
})

// Format helpers
const formatUserTrendValue = (value: number): string =>
  userTrendMetric.value === 'tokens' ? formatTokens(value) : `$${formatCost(value)}`

const formatTokens = (value: number | undefined): string => {
  if (value === undefined || value === null) return '0'
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatNumber = (value: number | null | undefined): string => {
  return toFiniteNumber(value).toLocaleString()
}

const formatCost = (value: number | null | undefined): string => {
  const safeValue = toFiniteNumber(value)
  if (safeValue >= 1000) {
    return (safeValue / 1000).toFixed(2) + 'K'
  } else if (safeValue >= 1) {
    return safeValue.toFixed(2)
  } else if (safeValue >= 0.01) {
    return safeValue.toFixed(3)
  }
  return safeValue.toFixed(4)
}

const formatDuration = (ms: number): string => {
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(2)}s`
  }
  return `${Math.round(ms)}ms`
}

const goToUserUsage = (item: UserSpendingRankingItem) => {
  void router.push({
    path: '/admin/usage',
    query: {
      user_id: String(item.user_id),
      start_date: startDate.value,
      end_date: endDate.value
    }
  })
}

// Changing dates invalidates every chart. Granularity and metric only affect trend queries.
const onDateRangeChange = (range: { startDate: string; endDate: string }) => {
  const start = new Date(range.startDate)
  const end = new Date(range.endDate)
  const daysDiff = Math.ceil((end.getTime() - start.getTime()) / (1000 * 60 * 60 * 24))
  granularity.value = daysDiff <= 1 ? 'hour' : 'day'
  cancelChart(distributionChart.value === 'models' ? 'ranking' : 'models', true)
  queueCharts(visibleCharts(), true)
}

const setUserTrendMetric = (metric: 'tokens' | 'actual_cost') => {
  if (userTrendMetric.value === metric) return
  userTrendMetric.value = metric
  queueCharts(['users'], true)
}

const loadOverview = () => {
  if (overviewLoading.value) return
  overview.prepare(false)
  void overview.run()
}

const refreshDashboard = () => {
  loadOverview()
  queueCharts(visibleCharts())
}

onMounted(() => {
  void refreshBatchImageAccess()
  refreshDashboard()
})

onBeforeUnmount(() => {
  disposed = true
  pendingCharts.clear()
  overview.abort()
  for (const chart of allCharts) charts[chart].abort()
})
</script>

<style scoped>
/* The two token cells and their skeletons reserve the same three cost lines. */
.overview-metrics :deep(.metric-cell:is(:nth-child(5), :nth-child(6))) {
  padding-block: 14px 8px;
}
@container (max-width: 32rem) {
  .overview-metrics :deep(.metric-cell:is(:nth-child(5), :nth-child(6))) { padding-block: 7px; }
}
.overview-metrics :deep(.metric-cell:is(:nth-child(5), :nth-child(6)) .metric-detail) {
  min-height: 2.625rem;
}
.token-costs {
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr);
  column-gap: .5rem;
  max-width: 10rem;
  line-height: .875rem;
}
.token-costs dd { text-align: right; }
@container metric (width < 140px) {
  .token-costs { column-gap: .25rem; font-size: .6875rem; }
}

@media (max-width: 47.99rem) {
  .overview-actions > button { min-height: 4rem; gap: .5rem; }
  .overview-actions > button > svg, .overview-actions > button > span:nth-child(2) > :last-child { display: none; }
  .overview-actions > button > span:first-child { width: 1.75rem; height: 1.75rem; }
}
</style>
