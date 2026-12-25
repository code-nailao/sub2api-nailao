<script setup lang="ts">
import { decimalAmount } from '@/features/sources/balances/presentation'
import type { SiteBalance } from './api'
import { useSiteText } from './console'

defineProps<{ balance?: SiteBalance }>()
const { copy, formatTime } = useSiteText()
</script>

<template>
  <div v-if="balance" class="min-w-0 space-y-0.5">
    <p v-if="balance.remaining !== undefined" class="font-semibold tabular-nums text-highlighted [overflow-wrap:anywhere]">
      {{ decimalAmount(balance.remaining) }} {{ balance.unit }}
    </p>
    <p
      class="text-xs"
      :class="['error', 'rebind_required', 'unit_unconfirmed', 'stale', 'low'].includes(balance.status)
        ? 'text-amber-700 dark:text-amber-300' : 'text-muted'"
    >{{ copy.balanceStatus[balance.status] }}</p>
    <p class="text-xs text-muted">
      {{ copy.sources[balance.source] }}
      <template v-if="balance.checked_at"> · {{ copy.checkedAt }} {{ formatTime(balance.checked_at) }}</template>
    </p>
  </div>
  <span v-else class="text-sm text-muted">{{ copy.balanceStatus.pending }}</span>
</template>
