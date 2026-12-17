<script setup lang="ts">
import { computed, onActivated, onDeactivated } from 'vue'
import { useEventBus } from '@vueuse/core'
import { invoicesAPI, type AdminInvoiceOrder } from '@/api/invoices'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTimeToMinute } from '@/utils/format'
import InvoiceListState from './InvoiceListState.vue'
import { invoiceAmountKeys, useInvoiceAmountText } from './invoiceAmountText'
import { useInvoiceI18n } from './messages'
import { money, useInvoicePage } from './useInvoicePage'

const { t: copyText, locale } = useInvoiceI18n()
const amountText = useInvoiceAmountText()
const filterOptions = computed(() => [
  { value: 'all', label: copyText('all') },
  { value: 'eligible', label: copyText('available') },
  { value: 'ineligible', label: copyText('unavailable') }
])
const { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh } =
  useInvoicePage<AdminInvoiceOrder, 'all' | 'eligible' | 'ineligible'>('all', (query, scope) =>
    invoicesAPI.adminOrders(scope === 'all' ? query : { ...query, eligible: scope === 'eligible' }))

// Review in the other tab or the notification dialog can change the current balance.
let active = true
onDeactivated(() => { active = false })
onActivated(() => {
  if (!active) void refresh()
  active = true
})
useEventBus<number>('sources-invoice-reviewed').on(() => {
  if (active) void refresh()
})

const rows = computed(() => items.value.map(order => {
  const available = order.eligible && order.remaining_cents !== 0
  const partial = available && order.remaining_cents != null && order.remaining_cents < order.paid_cents
  const state = !order.eligible ? copyText(order.reason || 'unavailable')
    : partial ? amountText.value.partial : available ? copyText('available') : amountText.value.exhausted
  const format = (cents?: number) => cents == null ? '—' : money(cents, order.currency)
  return {
    order, available, partial, state,
    date: formatDateTimeToMinute(order.created_at, locale.value),
    paid: format(order.paid_cents), issued: format(order.issued_cents), pending: format(order.pending_cents),
    remaining: format(order.eligible ? order.remaining_cents : 0)
  }
}))
</script>

<template>
  <div class="iv-tools">
    <SearchInput v-model="search" :placeholder="amountText.search" @search="find" />
    <Select v-model="filter" class="iv-filter" :options="filterOptions"
      :searchable="false" :aria-label="amountText.eligibility" />
    <button type="button" class="btn btn-secondary size-9 shrink-0 p-0" :disabled="loading"
      :aria-label="copyText('refresh')" :title="copyText('refresh')" @click="refresh">
      <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': loading }" aria-hidden="true" />
    </button>
  </div>
  <section class="iv-panel iv-list" :aria-label="amountText.orders" :aria-busy="loading">
    <table class="iv-table iv-admin-orders" :aria-label="amountText.orders">
      <colgroup>
        <col style="width: 20%" /><col style="width: 22%" />
        <col v-for="key in invoiceAmountKeys" :key="key" />
      </colgroup>
      <thead>
        <tr>
          <th scope="col">{{ copyText('orderNo') }}</th>
          <th scope="col">{{ amountText.user }}</th>
          <th v-for="key in invoiceAmountKeys" :key="key" scope="col" class="iv-right">{{ amountText[key] }}</th>
        </tr>
      </thead>
      <tbody v-if="!failed">
        <tr v-for="row in rows" :key="row.order.id">
          <td>
            <strong>{{ row.order.order_no || '#' + row.order.id }}</strong>
            <small>{{ row.date }}</small>
          </td>
          <td>
            <span>{{ row.order.user_email || '#' + row.order.user_id }}</span>
            <small class="iv-state" :class="{ 'iv-good': row.available, 'iv-partial': row.partial }">{{ row.state }}</small>
          </td>
          <td v-for="key in invoiceAmountKeys" :key="key" class="iv-right">
            <span class="iv-mobile text-xs text-muted">{{ amountText[key] }}</span>
            <span class="iv-value" :title="row[key]">{{ row[key] }}</span>
          </td>
        </tr>
      </tbody>
    </table>
    <InvoiceListState v-if="failed || !items.length" :pending="!ready" :failed="failed"
      :title="copyText('noOrders')" @retry="refresh" />
    <Pagination v-if="total && !failed" v-model:page="page" v-model:page-size="pageSize" :total="total" />
  </section>
</template>

<style scoped src="./adminInvoiceOrders.css"></style>
