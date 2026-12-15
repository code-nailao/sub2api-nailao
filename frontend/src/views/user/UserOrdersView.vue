<template>
  <AppLayout>
    <div class="orders-workspace mx-auto max-w-4xl">
      <OrdersSummary />
      <div class="mt-6 flex flex-wrap items-center justify-between gap-3 border-b border-default pb-3">
        <div class="tabs max-w-full rounded-[var(--su-panel-radius)]" role="group" :aria-label="t('payment.orders.title')">
          <button v-for="key in historyTabs" :key="key" type="button" :aria-pressed="tab === key"
            class="tab rounded-[var(--su-control-radius)] px-2 sm:px-3 sm:py-1" :class="{ 'tab-active': tab === key }"
            @click="tab = key">{{ t(`payment.orders.${key}`) }}</button>
        </div>
        <div class="console-toolbar ml-auto flex items-center gap-2" :class="{ 'w-full sm:w-auto': tab === 'payments' }">
          <Select v-if="tab === 'payments'" v-model="currentFilter" :options="statusFilters" class="min-w-0 flex-1 sm:w-44 sm:flex-none" :aria-label="t('payment.orders.status')" @change="handlePageChange(1)" />
          <button type="button" @click="refreshHistory" :disabled="tab === 'payments' && loading" class="btn btn-secondary size-[var(--su-control-height)] shrink-0 p-0" :aria-label="t('common.refresh')" :title="t('common.refresh')">
            <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': loading && tab === 'payments' }" aria-hidden="true" />
          </button>
        </div>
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
          v-if="pagination.total > 0 && !failed"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </section>
      <KeepAlive>
        <RedemptionRecords v-if="tab === 'redemptions'" ref="redemptions" class="orders-panel" />
      </KeepAlive>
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
import { ref, reactive, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import { useAppStore } from '@/stores'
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
const historyTabs = ['payments', 'redemptions'] as const
const tab = ref<typeof historyTabs[number]>('payments')
const redemptions = ref<InstanceType<typeof RedemptionRecords>>()
const failed = ref(false)
let orderRequest = 0
const appStore = useAppStore()

const loading = ref(false)
const actionLoading = ref(false)
const orders = ref<PaymentOrder[]>([])
const refundEligibleProviders = ref<Set<string>>(new Set())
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
  else void fetchOrders()
}

async function fetchOrders() {
  const request = ++orderRequest
  failed.value = false
  loading.value = true
  try {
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
    if (request === orderRequest) loading.value = false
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

onMounted(() => { fetchOrders(); loadRefundEligibility() })
</script>
