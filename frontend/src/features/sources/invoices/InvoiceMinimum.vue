<script setup lang="ts">
import { computed } from 'vue'
import { useInvoiceI18n } from './messages'
import { money } from './useInvoicePage'

const props = withDefaults(defineProps<{
  minimum: number
  amount?: number | bigint
  format?: (cents: number) => string
}>(), { format: money })
const { t: copyText } = useInvoiceI18n()
// Only convert totals below the policy cap. A combined order total can exceed MAX_SAFE_INTEGER.
const missing = computed(() => props.amount !== undefined && props.amount < props.minimum
  ? props.minimum - Number(props.amount) : 0)
</script>

<template>
  <p class="iv-minimum flex flex-wrap items-baseline gap-x-2 whitespace-normal text-xs leading-5 tabular-nums text-muted"
    role="status" aria-atomic="true">
    <span>{{ copyText('minimumAmount', { amount: format(minimum) }) }}</span>
    <slot />
    <span class="iv-gap font-medium text-error" :data-reserve="copyText('minimumGap', { amount: format(minimum) })">
      <span v-if="missing">{{ copyText('minimumGap', { amount: format(missing) }) }}</span>
    </span>
  </p>
</template>

<style scoped>
/* Reserve the widest possible gap so entering or crossing the minimum never moves the next row. */
.iv-gap { display: inline-grid; }
.iv-gap::after, .iv-gap > span { grid-area: 1 / 1; }
.iv-gap::after { content: attr(data-reserve); visibility: hidden; }
</style>
