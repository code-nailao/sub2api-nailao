<template>
  <div class="flex items-center gap-1.5 text-[9px] text-gray-500 dark:text-gray-400">
    <span class="whitespace-nowrap rounded bg-gray-100 px-1.5 py-0.5 dark:bg-gray-800">
      {{ formatCompactNumber(stats.requests, { allowBillions: false }) }} req
    </span>
    <span class="rounded bg-gray-100 px-1.5 py-0.5 dark:bg-gray-800">
      {{ formatCompactNumber(stats.tokens) }}
    </span>
    <span class="whitespace-nowrap rounded bg-gray-100 px-1.5 py-0.5 dark:bg-gray-800" :title="t('usage.accountBilled')">
      A ${{ stats.cost.toFixed(2) }}
    </span>
    <span
      v-if="stats.user_cost != null"
      class="whitespace-nowrap rounded bg-gray-100 px-1.5 py-0.5 dark:bg-gray-800"
      :title="t('usage.userBilled')"
    >
      U ${{ stats.user_cost.toFixed(2) }}
    </span>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { WindowStats } from '@/types'
import { formatCompactNumber } from '@/utils/format'

defineProps<{ stats: WindowStats }>()

const { t } = useI18n()
</script>
