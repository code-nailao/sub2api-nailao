<template>
  <AppLayout>
    <div class="space-y-6">
      <!-- Header with Day Switcher -->
      <div class="console-toolbar flex items-center justify-end">
        <div class="flex min-w-0 flex-wrap items-center justify-end gap-2">
          <div class="flex rounded-[var(--su-control-radius)] border border-default">
            <button
              v-for="d in DAYS_OPTIONS"
              :key="d"
              type="button"
              :aria-pressed="days === d"
              :aria-busy="pendingDays === d"
              class="min-h-[calc(var(--su-control-height)-2px)] px-3 text-sm font-medium transition-colors first:rounded-l-[var(--su-control-radius)] last:rounded-r-[var(--su-control-radius)]"
              :class="days === d
                ? 'bg-[var(--sources-button-from)] text-[var(--sources-button-foreground)]'
                : 'text-gray-600 hover:bg-gray-100 aria-busy:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700 dark:aria-busy:bg-dark-700'"
              @click="selectDays(d)"
            >
              {{ d }}{{ t('payment.admin.daySuffix') }}
            </button>
          </div>
          <SourcesAdminRefreshButton :loading="loading" @refresh="pendingDays = days" />
        </div>
      </div>

      <!-- Dashboard Content -->
      <div class="relative" :aria-busy="loading">
        <span v-if="loading" class="sr-only" role="status">{{ t('common.loading') }}</span>
        <OrderStatsCards :stats="stats" :failed="failed" />
        <div v-if="failed" class="card absolute inset-0 flex flex-col items-center justify-center gap-3 p-4">
          <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('admin.dashboard.failedToLoad') }}</p>
          <button type="button" class="btn btn-secondary" @click="pendingDays = days">{{ t('payment.admin.retry') }}</button>
        </div>
      </div>
      <template v-if="stats">
        <DailyRevenueChart :data="stats.daily_series || []" />
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <div class="card p-4">
            <h3 class="mb-4 text-sm font-semibold text-gray-900 dark:text-white">{{ t('payment.admin.paymentDistribution') }}</h3>
            <div v-if="!stats.payment_methods?.length" class="flex h-32 items-center justify-center text-sm text-gray-500 dark:text-gray-400">{{ t('payment.admin.noData') }}</div>
            <div v-else class="space-y-3">
              <div v-for="method in stats.payment_methods" :key="method.type" class="flex items-center justify-between">
                <div class="flex items-center gap-2">
                  <span :class="['inline-block h-3 w-3 rounded-full', methodColor(method.type)]"></span>
                  <span class="text-sm text-gray-700 dark:text-gray-300">{{ t('payment.methods.' + method.type, method.type) }}</span>
                </div>
                <div class="space-y-1 text-right">
                  <span v-for="[currency, amount] in sortedAmounts(method.amount)" :key="currency" class="block text-sm font-medium text-gray-900 dark:text-white">{{ formatMoney(currency, amount) }}</span>
                  <span class="ml-2 text-xs text-gray-500 dark:text-gray-400">({{ method.count }})</span>
                </div>
              </div>
            </div>
          </div>
          <div class="card p-4">
            <h3 class="mb-4 text-sm font-semibold text-gray-900 dark:text-white">{{ t('payment.admin.topUsers') }}</h3>
            <div v-if="!hasTopUsers(stats.top_users)" class="flex h-32 items-center justify-center text-sm text-gray-500 dark:text-gray-400">{{ t('payment.admin.noData') }}</div>
            <div v-else class="space-y-2">
              <div v-for="[currency, users] in sortedTopUsers(stats.top_users)" :key="currency" class="space-y-2">
                <p class="text-xs font-semibold text-gray-500 dark:text-gray-400">{{ currency }}</p>
                <div v-for="(user, idx) in users" :key="user.user_id" class="flex min-w-0 items-center justify-between gap-2 rounded-lg px-3 py-2 hover:bg-gray-50 dark:hover:bg-dark-700">
                  <div class="flex min-w-0 items-center gap-3">
                    <span :class="['flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-xs font-bold', rankClass(idx)]">{{ idx + 1 }}</span>
                    <span class="min-w-0 break-all text-sm text-gray-700 dark:text-gray-300">{{ user.email }}</span>
                  </div>
                  <span class="text-sm font-medium text-gray-900 dark:text-white">{{ formatMoney(currency, user.amount) }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminPaymentAPI } from '@/api/admin/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import type { CurrencyAmounts, DashboardStats, TopUserPaymentStats } from '@/types/payment'
import AppLayout from '@/components/layout/AppLayout.vue'
import SourcesAdminRefreshButton from '@/components/admin/SourcesAdminRefreshButton.vue'
import OrderStatsCards from '@/components/admin/payment/OrderStatsCards.vue'
import DailyRevenueChart from '@/components/admin/payment/DailyRevenueChart.vue'

const { t } = useI18n()
const appStore = useAppStore()

const DAYS_OPTIONS = [7, 30, 90] as const
const days = ref<number>(30)
const pendingDays = ref<number | null>(days.value)
const loading = computed(() => pendingDays.value !== null)
const stats = ref<DashboardStats | null>(null)
const failed = computed(() => !stats.value && !loading.value)

function methodColor(type: string): string {
  const c: Record<string, string> = {
    alipay: 'bg-blue-500', wxpay: 'bg-green-500',
    alipay_direct: 'bg-blue-400', wxpay_direct: 'bg-green-400',
    stripe: 'bg-purple-500',
  }
  return c[type] || 'bg-gray-400'
}

function rankClass(idx: number): string {
  if (idx === 0) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
  if (idx === 1) return 'bg-gray-200 text-gray-600 dark:bg-gray-700 dark:text-gray-300'
  if (idx === 2) return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-400'
  return 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
}

function sortedAmounts(amounts: CurrencyAmounts): [string, number][] {
  return Object.entries(amounts).sort(([left], [right]) => left.localeCompare(right))
}

function sortedTopUsers(usersByCurrency: Record<string, TopUserPaymentStats[]>): [string, TopUserPaymentStats[]][] {
  return Object.entries(usersByCurrency).sort(([left], [right]) => left.localeCompare(right))
}

function hasTopUsers(usersByCurrency: Record<string, TopUserPaymentStats[]>): boolean {
  return Object.values(usersByCurrency).some(users => users.length > 0)
}

function formatMoney(currency: string, amount: number): string {
  return new Intl.NumberFormat(undefined, { style: 'currency', currency }).format(amount)
}

function selectDays(range: number) {
  if (range !== (pendingDays.value ?? days.value)) pendingDays.value = range
}

// Keep the selected period paired with the visible figures until the next read succeeds.
watch(pendingDays, async (range, _, onCleanup) => {
  if (range === null) return
  let stale = false
  onCleanup(() => { stale = true })
  if (!stats.value) days.value = range
  try {
    const res = await adminPaymentAPI.getDashboard(range)
    if (stale) return
    stats.value = res.data
    days.value = range
  } catch (err: unknown) {
    if (stale) return
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    if (!stale) pendingDays.value = null
  }
}, { immediate: true })
</script>
