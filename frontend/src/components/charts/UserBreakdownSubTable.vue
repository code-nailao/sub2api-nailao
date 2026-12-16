<template>
  <div class="bg-gray-50/50 dark:bg-dark-700/30">
    <div v-if="loading" class="flex items-center justify-center py-3">
      <LoadingSpinner />
    </div>
    <div v-else-if="items.length === 0" class="py-2 text-center text-xs text-gray-400">
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>
    <table v-else class="w-full text-xs">
      <tbody>
        <tr
          v-for="user in items"
          :key="user.user_id"
          class="border-t border-gray-100/50 dark:border-dark-700/50"
        >
          <td class="max-w-[120px] truncate py-1 pl-6 text-gray-600 dark:text-gray-300" :title="user.email">
            {{ user.email || t('admin.redeem.userPrefix', { id: user.user_id }) }}
          </td>
          <td :data-label="t('admin.dashboard.requests')" class="py-1 text-right text-gray-500 dark:text-gray-400">
            {{ formatNumber(user.requests) }}
          </td>
          <td :data-label="t('admin.dashboard.tokens')" class="py-1 text-right text-gray-500 dark:text-gray-400">
            {{ formatTokens(user.total_tokens) }}
          </td>
          <td :data-label="t('admin.dashboard.actual')" class="py-1 text-right text-green-700 dark:text-green-400">
            ${{ formatCost(user.actual_cost) }}
          </td>
          <td v-if="showAccountCost" :data-label="t('admin.dashboard.accountCost')" class="py-1 text-right text-orange-700 dark:text-orange-400">
            ${{ formatCost(user.account_cost) }}
          </td>
          <td :data-label="t('admin.dashboard.standard')" class="py-1 pr-1 text-right text-gray-500 dark:text-gray-400">
            ${{ formatCost(user.cost) }}
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import type { UserBreakdownItem } from '@/types'
import { formatCost, useChartNumbers } from './chartFormat'

const { t, locale } = useI18n()
const { formatTokens, formatNumber } = useChartNumbers(locale)

const props = withDefaults(defineProps<{
  items: UserBreakdownItem[]
  loading?: boolean
  showAccountCost?: boolean
}>(), {
  loading: false,
  showAccountCost: true,
})

const showAccountCost = computed(() => props.showAccountCost)
</script>
