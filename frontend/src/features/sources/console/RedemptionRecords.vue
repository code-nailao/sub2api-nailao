<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { redeemAPI, type RedeemHistoryItem } from '@/api/redeem'
import { formatDateTime } from '@/utils/format'
import Icon from '@/components/icons/Icon.vue'
import Pagination from '@/components/common/Pagination.vue'
import { isInvoiceEntry, useRedeemHistoryDisplay } from './useRedeemHistoryDisplay'

const emit = defineEmits<{ ready: [] }>()
const { t } = useI18n()
const { getHistoryItemTitle, formatHistoryValue, isAdminAdjustment, getHistoryColor } = useRedeemHistoryDisplay()
const items = ref<RedeemHistoryItem[]>([])
const total = ref(0)
const page = ref(1)
const size = ref(20)
const loading = ref(false)
const failed = ref(false)
let request = 0
async function load(next = page.value, pageSize = size.value) {
  const current = ++request
  loading.value = true
  failed.value = false
  page.value = next
  size.value = pageSize
  try {
    const result = await redeemAPI.getHistory(next, pageSize)
    if (request !== current) return
    items.value = result.items
    total.value = result.total
  } catch {
    if (current === request) failed.value = true
  } finally {
    if (current === request) {
      loading.value = false
      emit('ready')
    }
  }
}
defineExpose({ load, loading, total: computed(() => failed.value ? undefined : total.value) })
onMounted(() => load())
</script>

<template>
  <div :aria-busy="loading" data-test="redeem-history">
    <p v-if="loading && !items.length" class="record-message">{{ t('common.loading') }}</p>
    <p v-else-if="failed" role="alert" class="record-message">{{ t('redeem.historyLoadFailed') }}</p>
    <p v-else-if="!items.length" class="record-message">{{ t('redeem.historyWillAppear') }}</p>
    <template v-else>
      <ul>
        <li v-for="item in items" :key="item.id" class="record-row">
          <Icon v-if="isInvoiceEntry(item.type)" name="document" size="md" class="shrink-0" :class="getHistoryColor(item)" />
          <Icon v-else name="gift" size="md" class="shrink-0 text-violet-500 dark:text-violet-400" />
          <div class="min-w-0 flex-1">
            <p class="text-sm font-medium [overflow-wrap:anywhere]">{{ getHistoryItemTitle(item) }}</p>
            <p class="record-meta">
              <span v-if="isAdminAdjustment(item.type)">{{ t('redeem.adminAdjustment') }}</span>
              <span v-else-if="!isInvoiceEntry(item.type) && item.code" class="font-mono">{{ item.code.slice(0, 8) }}…</span>
              <time>{{ formatDateTime(item.used_at) }}</time>
            </p>
          </div>
          <span class="max-w-[45%] break-words text-right text-sm font-semibold tabular-nums"
            :class="isInvoiceEntry(item.type) && getHistoryColor(item)">{{ formatHistoryValue(item) }}</span>
        </li>
      </ul>
      <Pagination class="order-pagination" v-if="total" :page="page" :total="total" :page-size="size" @update:page="load" @update:page-size="load(1, $event)" />
    </template>
  </div>
</template>
