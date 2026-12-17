<script setup lang="ts">
import { computed, ref } from 'vue'
import type { InvoiceQuote } from '@/api/invoices'
import Icon from '@/components/icons/Icon.vue'
import Input from '@/components/common/Input.vue'
import InvoiceMinimum from './InvoiceMinimum.vue'
import { useInvoiceI18n } from './messages'
import { money } from './useInvoicePage'

const props = defineProps<{
  value: string
  max: number
  cents?: number
  minimum?: number
  belowMinimum: boolean
  validation: string
  disabled: boolean
  lines: InvoiceQuote['lines']
}>()
defineEmits<{ edit: [value: string], all: [], blur: [], addOrders: [] }>()
const { t: copyText } = useInvoiceI18n()
const expanded = ref(false)
function shortNumber(number: string) {
  if (number.length <= 10) return number
  const suffix = number.match(/[-_](\d{4,8})$/)?.[1]
  return suffix ? '#' + suffix : '…' + number.slice(-6)
}
const rows = computed(() => {
  // Mirror the server's chronological order while a replacement quote is pending.
  let left = props.validation ? 0 : props.cents ?? 0
  return props.lines.map(line => {
    const available = line.remaining_cents ?? line.paid_cents
    const allocated = Math.min(left, available)
    left -= allocated
    return { ...line, allocated, available }
  })
})
</script>

<template>
  <section class="iv-amount">
    <div class="iv-amount-grid">
      <div class="min-w-0">
        <label for="invoice-amount" class="input-label mb-2 block">{{ copyText('amount') }}</label>
        <div class="relative">
          <Input id="invoice-amount" class="iv-number" :model-value="value" inputmode="decimal"
            autocomplete="off" :disabled="disabled"
            :error="validation ? copyText(validation) : belowMinimum ? copyText('belowMinimum') : undefined"
            @update:model-value="$emit('edit', $event)" @blur="$emit('blur')" @focus="($event.target as HTMLInputElement).select()">
            <template #prefix><span class="iv-yuan" aria-hidden="true">¥</span></template>
          </Input>
          <button class="iv-fill" type="button" :disabled="disabled" @click="$emit('all')">{{ copyText('fullAmount') }}</button>
        </div>
      </div>
      <dl class="iv-available">
        <dt>{{ copyText('limitAmount') }}</dt>
        <dd><strong>{{ money(max) }}</strong></dd>
        <dt>{{ copyText('leftAmount') }}</dt>
        <dd>{{ validation || cents === undefined ? '—' : money(max - cents) }}</dd>
      </dl>
    </div>
    <InvoiceMinimum v-if="minimum" class="mt-2" :minimum="minimum" :amount="validation ? undefined : cents">
      <button v-if="minimum > max" class="iv-link" type="button" :disabled="disabled" @click="$emit('addOrders')">
        {{ copyText('addOrders') }}
      </button>
    </InvoiceMinimum>
    <div class="iv-orders-toggle">
      <button type="button" :aria-expanded="expanded" aria-controls="invoice-lines" @click="expanded = !expanded">
        <Icon name="document" size="sm" aria-hidden="true" />
        {{ copyText('related', { count: lines.length }) }}
        <Icon name="chevronDown" size="sm" class="motion-safe:transition-transform" :class="{ 'rotate-180': expanded }" aria-hidden="true" />
      </button>
      <span v-if="validation" class="iv-error" role="alert">{{ copyText(validation) }}</span>
      <span v-else-if="belowMinimum && (!minimum || (cents ?? 0) >= minimum)" class="iv-error" role="alert">
        {{ copyText('belowMinimum') }}
      </span>
      <span v-else-if="expanded || rows.length > 2" class="iv-rule">{{ copyText('splitOrder') }}</span>
      <div v-else class="iv-chips">
        <span v-for="row in rows" :key="row.id" :title="row.order_no">
          {{ shortNumber(row.order_no) }} <b>{{ money(row.allocated) }}</b>
        </span>
      </div>
    </div>
    <div id="invoice-lines" :class="{ expanded }" :inert="!expanded" :aria-hidden="!expanded">
      <div>
        <div class="iv-breakdown" tabindex="0" role="region" :aria-label="copyText('summary')">
          <div class="iv-line-head">
            <span>{{ copyText('summary') }}</span><span>{{ copyText('allocated') }}</span><span>{{ copyText('afterOrder') }}</span>
          </div>
          <div v-for="row in rows" :key="row.id" :class="{ 'text-muted': !row.allocated }">
            <span>{{ row.order_no }}</span>
            <span>{{ validation ? '—' : money(row.allocated) }}</span>
            <span>{{ validation ? '—' : money(row.available - row.allocated) }}</span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.iv-amount {
  border: 1px solid var(--ui-border);
  border-radius: var(--su-panel-radius);
  padding: 12px 16px 10px;
  font-variant-numeric: tabular-nums;
}
.iv-amount-grid { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr); gap: 24px; align-items: center; }
.iv-number :deep(input) {
  font-size: 21px;
  font-weight: 550;
  font-variant-numeric: tabular-nums;
  padding-inline: 2.1rem 4rem;
  height: 44px;
  letter-spacing: -.02em;
}
.iv-yuan { font-size: 17px; font-weight: 500; color: var(--ui-text-muted); }
.iv-fill {
  position: absolute; inset-inline-end: 6px; top: 6px;
  height: 32px; font-size: 13px; font-weight: 500;
  padding-inline: 9px; border-radius: var(--su-control-radius); color: var(--ui-primary);
  transition: background-color .16s;
}
.iv-fill:hover { background: color-mix(in srgb, var(--ui-primary) 8%, transparent); }
.iv-available { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: baseline; gap: 7px 10px; font-size: 13px; }
.iv-available dt, .iv-orders-toggle span { color: var(--ui-text-muted); }
.iv-available dd { text-align: end; overflow-wrap: anywhere; }
.iv-available strong { color: var(--ui-text-highlighted); font-weight: 550; font-size: 15px; }
.iv-orders-toggle { display: flex; justify-content: space-between; flex-wrap: wrap; align-items: center; margin-top: 11px; padding-top: 9px; min-height: 36px; gap: 4px 8px; border-top: 1px solid var(--ui-border); }
.iv-orders-toggle button { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: var(--ui-text); transition: color .16s; }
.iv-orders-toggle button:hover, .iv-orders-toggle button[aria-expanded=true] { color: var(--ui-primary); }
.iv-orders-toggle span { font-size: 12px; }
.iv-number :deep(.input-error-text) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
.iv-orders-toggle .iv-error { color: var(--ui-error); }
.iv-chips { display: flex; flex-wrap: wrap; gap: 6px; min-width: 0; }
.iv-chips span { border-radius: var(--su-control-radius); padding: 2px 7px; background: var(--ui-bg-muted); border: 1px solid var(--ui-border); line-height: 18px; overflow-wrap: anywhere; }
.iv-chips b { font-weight: 500; margin-inline-start: 4px; color: var(--ui-text-highlighted); }
@media (max-width: 560px) {
  .iv-chips { width: 100%; }
  .iv-chips span { flex: 1; text-align: center; }
  .iv-chips b { display: block; margin: 0; }
}
#invoice-lines { display: grid; grid-template-rows: 0fr; opacity: 0; transition: grid-template-rows .2s ease, opacity .17s ease; }
#invoice-lines.expanded { grid-template-rows: 1fr; opacity: 1; }
#invoice-lines > div { min-height: 0; overflow: hidden; }
.iv-breakdown { max-height: 8.25rem; overflow-y: auto; scrollbar-gutter: stable; margin-top: 8px; }
.iv-breakdown > div { display: grid; grid-template-columns: 1.4fr 1fr 1fr; gap: 8px; font-size: 12px; padding-block: 5px; overflow-wrap: anywhere; }
.iv-breakdown span:not(:first-child) { text-align: end; }
.iv-line-head { position: sticky; top: 0; color: var(--ui-text-muted); background: var(--ui-bg); }
@media (max-width: 560px) {
  .iv-amount { padding: 12px; }
  .iv-amount-grid { grid-template-columns: minmax(0, 1fr); gap: 10px; }
  .iv-available { gap: 4px 10px; }
  .iv-available strong { font-size: 14px; }
  .iv-orders-toggle { margin-top: 9px; padding-top: 8px; }
  .iv-breakdown > div { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
  .iv-breakdown span:first-child { grid-column: 1 / -1; }
  .iv-breakdown span:nth-child(2) { text-align: start; }
  .iv-line-head span:first-child { display: none; }
}
@media (prefers-reduced-motion: reduce) { #invoice-lines, .iv-fill, .iv-orders-toggle button { transition: none; } }
</style>
