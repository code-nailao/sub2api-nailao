<script setup lang="ts">
import type { Invoice, InvoiceAllocation } from '@/api/invoices'
import { invoiceAmountKeys, useInvoiceAmountText } from './invoiceAmountText'
import { money } from './useInvoicePage'

defineProps<{ lines: InvoiceAllocation[], status: Invoice['status'] }>()
const amountText = useInvoiceAmountText()
</script>

<template>
  <section class="iv-allocations space-y-2" :aria-label="amountText.allocations">
    <h4 class="flex items-center gap-2 font-medium text-highlighted">
      {{ amountText.allocations }} <span class="iv-tag tabular-nums">{{ lines.length }}</span>
    </h4>
    <p v-if="status === 'rejected'" class="text-xs text-muted">{{ amountText.released }}</p>
    <ul class="iv-panel" :tabindex="lines.length > 1 ? 0 : undefined">
      <li v-for="line in lines" :key="line.id">
        <div class="allocation-header">
          <div class="font-medium text-highlighted">
            {{ line.order_no }} <span class="text-xs font-normal text-muted">#{{ line.id }}</span>
          </div>
          <div class="flex flex-wrap items-baseline gap-x-2">
            <span class="text-xs text-muted">{{ amountText.allocated[status] }}</span>
            <strong class="font-semibold text-highlighted">{{ money(line.allocated_cents) }}</strong>
          </div>
        </div>
        <dl>
          <div v-for="key in invoiceAmountKeys" :key="key">
            <dt class="text-xs text-muted">{{ amountText[key] }}</dt>
            <dd>{{ money(line[`${key}_cents`]) }}</dd>
          </div>
        </dl>
      </li>
    </ul>
  </section>
</template>

<style scoped src="./invoiceAllocations.css"></style>
