<script setup lang="ts">
import { computed, nextTick, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { formatDateLocalInput, formatDateTimeToMinute } from '@/utils/format'
import { getConfiguredTablePageSizeOptions } from '@/utils/tablePreferences'
import { decimalAmount } from '../balances/presentation'
import MetricGrid from '../console/metrics/MetricGrid.vue'
import MetricCell from '../console/metrics/MetricCell.vue'
import {
  billingTypes, getBilling, maxPageSize, validBillingRange,
  type BillingData, type BillingItem, type BillingType, type Direction
} from './api'
import { useBillingI18n } from './messages'

const { t } = useI18n()
const { t: billText, locale } = useBillingI18n()
const app = useAppStore()
const auth = useAuthStore()
const directions: Direction[] = ['all', 'income', 'expense']
const types = computed(() => [
  { value: 'all', label: billText('allTypes') },
  ...billingTypes.map(value => ({ value, label: billText(`types.${value}`) }))
])

function defaultRange() {
  const end = new Date()
  const start = new Date(end)
  start.setDate(start.getDate() - 29)
  return { start_date: formatDateLocalInput(start), end_date: formatDateLocalInput(end) }
}

const range = ref(defaultRange())
const type = ref<BillingType | 'all'>('all')
const direction = ref<Direction>('all')
const selectedDirection = ref<Direction>('all')
const cache = new Map<Direction, BillingData>()
const emit = defineEmits<{ ready: [] }>()
let pageSize = Math.min(getPersistedPageSize(), maxPageSize)
// The shared pagination menu reads site-wide options that may exceed this endpoint's limit.
const sizes = [...new Set(getConfiguredTablePageSizeOptions().map(size => Math.min(size, maxPageSize)))]
const sizeOptions = computed(() => sizes.map(value => ({
  value, label: t('pagination.perPage') + ' ' + value
})))
const result = shallowRef<BillingData>()
const loading = ref(false)
const failure = shallowRef<{ page: number; size: number; scroll: boolean }>()
const toolbar = ref<HTMLElement>()
let current: AbortController | undefined

function applyRange({ startDate, endDate }: { startDate: string; endDate: string }) {
  if (!validBillingRange(startDate, endDate)) {
    app.showError(billText('invalidRange'))
    return
  }
  range.value = { start_date: startDate, end_date: endDate }
}

function reset() {
  range.value = defaultRange()
  type.value = 'all'
  direction.value = 'all'
}

async function load(page: number, scroll = false, size = pageSize) {
  current?.abort()
  const controller = new AbortController()
  current = controller
  loading.value = true
  failure.value = undefined
  try {
    const requested = direction.value
    const data = await getBilling({
      ...range.value, type: type.value, direction: direction.value, page, page_size: size
    }, controller.signal)
    if (controller.signal.aborted) return
    const lastPage = Math.max(1, data.pages)
    if (page > lastPage) return load(lastPage, scroll, size)
    pageSize = data.page_size
    result.value = data
    selectedDirection.value = requested
    if (page === 1) cache.set(requested, data)
  } catch {
    if (!controller.signal.aborted) {
      failure.value = { page, size, scroll }
    }
    return
  } finally {
    if (!controller.signal.aborted) {
      loading.value = false
      emit('ready')
    }
  }
  if (scroll) {
    await nextTick()
    if (!controller.signal.aborted) toolbar.value?.scrollIntoView?.({ block: 'start', behavior: 'instant' })
  }
}

function retry() {
  if (failure.value) void load(failure.value.page, failure.value.scroll, failure.value.size)
}

function changeSize(value: unknown) {
  if (typeof value === 'number' && sizes.includes(value) && value !== result.value?.page_size) {
    cache.clear()
    void load(1, true, value)
  }
}

// Keep the committed selection, totals and rows together until the next response.
// A cached first page can be painted immediately while it revalidates.
watch([range, type, direction], ([dates, kind, next], previous) => {
  if (dates !== previous[0] || kind !== previous[1]) {
    cache.clear()
    result.value = undefined
  }
  const hit = cache.get(next)
  if (hit) result.value = hit
  if (hit || !result.value) selectedDirection.value = next
  void load(1)
}, { immediate: true })

function selectDirection(next: Direction) {
  if (direction.value === next && failure.value) retry()
  else direction.value = next
}

function refresh() {
  cache.clear()
  void load(result.value?.page ?? 1)
}
defineExpose({ refresh, loading, total: computed(() => result.value?.total) })
onScopeDispose(() => current?.abort())

function money(value?: string, signed = false) {
  const exact = decimalAmount(value ?? '')
  if (exact === '—') return exact
  const [whole, decimals] = exact.replace(/^-/, '').replace(/,/g, '').split('.')
  const cents = BigInt(whole + decimals.slice(0, 2)) + (Number(decimals[2] ?? '0') >= 5 ? 1n : 0n)
  const digits = cents.toString().padStart(3, '0')
  const amount = decimalAmount((exact.startsWith('-') && cents > 0n ? '-' : '') +
    digits.slice(0, -2) + '.' + digits.slice(-2))
  if (amount.startsWith('-')) return '-$' + amount.slice(1)
  return (signed && amount !== '0.00' ? '+$' : '$') + amount
}

function validId(value?: number): value is number {
  return value != null && Number.isSafeInteger(value) && value > 0
}

function related(item: BillingItem) {
  if (auth.isSimpleMode) return
  const settings = app.cachedPublicSettings
  const payment = resolveFeatureFlag(settings, FeatureFlags.payment)
  switch (item.type) {
    case 'usage':
      return { to: { path: '/usage', query: { date: item.date } }, label: billText('viewUsage') }
    case 'invoice_fee':
    case 'invoice_refund':
      if (!payment || settings?.invoice_mode === 'disabled') return
      if (!validId(item.invoice_id)) return { to: '/invoices/records', label: t('nav.invoiceRecords') }
      return { to: { path: '/invoices/records', query: { invoice: String(item.invoice_id) } }, label: billText('viewInvoice') }
    case 'affiliate':
      if (resolveFeatureFlag(settings, FeatureFlags.affiliate)) return { to: '/affiliate', label: t('nav.affiliate') }
      return
    case 'redeem':
      return { to: '/redeem', label: billText('redeemHistory') }
    case 'bonus':
    case 'payment':
    case 'refund':
      if (payment && (item.type !== 'bonus' || validId(item.order_id))) {
        const to = validId(item.order_id) ? { path: '/orders', query: { order: String(item.order_id) } } : '/orders'
        return { to, label: t('nav.myOrders') }
      }
  }
}

const rows = computed(() => result.value?.items.map(item => ({
  item,
  link: related(item),
  amount: money(item.amount, true)
})))
</script>

<template>
    <section class="billing space-y-4 text-sm" :aria-label="t('nav.balanceHistory')">
      <div ref="toolbar" class="console-toolbar scroll-mt-20">
        <div class="tabs rounded-[var(--su-panel-radius)]" role="group" :aria-label="billText('direction')">
          <button v-for="key in directions" :key="key" type="button" class="tab flex-auto rounded-[var(--su-control-radius)] px-2 py-1.5 sm:px-3"
            :class="{ 'tab-active': selectedDirection === key }" :aria-pressed="selectedDirection === key"
            :data-pending="loading && direction === key && direction !== selectedDirection || undefined"
            @click="selectDirection(key)">{{ billText(key) }}</button>
        </div>
        <Select v-model="type" class="billing-type min-w-0" :aria-label="billText('type')" :options="types" :searchable="false" />
        <DateRangePicker class="billing-date min-w-0" :start-date="range.start_date" :end-date="range.end_date" @change="applyRange" />
      </div>

      <MetricGrid compact :columns="3" :aria-busy="loading">
        <MetricCell :label="billText('incomeTotal')" :value="money(result?.summary.income)" tone="success" />
        <MetricCell :label="billText('expenseTotal')" :value="money(result?.summary.expense)" />
        <MetricCell :label="billText('net')" :value="money(result?.summary.net, true)" />
      </MetricGrid>

      <div class="flex min-h-5 flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[13px] text-muted">
        <p v-if="failure && !failure.scroll && result" role="alert" class="text-error">
          {{ billText('stale') }}
          <button type="button" class="ml-1 underline" @click="retry">{{ billText('retry') }}</button>
        </p>
        <p v-else>{{ billText('scope') }}</p>
        <span class="tabular-nums">{{ range.start_date }} – {{ range.end_date }}</span>
      </div>

      <div class="card flex min-h-80 flex-col overflow-clip" :aria-busy="loading">
        <EmptyState v-if="failure && !result" class="my-auto" role="alert" :title="billText('failed')"
          :action-text="billText('retry')" :action-icon="false" @action="retry" />
        <div v-else-if="!result" class="console-placeholder my-auto text-center text-muted" role="status">
          {{ t('common.loading') }}
        </div>
        <EmptyState v-else-if="!rows?.length" class="my-auto" :title="billText('empty')"
          :action-text="billText('reset')" :action-icon="false" @action="reset" />
        <template v-else>
          <ul class="divide-y divide-default">
            <li v-for="{ item, amount, link } in rows" :key="item.id" class="billing-row">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span class="font-medium text-highlighted">{{ billText(`types.${item.type}`) }}</span>
                  <span v-if="item.type === 'usage'" class="text-xs text-muted">{{ billText('daily') }}</span>
                </div>
                <div class="mt-1 flex flex-wrap gap-x-3 text-[13px] text-muted tabular-nums">
                  <template v-if="item.type === 'usage'">
                    <time :datetime="item.date">{{ item.date }}</time>
                    <span v-if="item.requests != null">{{ billText('requests', { count: item.requests }, item.requests) }}</span>
                  </template>
                  <template v-else>
                    <time :datetime="item.occurred_at">{{ formatDateTimeToMinute(item.occurred_at, locale) }}</time>
                    <span v-if="validId(item.order_id)">{{ billText('order', { id: item.order_id }) }}</span>
                    <span v-if="validId(item.invoice_id)">{{ billText('invoice', { id: item.invoice_id }) }}</span>
                  </template>
                </div>
              </div>
              <span :title="decimalAmount(item.amount)" class="billing-amount text-right font-semibold tabular-nums"
                :class="amount.startsWith('+') ? 'text-emerald-700 dark:text-emerald-400' : 'text-highlighted'">{{ amount }}</span>
              <RouterLink v-if="link" :to="link.to" class="billing-link inline-flex items-center gap-1 text-[13px] text-muted hover:text-highlighted hover:underline">
                {{ link.label }}<Icon name="chevronRight" size="xs" aria-hidden="true" />
              </RouterLink>
            </li>
          </ul>
          <div class="mt-auto flex flex-wrap items-center gap-2 border-t border-default px-3 py-3 sm:px-5">
            <p v-if="failure?.scroll" class="w-full text-error" role="alert">
              {{ billText('pageFailed', { page: failure.page }) }}
              <button type="button" class="ml-1 underline" @click="retry">{{ billText('retry') }}</button>
            </p>
            <Pagination class="billing-pages min-w-0 flex-1"
              :total="result.total" :page="result.page" :page-size="result.page_size"
              :show-page-size-selector="false" @update:page="load($event, true)" />
            <Select v-if="sizes.length > 1" :model-value="result.page_size" class="hidden w-36 sm:block" :options="sizeOptions"
              @update:model-value="changeSize"
              :aria-label="t('pagination.perPage')" :searchable="false" />
          </div>
        </template>
      </div>
    </section>
</template>

<style scoped>
.billing { container: billing / inline-size; }
.console-toolbar {
  display: grid;
  grid-template-columns: auto 1fr 12rem auto;
  align-items: center;
  gap: .5rem;
}
.billing-type { grid-column: 3; }
.billing .tab { transition-property: color, background-color, box-shadow; }
.billing .tab[data-pending] { color: var(--ui-primary); }
.billing-pages { padding: 0; border: 0; background: transparent; }
.billing-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 32%) 9rem;
  align-items: center;
  gap: .75rem;
  padding: .875rem 1.25rem;
  overflow-wrap: anywhere;
}
.billing-link { grid-column: 3; justify-self: end; min-height: 2rem; }
@container metric (width < 13rem) {
  .billing :deep(.metric-value) { font-size: clamp(.8125rem, 10cqi, 1.0625rem); }
}
@container billing (width < 24rem) {
  .billing :deep(.metric-cell) { padding-inline: .625rem; }
  .billing-amount { font-size: .8125rem; }
}
@container billing (width < 48rem) {
  .console-toolbar { grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr); }
  .tabs { grid-column: 1 / 3; }
  .billing-type { grid-row: 2; grid-column: 1; }
  .billing-date { grid-row: 2; grid-column: 2 / -1; }
  .billing-date :deep(.date-picker-trigger) { width: 100%; justify-content: space-between; min-width: 0; }
  .billing-date :deep(.date-picker-value) { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
}
@container billing (width < 40rem) {
  .billing-row { grid-template-columns: minmax(0, 1fr) minmax(0, 44%); gap: 0 .5rem; padding: .75rem; }
  .billing-row > div { grid-row: 1 / 3; }
  .billing-amount { align-self: start; }
  .billing-link { grid-column: 2; min-height: 1.5rem; }
}
</style>
