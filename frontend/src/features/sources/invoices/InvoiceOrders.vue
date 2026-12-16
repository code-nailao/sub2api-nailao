<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { invoicesAPI, type Order } from '@/api/invoices'
import EmptyState from '@/components/common/EmptyState.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import InvoicePreview from './InvoicePreview.vue'
import { useInvoiceI18n } from './messages'
import { money, useInvoicePage } from './useInvoicePage'

const app = useAppStore()
const maxOrders = 100
const { t: copyText, locale } = useInvoiceI18n()
const { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh } =
  useInvoicePage('eligible' as 'eligible' | 'all', (query, scope) =>
    invoicesAPI.orders(scope === 'eligible' ? { ...query, eligible: true } : query))
const preview = ref(false)
const selected = reactive(new Map<number, Order>())
const orders = computed(() => [...selected.values()])
const currency = computed(() => orders.value[0]?.currency)
const sum = computed(() => money(orders.value.reduce((n, o) => n + o.paid_cents, 0), currency.value))
const selectable = computed(() => {
  const unit = currency.value ?? items.value.find(o => o.eligible)?.currency
  return items.value.filter(o => o.eligible && o.currency === unit)
})
const checked = computed(() => selectable.value.filter(o => selected.has(o.id)).length)
const all = computed(() => checked.value > 0 && checked.value === selectable.value.length)

watch(items, rows => {
  for (const row of rows) {
    if (!selected.has(row.id)) continue
    if (row.eligible && row.currency === currency.value) selected.set(row.id, row)
    else selected.delete(row.id)
  }
})

function blocked(order: Order) {
  if (!order.eligible) return order.reason || 'unavailable'
  return currency.value && currency.value !== order.currency ? 'mismatch' : ''
}

function toggle(order: Order) {
  if (loading.value || failed.value || blocked(order)) return
  if (selected.has(order.id)) selected.delete(order.id)
  else if (selected.size < maxOrders) selected.set(order.id, order)
  else app.showError(copyText('limit'))
}

function toggleAll() {
  const remove = all.value
  if (!remove && selected.size + selectable.value.length - checked.value > maxOrders) {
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
    <SearchInput v-model="search" :placeholder="copyText('orderSearch')" @search="find" />
    <select v-model="filter" class="input" :aria-label="copyText('status')">
      <option value="eligible">{{ copyText('eligible') }}</option>
      <option value="all">{{ copyText('all') }}</option>
    </select>
    <button class="btn btn-secondary size-9 shrink-0 p-0" :disabled="loading" :aria-label="copyText('refresh')" @click="refresh">
      <Icon name="refresh" size="sm" aria-hidden="true" />
    </button>
    <p class="iv-hint">{{ copyText('hint') }}</p>
  </div>
  <section class="iv-panel" :aria-label="copyText('orders')" :aria-busy="loading">
    <div class="iv-batch">
      <div class="iv-selection">
        <input type="checkbox" :aria-label="copyText('selectAll')" :checked="all" :indeterminate="checked > 0 && !all"
          :disabled="loading || failed || !selectable.length" @change="toggleAll(); ($event.target as HTMLInputElement).checked = all" />
        <span>{{ copyText('selected', { count: selected.size }) }}</span>
        <button class="iv-link" :class="{ invisible: !selected.size }" :disabled="!selected.size" @click="selected.clear()">
          {{ copyText('clear') }}
        </button>
      </div>
      <div class="iv-sum">
        <span class="text-muted">{{ copyText('total') }}</span>
        <strong aria-live="polite" :title="sum">{{ sum }}</strong>
        <button class="btn btn-primary" :disabled="!selected.size || loading || failed" @click="preview = true">
          {{ copyText('apply') }}
        </button>
      </div>
    </div>
    <table class="iv-table iv-orders" :aria-label="copyText('orders')">
      <colgroup>
        <col style="width: 42px" /><col style="width: 32%" /><col style="width: 20%" />
        <col style="width: 21%" /><col />
      </colgroup>
      <thead>
        <tr>
          <th scope="col"></th><th scope="col">{{ copyText('orderNo') }}</th>
          <th scope="col" class="iv-right">{{ copyText('bonus') }} · USD</th>
          <th scope="col" class="iv-right">{{ copyText('paid') }}</th><th scope="col">{{ copyText('status') }}</th>
        </tr>
      </thead>
      <tbody v-if="!ready && !failed" aria-hidden="true">
        <tr v-for="n in 6" :key="n">
          <td v-for="cell in 5" :key="cell"><Skeleton width="72%" height="14px" class="animate-none" /></td>
        </tr>
      </tbody>
      <tbody v-else-if="!failed">
        <tr v-for="order in items" :key="order.id" :class="{ 'iv-selected': selected.has(order.id), 'iv-selectable': !blocked(order) }"
          @click="toggle(order)">
          <td>
            <input type="checkbox" :aria-label="order.order_no" :checked="selected.has(order.id)"
              :disabled="loading || !!blocked(order)" @click.stop @change="toggle(order); ($event.target as HTMLInputElement).checked = selected.has(order.id)" />
          </td>
          <td>
            <strong :title="order.order_no">{{ order.order_no }}</strong>
            <small>{{ formatDateTimeToMinute(order.created_at, locale) }}</small>
          </td>
          <td class="iv-right text-muted">
            <template v-if="order.bonus > 0"><span class="iv-mobile">{{ copyText('bonus') }} · </span>{{ order.bonus.toFixed(2) }}<span class="iv-mobile"> USD</span></template>
            <span v-else aria-label="0">—</span>
          </td>
          <td class="iv-right"><strong>{{ money(order.paid_cents, order.currency) }}</strong></td>
          <td>
            <span class="iv-state" :class="{ 'iv-good': !blocked(order) }" :title="copyText(blocked(order) || 'available')">
              {{ copyText(blocked(order) || 'available') }}
            </span>
          </td>
        </tr>
      </tbody>
    </table>
    <EmptyState v-if="failed" :title="copyText('loadError')" :action-text="copyText('retry')" :action-icon="false" @action="refresh" />
    <EmptyState v-else-if="ready && !items.length" :title="copyText('noOrders')" />
    <Pagination v-if="total && !failed" v-model:page="page" v-model:page-size="pageSize" :total="total" />
  </section>
  <InvoicePreview v-model:show="preview" :orders="orders" :sum="sum" @submitted="submitted" />
</template>
