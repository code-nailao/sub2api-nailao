<template>
  <AppLayout>
    <div ref="workspace" class="orders-workspace mx-auto max-w-4xl" :style="{ minHeight }">
      <OrdersSummary />
      <div class="history-header mt-6 border-b border-default pb-3" :aria-busy="requested !== tab">
        <div class="tabs rounded-[var(--su-panel-radius)]" role="group" :aria-label="t('payment.orders.title')">
          <button v-for="key in historyTabs" :key="key" type="button" :aria-pressed="tab === key"
            class="tab rounded-[var(--su-control-radius)]" :class="{ 'tab-active': tab === key }"
            :data-pending="requested === key && requested !== tab || undefined"
            @click="selectTab(key)">{{ key === 'billing' ? t('nav.balanceHistory') : t(`payment.orders.${key}`) }}</button>
        </div>
        <div v-show="tab === 'payments'" class="history-filter console-toolbar">
          <button v-if="linkedOrder" class="btn btn-secondary w-full text-sm" type="button"
            @click="router.replace({ query: { ...route.query, order: undefined } })">
            {{ t('payment.orders.orderId') }} #{{ linkedOrder }} · {{ t('common.reset') }}
          </button>
          <Select v-else v-model="currentFilter" :options="statusFilters" class="w-full min-w-0" :aria-label="t('payment.orders.status')" @change="handlePageChange(1)" />
        </div>
        <span v-if="tab !== 'payments' && recordCount != null" class="history-count text-sm tabular-nums text-muted">
          {{ t('payment.orders.recordCount', { count: recordCount }, recordCount) }}
        </span>
        <button type="button" @click="refreshHistory" :disabled="refreshing" class="btn btn-secondary history-refresh size-[var(--su-control-height)] p-0" :aria-label="t('common.refresh')" :title="t('common.refresh')">
          <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': refreshing }" aria-hidden="true" />
        </button>
      </div>
      <section v-show="tab === 'payments'" class="orders-panel" :aria-label="t('payment.orders.payments')">
        <PaymentRecords :orders="orders" :loading="loading" :failed="failed">
          <template #actions="{ row }">
            <div class="flex items-center gap-2 empty:hidden">
              <UButton v-if="row.status === 'PENDING'" color="warning" variant="ghost" size="sm" class="text-amber-800 dark:text-amber-300" @click="handleCancel(row.id)">
                <Icon name="x" size="sm" aria-hidden="true" />
                <span>{{ t('payment.orders.cancel') }}</span>
              </UButton>
              <UButton v-if="canRequestRefund(row)" color="neutral" variant="ghost" size="sm" @click="openRefundDialog(row)">
                <Icon name="dollar" size="sm" aria-hidden="true" />
                <span>{{ t('payment.orders.requestRefund') }}</span>
              </UButton>
            </div>
          </template>
        </PaymentRecords>
        <Pagination class="order-pagination"
          v-if="!linkedOrder && pagination.total > 0 && !failed"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </section>
      <RedemptionRecords v-if="visited.redemptions" v-show="tab === 'redemptions'"
        ref="redemptions" class="orders-panel" @ready="ready('redemptions')" />
      <BillingView v-if="visited.billing" v-show="tab === 'billing'"
        ref="billing" class="orders-panel pt-4" @ready="ready('billing')" />
    </div>

    <!-- Cancel Confirm Dialog -->
    <BaseDialog :show="!!cancelTargetId" :title="t('payment.orders.cancel')" width="narrow" @close="cancelTargetId = null">
      <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('payment.confirmCancel') }}</p>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="cancelTargetId = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-danger" :disabled="actionLoading" @click="confirmCancel">{{ actionLoading ? t('common.processing') : t('payment.orders.cancel') }}</button>
        </div>
      </template>
    </BaseDialog>

    <!-- Refund Dialog -->
    <BaseDialog :show="!!refundTarget" :title="t('payment.orders.requestRefund')" @close="refundTarget = null">
      <div v-if="refundTarget" class="space-y-4">
        <div class="rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
          <div class="flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.orderId') }}</span>
            <span class="font-mono text-gray-900 dark:text-white">#{{ refundTarget.id }}</span>
          </div>
          <div class="mt-2 flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.amount') }}</span>
            <span class="text-gray-900 dark:text-white">${{ refundTarget.amount.toFixed(2) }}</span>
          </div>
        </div>
        <div>
          <label for="order-refund-reason" class="input-label">{{ t('payment.refundReason') }}</label>
          <UTextarea id="order-refund-reason" v-model="refundReason" :rows="3" class="w-full" :placeholder="t('payment.refundReasonPlaceholder')" />
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="refundTarget = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="actionLoading || !refundReason.trim()" @click="confirmRefund">{{ actionLoading ? t('common.processing') : t('payment.orders.requestRefund') }}</button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import { useAppStore, useAuthStore } from '@/stores'
import BillingView from '@/features/sources/billing/BillingView.vue'
import { paymentAPI } from '@/api/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import type { PaymentOrder } from '@/types/payment'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import OrdersSummary from '@/features/sources/console/OrdersSummary.vue'
import PaymentRecords from '@/features/sources/console/PaymentRecords.vue'
import RedemptionRecords from '@/features/sources/console/RedemptionRecords.vue'

const { t } = useI18n()
const redemptions = ref<InstanceType<typeof RedemptionRecords>>()
const failed = ref(false)
let orderRequest = 0
const appStore = useAppStore()

const loading = ref(false)
const actionLoading = ref(false)
const orders = ref<PaymentOrder[]>([])
const refundEligibleProviders = ref<Set<string>>(new Set())
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
type HistoryTab = 'payments' | 'redemptions' | 'billing'
const historyTabs = computed<HistoryTab[]>(() => {
  if (auth.isSimpleMode) return ['payments']
  return appStore.cachedPublicSettings?.payment_enabled === false
    ? ['redemptions', 'billing']
    : ['payments', 'redemptions', 'billing']
})
const initialTab: HistoryTab = route.path === '/billing' ? 'billing' : 'payments'
const tab = ref<HistoryTab>(initialTab)
const requested = ref<HistoryTab>(initialTab)
const billing = ref<InstanceType<typeof BillingView>>()
const visited = reactive({ payments: false, redemptions: false, billing: false })
const loaded = new Set<HistoryTab>()
const recordCount = computed(() => tab.value === 'redemptions' ? redemptions.value?.total : billing.value?.total)
const workspace = ref<HTMLElement>()
const minHeight = ref<string>()

// A shorter history can put the current scroll position beyond the end of the
// document. Reserve just the visible space before Vue hides the outgoing rows.
watch(tab, () => {
  const root = workspace.value
  if (!root?.parentElement || window.scrollY <= 0) {
    minHeight.value = undefined
    return
  }
  const padding = parseFloat(getComputedStyle(root.parentElement).paddingBottom) || 0
  const top = root.getBoundingClientRect().top
  minHeight.value = Math.ceil(window.innerHeight - top - padding) + 'px'
})
useEventListener(window, 'scroll', () => {
  if (minHeight.value && window.scrollY <= 0) minHeight.value = undefined
}, { passive: true })

const refreshing = computed(() => tab.value === 'billing' ? billing.value?.loading
  : tab.value === 'redemptions' ? redemptions.value?.loading : loading.value)

// Only swap visible panels once the destination has a complete page or error.
// Keep visited panels mounted so returning does not restart requests or pagination.
function ready(key: HistoryTab) {
  loaded.add(key)
  if (requested.value === key) tab.value = key
}
function selectTab(key: HistoryTab) {
  requested.value = key
  if (loaded.has(key)) tab.value = key
  if (visited[key]) return
  visited[key] = true
  if (key === 'payments') {
    void fetchOrders()
    void loadRefundEligibility()
  }
}
const linkedOrder = computed(() => {
  const raw = route.query.order
  return typeof raw === 'string' && /^[1-9]\d*$/.test(raw) && Number.isSafeInteger(Number(raw)) ? Number(raw) : null
})
const currentFilter = ref('')
const cancelTargetId = ref<number | null>(null)
const refundTarget = ref<PaymentOrder | null>(null)
const refundReason = ref('')
const pagination = reactive({ page: 1, page_size: 20, total: 0 })

const statusFilters = computed(() => [
  { value: '', label: t('payment.orders.allStatus') },
  { value: 'PENDING', label: t('payment.status.pending') },
  { value: 'COMPLETED', label: t('payment.status.completed') },
  { value: 'CANCELLED', label: t('payment.status.cancelled') },
  { value: 'EXPIRED', label: t('payment.status.expired') },
  { value: 'PAYMENT_REVIEW', label: t('payment.status.payment_review') },
  { value: 'FAILED', label: t('payment.status.failed') },
  { value: 'REFUNDED', label: t('payment.status.refunded') },
])

function refreshHistory() {
  if (tab.value === 'redemptions') void redemptions.value?.load()
  else if (tab.value === 'billing') billing.value?.refresh()
  else void fetchOrders()
}

async function fetchOrders() {
  const request = ++orderRequest
  failed.value = false
  loading.value = true
  try {
    if (linkedOrder.value) {
      const { data } = await paymentAPI.getOrder(linkedOrder.value)
      if (request !== orderRequest) return
      orders.value = [data]
      pagination.total = 1
      return
    }
    const res = await paymentAPI.getMyOrders({
      page: pagination.page,
      page_size: pagination.page_size,
      status: currentFilter.value || undefined,
    })
    if (request !== orderRequest) return
    orders.value = res.data.items || []
    pagination.total = res.data.total || 0
  } catch (err: unknown) {
    if (request !== orderRequest) return
    failed.value = true
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    if (request === orderRequest) {
      loading.value = false
      ready('payments')
    }
  }
}

function handlePageChange(page: number) { pagination.page = page; fetchOrders() }
function handlePageSizeChange(size: number) { pagination.page_size = size; pagination.page = 1; fetchOrders() }

function handleCancel(orderId: number) { cancelTargetId.value = orderId }

async function confirmCancel() {
  if (!cancelTargetId.value) return
  actionLoading.value = true
  try {
    await paymentAPI.cancelOrder(cancelTargetId.value)
    appStore.showSuccess(t('common.success'))
    cancelTargetId.value = null
    await fetchOrders()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    actionLoading.value = false
  }
}

function openRefundDialog(order: PaymentOrder) { refundTarget.value = order; refundReason.value = '' }

async function confirmRefund() {
  if (!refundTarget.value || !refundReason.value.trim()) return
  actionLoading.value = true
  try {
    await paymentAPI.requestRefund(refundTarget.value.id, { reason: refundReason.value.trim() })
    appStore.showSuccess(t('common.success'))
    refundTarget.value = null
    refundReason.value = ''
    await fetchOrders()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    actionLoading.value = false
  }
}

function canRequestRefund(order: PaymentOrder): boolean {
  if (order.status !== 'COMPLETED') return false
  if (!order.provider_instance_id) return false
  return refundEligibleProviders.value.has(order.provider_instance_id)
}

async function loadRefundEligibility() {
  try {
    const res = await paymentAPI.getRefundEligibleProviders()
    refundEligibleProviders.value = new Set(res.data.provider_instance_ids || [])
  } catch { /* ignore — default to hiding refund button */ }
}

watch([() => route.path, linkedOrder], ([path, order], [, previous]) => {
  if (path === '/billing') {
    selectTab('billing')
  } else if (path === '/orders') {
    if (previous !== order) {
      loaded.delete('payments')
      currentFilter.value = ''
      pagination.page = 1
      orders.value = []
      if (visited.payments) void fetchOrders()
    }
    selectTab('payments')
  }
})
onMounted(() => selectTab(initialTab))
</script>

<style scoped>
/* Keep the content width stable when only one history needs a scrollbar. */
:global(html:has(.orders-workspace):not(:has(.nav-search[open]))) {
  scrollbar-width: thin;
  scrollbar-gutter: stable;
}
.orders-workspace { container: orders / inline-size; overflow-anchor: none; }
.history-count { display: none; }
.history-header {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 11rem auto;
  align-items: center;
  gap: .75rem;
}
.history-header .tabs { justify-self: start; }
.history-header .tab {
  padding: .375rem .75rem;
  transition-property: background-color, color, box-shadow;
  white-space: nowrap;
}
.history-header .tab[data-pending] { color: var(--ui-primary); }
.history-refresh { grid-column: 3; grid-row: 1; }

@container orders (width < 40rem) {
  .history-header { grid-template-columns: minmax(0, 1fr) auto; gap: .5rem; }
  .history-header .tabs { grid-column: 1 / -1; width: 100%; gap: 2px; }
  .history-header .tab { flex: 1; padding: .375rem .25rem; font-size: .8125rem; white-space: normal; }
  .history-refresh { grid-column: 2; grid-row: 2; }
  .history-filter, .history-count { grid-column: 1; grid-row: 2; min-width: 0; }
  .history-count { display: block; }
}
</style>
