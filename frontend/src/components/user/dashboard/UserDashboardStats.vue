<template>
  <MetricGrid :count="isSimple ? 7 : 8" :aria-busy="!stats && !failed" :failed="failed && !stats">
    <MetricCell v-if="!isSimple" :loading="!stats" :label="t('dashboard.balance')" :value="`$${formatBalance(balance)}`" tone="accent">
      <template #icon>
        <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" d="M2.25 18.75a60.07 60.07 0 0115.797 2.101c.727.198 1.453-.342 1.453-1.096V18.75M3.75 4.5v.75A.75.75 0 013 6h-.75m0 0v-.375c0-.621.504-1.125 1.125-1.125H20.25M2.25 6v9m18-10.5v.75c0 .414.336.75.75.75h.75m-1.5-1.5h.375c.621 0 1.125.504 1.125 1.125v9.75c0 .621-.504 1.125-1.125 1.125h-.375m1.5-1.5H21a.75.75 0 00-.75.75v.75m0 0H3.75m0 0h-.375a1.125 1.125 0 01-1.125-1.125V15m1.5 1.5v-.75A.75.75 0 003 15h-.75M15 10.5a3 3 0 11-6 0 3 3 0 016 0zm3 0h.008v.008H18V10.5zm-12 0h.008v.008H6V10.5z" />
        </svg>
      </template>
      <template #detail>{{ t('common.available') }}</template>
    </MetricCell>
    <MetricCell :loading="!stats" icon="key" :label="t('dashboard.apiKeys')" :value="stats?.total_api_keys || 0">
      <template #detail><span class="text-green-700 dark:text-green-400">{{ stats?.active_api_keys || 0 }} {{ t('common.active') }}</span></template>
    </MetricCell>
    <MetricCell :loading="!stats" icon="chart" :label="t('dashboard.todayRequests')" :value="stats?.today_requests || 0">
      <template #detail>{{ t('common.total') }}: {{ formatNumber(stats?.total_requests || 0) }}</template>
    </MetricCell>
    <MetricCell :loading="!stats" icon="dollar" :label="t('dashboard.todayCost')">
      <div class="cost-pair">
        <span :title="t('dashboard.actual')">${{ formatCost(stats?.today_actual_cost || 0) }}</span>
        <span class="metric-unit" :title="t('dashboard.standard')"> / ${{ formatCost(stats?.today_cost || 0) }}</span>
      </div>
      <template #detail>
        <div class="cost-pair">
          <span>{{ t('common.total') }}: </span>
          <span class="cost-actual" :title="t('dashboard.actual')">${{ formatCost(stats?.total_actual_cost || 0) }}</span>
          <span :title="t('dashboard.standard')"> / ${{ formatCost(stats?.total_cost || 0) }}</span>
        </div>
      </template>
    </MetricCell>
    <MetricCell :loading="!stats" icon="cube" :label="t('dashboard.todayTokens')" :value="formatTokens(stats?.today_tokens || 0)">
      <template #detail>
        {{ t('dashboard.input') }}: {{ formatTokens(stats?.today_input_tokens || 0) }} /
        {{ t('dashboard.output') }}: {{ formatTokens(stats?.today_output_tokens || 0) }} /
        {{ t('dashboard.cache') }}: {{ formatTokens((stats?.today_cache_creation_tokens || 0) + (stats?.today_cache_read_tokens || 0)) }}
      </template>
    </MetricCell>
    <MetricCell :loading="!stats" icon="database" :label="t('dashboard.totalTokens')" :value="formatTokens(stats?.total_tokens || 0)">
      <template #detail>
        {{ t('dashboard.input') }}: {{ formatTokens(stats?.total_input_tokens || 0) }} /
        {{ t('dashboard.output') }}: {{ formatTokens(stats?.total_output_tokens || 0) }} /
        {{ t('dashboard.cache') }}: {{ formatTokens((stats?.total_cache_creation_tokens || 0) + (stats?.total_cache_read_tokens || 0)) }}
      </template>
    </MetricCell>
    <MetricCell :loading="!stats" icon="bolt" :label="t('dashboard.performance')">
      {{ formatTokens(stats?.rpm || 0) }}<span class="metric-unit ml-2">RPM</span>
      <template #detail><span class="cost-actual mr-2 font-semibold">{{ formatTokens(stats?.tpm || 0) }}</span>TPM</template>
    </MetricCell>
    <MetricCell :loading="!stats" icon="clock" :label="t('dashboard.avgResponse')" :value="formatDuration(stats?.average_duration_ms || 0)">
      <template #detail>{{ t('dashboard.averageTime') }}</template>
    </MetricCell>
  </MetricGrid>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import type { UserDashboardStats as UserStatsType } from '@/api/usage'

defineProps<{
  stats?: UserStatsType
  failed?: boolean
  balance: number
  isSimple: boolean
}>()
const { t } = useI18n()

const formatBalance = (b: number) =>
  new Intl.NumberFormat('en-US', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2
  }).format(b)

const formatNumber = (n: number) => n.toLocaleString()
const formatCost = (c: number) => c.toFixed(4)
const formatTokens = (t: number) => {
  if (t >= 1_000_000) return `${(t / 1_000_000).toFixed(1)}M`
  if (t >= 1000) return `${(t / 1000).toFixed(1)}K`
  return t.toString()
}
const formatDuration = (ms: number) => ms >= 1000 ? `${(ms / 1000).toFixed(2)}s` : `${ms.toFixed(0)}ms`
</script>

<style scoped>
.cost-pair { display: flex; align-items: baseline; flex-wrap: wrap; column-gap: .25rem; }
.cost-pair > span { max-width: 100%; }
.cost-actual { color: var(--console-text); }
.metric-unit { color: var(--console-muted); font-size: .8125rem; font-weight: 400; letter-spacing: normal; line-height: 1rem; }
</style>
