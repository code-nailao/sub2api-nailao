<template>
  <div class="flex shrink-0 items-center gap-5 whitespace-nowrap text-xs text-gray-500 dark:text-dark-400" data-testid="wallet-group-metrics">
    <div class="flex items-center gap-2" :title="t('upstreamBalances.groupCapacityHint')">
      <span>{{ t('upstreamBalances.colCapacity') }}</span>
      <GroupCapacityBadge v-if="capacity && !capacityFailed" class="!flex-row !gap-2"
        :concurrency-used="capacity.concurrency_used" :concurrency-max="capacity.concurrency_max"
        :sessions-used="capacity.sessions_used" :sessions-max="capacity.sessions_max"
        :rpm-used="capacity.rpm_used" :rpm-max="capacity.rpm_max" />
      <span v-else :title="capacityFailed ? t('upstreamBalances.metricUnknown') : ''">—</span>
    </div>
    <div class="flex items-center gap-3 tabular-nums" :title="t('upstreamBalances.groupUsageHint')">
      <span>{{ t('upstreamBalances.fullGroupUsage') }}</span>
      <span v-for="field in fields" :key="field.key">
        {{ t(field.label) }}
        <span class="ml-1 font-medium text-gray-700 dark:text-dark-200">{{ usage && !usageFailed ? '$' + formatCost(usage[field.key]) : '—' }}</span>
      </span>
    </div>
    <router-link :to="{ path: '/admin/groups' }" class="text-primary-600 hover:underline dark:text-primary-400">{{ t('upstreamBalances.manageGroup') }}</router-link>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import GroupCapacityBadge from '@/components/common/GroupCapacityBadge.vue'
import type { GroupCapacity, GroupUsage } from './groupMetrics'
defineProps<{ groupId: number; capacity?: GroupCapacity; usage?: GroupUsage; capacityFailed: boolean; usageFailed: boolean }>()
const { t } = useI18n()
const fields = [
  { key: 'today_cost', label: 'admin.groups.usageToday' },
  { key: 'yesterday_cost', label: 'admin.groups.usageYesterday' },
  { key: 'total_cost', label: 'admin.groups.usageTotal' }
] as const
// Same display precision as group management.
function formatCost(cost: number): string {
  if (cost >= 1000) return cost.toFixed(0)
  if (cost >= 100) return cost.toFixed(1)
  return cost.toFixed(2)
}
</script>
