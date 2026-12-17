<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { invoicesAPI, type InvoiceOrderPage, type Order } from '@/api/invoices'
import Select from '@/components/common/Select.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import InvoiceListState from './InvoiceListState.vue'
import Icon from '@/components/icons/Icon.vue'
import { getLocale } from '@/i18n'
import { useAppStore } from '@/stores/app'
import { formatCurrency, formatDateTimeToMinute } from '@/utils/format'
import InvoiceMinimum from './InvoiceMinimum.vue'
import InvoicePreview from './InvoicePreview.vue'
import { useInvoiceOrdersText } from './invoiceOrdersText'
import { useInvoiceI18n } from './messages'
import { validMinimumCents } from './policy/rules'
import { money, useInvoicePage } from './useInvoicePage'

const app = useAppStore()
const maxOrders = 100
const amounts = ['paid', 'issued', 'pending', 'remaining'] as const
const { t: copyText, locale } = useInvoiceI18n()
const labels = useInvoiceOrdersText()
const filterOptions = computed(() => [
  { value: 'eligible', label: copyText('eligible') },
  { value: 'all', label: copyText('all') }
])
const minimum = ref<number>()
const { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh } =
  useInvoicePage<Order, 'eligible' | 'all', InvoiceOrderPage>('eligible',
    (query, scope) => invoicesAPI.orders(scope === 'eligible' ? { ...query, eligible: true } : query),
    data => { minimum.value = validMinimumCents(data.minimum_amount_cents) ? data.minimum_amount_cents : undefined })
const preview = ref(false)
const selected = reactive(new Map<number, Order>())
const orders = computed(() => [...selected.values()])
const currency = computed(() => orders.value[0]?.currency)

function remaining(order: Order) {
  if (!order.eligible) return 0
  // Older responses only carried the principal. An explicit zero is final.
  return Math.max(0, order.remaining_cents ?? order.paid_cents)
}

// Keep the last cent even when the principal is close to the safe integer limit.
const cny = computed(() => new Intl.NumberFormat(getLocale(), { style: 'currency', currency: 'CNY' }))
function displayAmount(cents: number | bigint | undefined, unit = 'CNY') {
  if (cents == null) return '—'
  if (unit !== 'CNY' || cents < 0) return money(Number(cents), unit)
  const value = BigInt(cents)
  const fraction = String(value % 100n).padStart(2, '0')
  return cny.value.formatToParts(value / 100n).map(part => part.type === 'fraction' ? fraction : part.value).join('')
}

const totalCents = computed(() => orders.value.reduce((n, o) => n + BigInt(remaining(o)), 0n))
const sum = computed(() => displayAmount(totalCents.value, currency.value))
const insufficient = computed(() => !!minimum.value && totalCents.value < minimum.value)
const selectable = computed(() => {
  const unit = currency.value ?? items.value.find(o => remaining(o) > 0)?.currency
  return items.value.filter(o => remaining(o) > 0 && o.currency === unit)
})
const checked = computed(() => selectable.value.filter(o => selected.has(o.id)).length)
const all = computed(() => checked.value > 0 && checked.value === selectable.value.length)

watch(items, rows => {
  for (const row of rows) {
    if (!selected.has(row.id)) continue
    if (remaining(row) > 0 && row.currency === currency.value) selected.set(row.id, row)
    else selected.delete(row.id)
  }
})

function blocked(order: Order) {
  if (!order.eligible) return copyText(order.reason || 'unavailable')
  if (!remaining(order)) return labels.value.exhausted
  return currency.value && currency.value !== order.currency ? copyText('mismatch') : ''
}

const rows = computed(() => items.value.map(order => {
  const reason = blocked(order)
  const left = remaining(order)
  const partial = !reason && left < order.paid_cents
  const format = (cents?: number) => displayAmount(cents, order.currency)
  return {
    order, reason, partial,
    state: reason || (partial ? labels.value.partial : copyText('available')),
    date: formatDateTimeToMinute(order.created_at, locale.value),
    bonus: order.bonus > 0 ? `${labels.value.bonus} ${formatCurrency(order.bonus, 'CNY')}` : '',
    paid: format(order.paid_cents), issued: format(order.issued_cents),
    pending: format(order.pending_cents), remaining: format(left)
  }
}))

function toggle(order: Order) {
  if (loading.value || failed.value || blocked(order)) return
  if (selected.has(order.id)) selected.delete(order.id)
  else if (selected.size < maxOrders) selected.set(order.id, order)
  else app.showError(copyText('limit'))
}

function toggleAll(event: Event) {
  if (loading.value || failed.value) return
  const remove = all.value
  if (!remove && selected.size + selectable.value.length - checked.value > maxOrders) {
    // Native checkboxes clear the mixed state before the change event.
    const box = event.currentTarget as HTMLInputElement
    box.checked = false
    box.indeterminate = checked.value > 0
    app.showError(copyText('limit'))
    return
  }
  for (const order of selectable.value) {
    if (remove) selected.delete(order.id)
    else selected.set(order.id, order)
  }
}

function submitted() {
  preview.value = false
  selected.clear()
  void refresh()
}
</script>

<template>
  <div class="iv-tools">
    <SearchInput v-model="search" :placeholder="labels.search" :title="copyText('orderSearch')" @search="find" />
    <Select v-model="filter" class="iv-filter" :options="filterOptions"
      :searchable="false" :aria-label="copyText('status')" />
    <button class="btn btn-secondary size-9 shrink-0 p-0" :disabled="loading" :aria-label="copyText('refresh')"
      :title="copyText('refresh')" @click="refresh">
      <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': loading }" aria-hidden="true" />
    </button>
    <p class="iv-hint">{{ labels.hint }}</p>
  </div>
  <section class="iv-panel iv-list" :aria-label="copyText('orders')" :aria-busy="loading">
    <div class="iv-batch">
      <div class="min-w-0">
        <div class="iv-selection">
          <input type="checkbox" :aria-label="copyText('selectAll')" :title="copyText('selectAll')"
            :checked="all" :indeterminate="checked > 0 && !all"
            :disabled="loading || failed || !selectable.length" @change="toggleAll" />
          <span>{{ copyText('selected', { count: selected.size }) }}</span>
          <button class="iv-link" :class="{ invisible: !selected.size }" :disabled="!selected.size || loading" @click="selected.clear()">
            {{ copyText('clear') }}
          </button>
        </div>
        <InvoiceMinimum v-if="minimum" :minimum="minimum" :amount="selected.size ? totalCents : undefined">
          <span>{{ copyText('combineOrders') }}</span>
        </InvoiceMinimum>
      </div>
      <div class="iv-sum">
        <span class="text-muted">{{ labels.total }}</span>
        <strong aria-live="polite" :title="sum">
          <template v-for="(part, i) in sum.split(/(?<=,)/)" :key="i"><wbr v-if="i" />{{ part }}</template>
        </strong>
        <button class="btn btn-primary" :disabled="!selected.size || insufficient || loading || failed"
          :title="!selected.size ? labels.selectFirst : undefined" @click="preview = true">
          {{ copyText('apply') }}
        </button>
      </div>
    </div>
    <table class="iv-table iv-orders" :aria-label="copyText('orders')">
      <colgroup>
        <col style="width: 42px" /><col />
        <col style="width: 17%" /><col style="width: 14%" /><col style="width: 14%" />
        <col style="width: 17%" /><col style="width: 16%" />
      </colgroup>
      <thead>
        <tr>
          <th scope="col" :aria-label="copyText('selectAll')"></th><th scope="col">{{ copyText('orderNo') }}</th>
          <th v-for="key in amounts" :key="key" scope="col" class="iv-right">{{ labels[key] }}</th>
          <th scope="col">{{ copyText('status') }}</th>
        </tr>
      </thead>
      <tbody v-if="!failed">
        <tr v-for="row in rows" :key="row.order.id" :class="{
          'iv-selected': selected.has(row.order.id), 'iv-selectable': !loading && !row.reason, 'iv-blocked': row.reason
        }"
          @click="toggle(row.order)">
          <td>
            <input type="checkbox" :aria-label="row.order.order_no" :title="row.state" :checked="selected.has(row.order.id)"
              :disabled="loading || !!row.reason" @click.stop
              @change="toggle(row.order); ($event.target as HTMLInputElement).checked = selected.has(row.order.id)" />
          </td>
          <td>
            <strong :title="row.order.order_no">{{ row.order.order_no }}</strong>
            <small :title="row.date">{{ row.date }}</small>
          </td>
          <td v-for="key in amounts" :key="key" class="iv-right iv-amount" :class="'iv-' + key">
            <span class="iv-mobile">{{ labels[key] }}</span>
            <span class="iv-value" :title="row[key]">
              <template v-for="(part, i) in row[key].split(/(?<=,)/)" :key="i"><wbr v-if="i" />{{ part }}</template>
            </span>
            <small v-if="key === 'paid' && row.bonus" :title="row.bonus">{{ row.bonus }}</small>
          </td>
          <td>
            <span class="iv-state" :class="{ 'iv-good': !row.reason, 'iv-partial': row.partial }" :title="row.state">
              {{ row.state }}
            </span>
          </td>
        </tr>
      </tbody>
    </table>
    <InvoiceListState v-if="failed || !items.length" :pending="!ready" :failed="failed"
      :title="copyText('noOrders')" @retry="refresh" />
    <Pagination v-if="total && !failed" v-model:page="page" v-model:page-size="pageSize" :total="total" />
  </section>
  <InvoicePreview v-model:show="preview" :orders="orders" :sum="sum" @minimum="minimum = $event"
    @submitted="submitted" @reselect="selected.clear(); refresh()" />
</template>

<style scoped>
.iv-hint { white-space: normal; text-align: end; }
@container invoices (max-width: 540px) {
  .iv-filter :deep(.select-trigger) { padding-inline: 6px; gap: 4px; }
}
.iv-batch {
  height: auto;
  min-height: 62px;
  padding-block: 8px;
  grid-template-columns: minmax(0, 1fr) minmax(0, min(44%, 400px));
}
.iv-sum { grid-template-columns: minmax(0, 1fr) auto; gap: 2px 14px; text-align: right; }
.iv-sum span { font-size: 12px; line-height: 18px; }
.iv-sum button { grid-area: 1 / 2 / 3; }
.iv-sum strong, .iv-value, .iv-orders .iv-state, .iv-amount small {
  white-space: normal;
  text-wrap: balance;
  overflow-wrap: anywhere;
  overflow: visible;
}
.iv-sum strong { line-height: 20px; }
.iv-value { display: block; }
.iv-remaining .iv-value { font-size: 14px; font-weight: 600; color: var(--ui-text-highlighted); }
.iv-orders :is(td, th):last-child { padding-left: clamp(14px, 2cqi, 24px); }
.iv-orders .iv-state { display: inline-flex; align-items: center; line-height: 17px; }
.iv-state::before { flex: none; }
.iv-state.iv-partial::before { background: var(--ui-primary); }
.iv-orders .iv-blocked { cursor: not-allowed; }
.iv-blocked .iv-value, .iv-blocked strong { color: var(--ui-text-muted); }
.iv-orders tbody tr.iv-selected:hover { background: color-mix(in srgb, var(--ui-primary) 10%, var(--ui-bg)); }
.iv-orders tr:has(:focus-visible) { outline: 2px solid var(--ui-primary); outline-offset: -2px; }
@media (prefers-reduced-motion: no-preference) {
  .iv-orders tbody tr { transition: background-color var(--su-transition); }
}

@container invoices (max-width: 780px) {
  .iv-orders, .iv-orders tbody { display: block; }
  .iv-orders thead, .iv-orders colgroup { display: none; }
  .iv-orders tr {
    display: grid;
    height: auto;
    grid-template-columns: 16px repeat(4, minmax(0, 1fr));
    grid-template-rows: auto auto;
    grid-template-areas: "check identity identity state state" ". paid issued pending remaining";
    align-items: start;
    gap: 10px;
    padding: 12px 14px;
  }
  .iv-orders tr + tr { border-top: 1px solid var(--ui-border); }
  .iv-table.iv-orders tbody tr > td { padding: 0; min-width: 0; height: auto; border: 0; }
  .iv-orders td:first-child { grid-area: check; margin-top: 2px; }
  .iv-orders td:nth-child(2) { grid-area: identity; }
  .iv-orders td.iv-paid { grid-area: paid; }
  .iv-orders td.iv-issued { grid-area: issued; }
  .iv-orders td.iv-pending { grid-area: pending; }
  .iv-orders td.iv-remaining { grid-area: remaining; }
  .iv-orders td:last-child { grid-area: state; text-align: right; }
  .iv-orders td.iv-amount { text-align: left; font-size: 13px; }
  .iv-orders td.iv-remaining { text-align: right; }
  .iv-amount .iv-mobile { display: block; color: var(--ui-text-muted); font-size: 12px; }
}
@container invoices (max-width: 640px) {
  .iv-batch {
    height: auto;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto minmax(42px, auto);
    padding: 10px 14px;
    gap: 8px;
  }
  .iv-selection { grid-template-columns: 16px minmax(0, 1fr) auto; }
  .iv-sum { column-gap: 8px; text-align: left; }
  .iv-sum strong { text-align: left; font-size: 16px; }
}
@container invoices (max-width: 480px) {
  .iv-orders tr {
    grid-template-columns: 16px minmax(0, 1fr) minmax(0, 43%);
    grid-template-areas: "check identity state" ". paid issued" ". pending remaining";
    grid-template-rows: repeat(3, auto);
  }
  .iv-orders td.iv-issued { text-align: right; }
}
@container invoices (max-width: 460px) {
  .iv-sum { grid-template-rows: 18px 32px; }
  .iv-sum strong { font-size: 14px; line-height: 16px; }
  .iv-sum button { font-size: 13px; padding-inline: 10px; }
}
</style>
