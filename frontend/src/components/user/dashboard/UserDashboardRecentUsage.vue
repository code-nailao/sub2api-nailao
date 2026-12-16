<template>
  <section class="card relative min-w-0 p-4 sm:p-5" :aria-label="t('dashboard.recentCalls')" :aria-busy="loading">
    <div class="mb-2 flex flex-wrap items-center gap-x-3 gap-y-1">
      <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.recentCalls') }}</h2>
      <span class="text-xs tabular-nums text-gray-500 dark:text-dark-400">
        {{ startDate === endDate ? startDate : `${startDate} – ${endDate}` }}
      </span>
      <router-link v-if="!isSimple" to="/usage" class="ml-auto inline-flex items-center gap-1 text-xs font-medium text-primary-700 hover:underline dark:text-primary-400">
        {{ t('dashboard.viewAllUsage') }} <Icon name="arrowRight" size="sm" aria-hidden="true" />
      </router-link>
    </div>
    <DashboardLoadError
      v-if="failed && data"
      class="absolute inset-x-2 top-0 z-10 -translate-y-1/2"
      compact retained
      :message="t('dashboard.recentFailed')"
      @retry="$emit('retry')"
    />
    <ul v-if="data?.length" class="min-h-[17.5rem] divide-y divide-gray-100 dark:divide-dark-700">
      <li v-for="log in data" :key="log.id" class="flex min-h-14 flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2 tabular-nums">
        <div class="min-w-0 flex-[1_1_8rem]">
          <p class="truncate text-sm font-medium text-gray-900 dark:text-white" :title="log.model">{{ log.model }}</p>
          <time class="block text-xs text-gray-500 dark:text-dark-400" :datetime="log.created_at">{{ formatDateTime(log.created_at) }}</time>
        </div>
        <div class="ml-auto min-w-0 text-right [overflow-wrap:anywhere]">
          <p class="cursor-help text-sm font-semibold text-gray-900 dark:text-white" :title="tokenBreakdown(log, t)">
            {{ formatNumberLocaleString(totalTokens(log)) }} {{ t('dashboard.tokens') }}
          </p>
          <p class="text-xs text-gray-500 dark:text-dark-400">
            <span class="font-medium text-gray-600 dark:text-dark-300" :title="t('dashboard.actualCharge')">${{ formatCostFixed(log.actual_cost) }}</span>
            <span :title="t('dashboard.standard')"> / ${{ formatCostFixed(log.total_cost) }}</span>
          </p>
        </div>
      </li>
    </ul>
    <div v-else :class="{ 'console-placeholder': loading && !data }" class="flex min-h-[17.5rem] items-center justify-center text-sm text-gray-500 dark:text-dark-400">
      <DashboardLoadError
        v-if="failed && !data"
        :message="t('dashboard.recentFailed')"
        :retained="false"
        @retry="$emit('retry')"
      />
      <LoadingSpinner v-else-if="loading && !data" />
      <span v-else>{{ t('dashboard.noUsageRecords') }}</span>
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import DashboardLoadError from '@/features/sources/console/dashboard/DashboardLoadError.vue'
import { tokenBreakdown, totalTokens } from '@/features/sources/console/dashboard/tokens'
import type { UsageLog } from '@/types'
import { formatCostFixed, formatDateTime, formatNumberLocaleString } from '@/utils/format'

defineProps<{
  data?: UsageLog[]
  loading: boolean
  failed: boolean
  startDate: string
  endDate: string
  isSimple: boolean
}>()
defineEmits<{ retry: [] }>()
const { t } = useI18n()
</script>
