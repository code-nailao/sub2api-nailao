<template>
  <div class="relative">
    <MetricGrid class="usage-metrics" :loading="!stats && loading" :failed="!stats && !loading">
      <template v-if="stats">
        <MetricCell icon="document" :label="t('usage.totalRequests')" :value="(stats.total_requests || 0).toLocaleString()">
          <template #detail>{{ t('usage.inSelectedRange') }}</template>
        </MetricCell>
        <MetricCell icon="cube" :label="t('usage.totalTokens')" :value="formatTokens(stats.total_tokens || 0)">
          <template #detail>
            <div class="flex flex-wrap items-center gap-x-2">
              <span>{{ t('usage.in') }}: {{ formatTokens(stats.total_input_tokens || 0) }}</span>
              <span>{{ t('usage.out') }}: {{ formatTokens(stats.total_output_tokens || 0) }}</span>
              <HelpTooltip width-class="w-56" class="!ml-0">
                <template #trigger>
                  <span class="inline-flex cursor-help items-center gap-0.5">
                    {{ t('usage.cacheTotal') }}: {{ formatTokens(stats.total_cache_tokens || 0) }}
                    <Icon name="infoCircle" size="xs" />
                  </span>
                </template>
                <span class="mb-2 block font-medium">{{ t('usage.cacheBreakdown') }}</span>
                <span class="flex items-center justify-between gap-3 text-gray-300">
                  <span>{{ t('usage.cacheCreationTokensLabel') }}</span>
                  <span class="tabular-nums">{{ formatTokens(stats.total_cache_creation_tokens || 0) }}</span>
                </span>
                <span class="mt-1 flex items-center justify-between gap-3 text-gray-300">
                  <span>{{ t('usage.cacheReadTokensLabel') }}</span>
                  <span class="tabular-nums">{{ formatTokens(stats.total_cache_read_tokens || 0) }}</span>
                </span>
              </HelpTooltip>
            </div>
          </template>
        </MetricCell>
        <MetricCell icon="dollar" :label="t('usage.totalCost')" :value="`$${(stats.total_actual_cost || 0).toFixed(4)}`" tone="success">
          <template #detail>
            <template v-if="showAccountCost && totalAccountCost != null">
              <span class="text-orange-700 dark:text-orange-400">{{ t('usage.accountCost') }} ${{ totalAccountCost.toFixed(4) }}</span> ·
            </template>
            {{ t('usage.standardCost') }}
            <span :class="{ 'line-through': strikeStandardCost }">${{ (stats.total_cost || 0).toFixed(4) }}</span>
          </template>
        </MetricCell>
        <MetricCell icon="clock" :label="t('usage.avgDuration')" :value="formatDuration(stats.average_duration_ms || 0)" />
      </template>
    </MetricGrid>
    <p v-if="!stats" role="status" :class="loading ? 'sr-only' : 'card absolute inset-0 grid place-items-center p-4 text-sm'">
      {{ loading ? t('common.loading') : t('usage.statsUnavailable') }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminUsageStatsResponse } from '@/api/admin/usage'
import type { UsageStatsResponse } from '@/types'
import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import Icon from '@/components/icons/Icon.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'

const props = withDefaults(defineProps<{
  stats: (AdminUsageStatsResponse | UsageStatsResponse) | null
  loading?: boolean
  showAccountCost?: boolean
  strikeStandardCost?: boolean
}>(), {
  showAccountCost: true,
  strikeStandardCost: false,
})

const { t } = useI18n()

const totalAccountCost = computed(() => {
  const stats = props.stats as (AdminUsageStatsResponse & { total_account_cost?: number }) | null
  return stats?.total_account_cost ?? null
})
const showAccountCost = computed(() => props.showAccountCost)
const strikeStandardCost = computed(() => props.strikeStandardCost)

const formatDuration = (ms: number) =>
  ms < 1000 ? `${ms.toFixed(0)}ms` : `${(ms / 1000).toFixed(2)}s`

const formatTokens = (value: number) => {
  if (value >= 1e9) return (value / 1e9).toFixed(2) + 'B'
  if (value >= 1e6) return (value / 1e6).toFixed(2) + 'M'
  if (value >= 1e3) return (value / 1e3).toFixed(2) + 'K'
  return value.toLocaleString()
}
</script>
