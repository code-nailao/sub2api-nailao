<template>
  <MetricGrid :loading="!stats" :failed="failed">
    <template v-if="stats">
      <MetricCell icon="dollar" :label="t('payment.admin.todayRevenue')">
        <span v-for="(amount, i) in formattedAmounts(stats.today_amount)" :key="i" class="currency-amount">{{ amount }}</span>
        <template #detail>{{ stats.today_count }} {{ t('payment.admin.orders') }}</template>
      </MetricCell>
      <MetricCell icon="creditCard" :label="t('payment.admin.totalRevenue')">
        <span v-for="(amount, i) in formattedAmounts(stats.total_amount)" :key="i" class="currency-amount">{{ amount }}</span>
        <template #detail>{{ stats.total_count }} {{ t('payment.admin.orders') }}</template>
      </MetricCell>
      <MetricCell icon="chart" :label="t('payment.admin.todayOrders')" :value="stats.today_count" />
      <MetricCell icon="calculator" :label="t('payment.admin.avgAmount')">
        <span v-for="(amount, i) in formattedAmounts(stats.avg_amount)" :key="i" class="currency-amount">{{ amount }}</span>
      </MetricCell>
    </template>
  </MetricGrid>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import type { CurrencyAmounts, DashboardStats } from '@/types/payment'

const { t } = useI18n()

defineProps<{
  stats: DashboardStats | null
  failed?: boolean
}>()

function formattedAmounts(amounts: CurrencyAmounts) {
  const currencies = Object.keys(amounts).sort()
  if (!currencies.length) return ['—']
  return currencies.map(currency => new Intl.NumberFormat(undefined, { style: 'currency', currency }).format(amounts[currency]))
}
</script>

<style scoped>
.currency-amount { display: block; }
/* Two currencies fit the same space as the initial placeholders. */
.currency-amount:not(:only-child) { font-size: 1.125rem; line-height: 1.375rem; }
</style>
