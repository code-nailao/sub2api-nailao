<script setup lang="ts">
import { computed, nextTick, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import type { AffiliateInvitee, PaginatedResponse } from '@/types'
import { formatDateTime } from '@/utils/format'
import { decimalAmount } from '../balances/presentation'
import { getRebateRecords, sources, statuses, type RebateRecord } from './api'

const props = defineProps<{ invitee: AffiliateInvitee | null }>()
const emit = defineEmits<{ clear: [] }>()
const { t } = useI18n()

const start = ref('')
const end = ref('')
const source = ref<RebateRecord['source_type'] | ''>('')
const status = ref<RebateRecord['status'] | ''>('')
const size = ref(getPersistedPageSize())
const result = shallowRef<PaginatedResponse<RebateRecord>>()
const failedPage = ref<number>()
const loading = ref(false)
const toolbar = ref<HTMLElement>()
let current: AbortController | undefined

const statusOptions = computed(() => [
  { value: '', label: t('affiliate.records.allStatuses') },
  ...statuses.filter(key => !props.invitee || key === 'frozen' || key === 'credited')
    .map(value => ({ value, label: t(`affiliate.records.statuses.${value}`) }))
])
const sourceOptions = computed(() => [
  { value: '', label: t('affiliate.records.allSources') },
  ...sources.filter(key => !props.invitee || key === 'order' || key === 'unknown')
    .map(value => ({ value, label: t(`affiliate.records.sources.${value}`) }))
])

function reset() {
  start.value = end.value = source.value = status.value = ''
  emit('clear')
}

async function load(page: number, scroll = false): Promise<void> {
  current?.abort()
  current = new AbortController()
  const { signal } = current
  loading.value = true
  failedPage.value = undefined
  try {
    const data = await getRebateRecords({
      page, page_size: size.value,
      source_user_id: props.invitee?.user_id,
      source_type: source.value || undefined,
      status: status.value || undefined,
      start_at: start.value || undefined,
      end_at: end.value || undefined,
    }, signal)
    if (signal.aborted) return
    if (page > 1 && page > data.pages) return load(Math.max(1, data.pages), scroll)
    result.value = data
    if (scroll) {
      await nextTick()
      if (!signal.aborted) toolbar.value?.scrollIntoView?.({ block: 'start' })
    }
  } catch {
    if (!signal.aborted) failedPage.value = page
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

watch([() => props.invitee?.user_id, start, end, source, status, size], () => {
  result.value = undefined
  void load(1)
}, { immediate: true })
onScopeDispose(() => current?.abort())
defineExpose({ refresh: () => void load(1) })

function isOutflow(row: RebateRecord) {
  return row.source_type === 'transfer' || row.source_type === 'withdraw'
}

function amount(row: RebateRecord) {
  const value = decimalAmount(row.amount)
  if (value === '—') return value
  const negative = isOutflow(row) || value.startsWith('-')
  return (negative ? '−$' : '+$') + value.replace(/^-/, '')
}
</script>

<template>
  <section ref="toolbar" class="mt-4 min-w-0 scroll-mt-20 space-y-3 text-sm" :aria-label="t('affiliate.records.title')" :aria-busy="loading">
    <div v-if="invitee" class="flex flex-wrap items-center gap-2">
      <span class="break-all font-medium text-highlighted">
        {{ t('affiliate.records.invitee') }} · {{ invitee.email || invitee.username || '—' }}
      </span>
      <button type="button" class="btn btn-secondary btn-sm" @click="emit('clear')">
        {{ t('affiliate.records.clearInvitee') }}
        <Icon name="x" size="sm" aria-hidden="true" />
      </button>
    </div>
    <div class="console-toolbar flex flex-wrap items-center gap-2">
      <DateRangePicker v-model:start-date="start" v-model:end-date="end" class="max-w-full" />
      <Select v-model="status" :options="statusOptions" :aria-label="t('common.status')" class="min-w-32 flex-1 sm:w-40 sm:flex-none" />
      <Select v-model="source" :options="sourceOptions" :aria-label="t('affiliate.records.source')" class="min-w-36 flex-1 sm:w-48 sm:flex-none" />
      <button v-if="invitee || start || end || status || source" type="button" class="btn btn-secondary" @click="reset">
        {{ t('common.reset') }}
      </button>
      <button type="button" class="btn btn-secondary ml-auto size-[var(--su-control-height)] shrink-0 p-0"
        :disabled="loading" :aria-label="t('common.refresh')" :title="t('common.refresh')" @click="load(result?.page ?? 1)">
        <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': loading }" aria-hidden="true" />
      </button>
    </div>
    <p class="flex flex-wrap justify-between gap-1 text-xs text-muted">
      <span>{{ t('affiliate.records.hint') }}</span>
      <span v-if="start || end" class="tabular-nums">{{ start || '…' }} – {{ end || '…' }}</span>
    </p>
    <div v-if="failedPage" role="alert" class="flex flex-wrap items-center gap-2 text-error">
      {{ result ? t('affiliate.records.stale') : t('affiliate.records.failed') }}
      <button type="button" class="underline" @click="load(failedPage)">{{ t('common.tryAgain') }}</button>
    </div>
    <p v-else-if="!result" class="console-placeholder py-8 text-center text-muted" role="status">{{ t('common.loading') }}</p>
    <template v-if="result">
      <p v-if="!result.items.length" class="py-8 text-center text-muted">{{ t('affiliate.records.empty') }}</p>
      <template v-else>
        <ul class="divide-y divide-default">
          <li v-for="(row, index) in result.items" :key="index"
            class="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-1 py-3 md:grid-cols-[1fr_1fr_1fr_9rem] md:items-center">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-medium text-highlighted">{{ t(`affiliate.records.sources.${row.source_type}`) }}</span>
              <span class="rounded bg-muted px-1.5 py-0.5 text-xs" :class="row.status === 'frozen' ? 'text-warning' : 'text-toned'">
                {{ t(`affiliate.records.statuses.${row.status}`) }}
              </span>
            </div>
            <span class="break-all text-muted">
              {{ isOutflow(row) ? '—' : row.invitee_email || row.invitee_username || t('affiliate.records.unattributed') }}
            </span>
            <div class="col-span-2 text-xs tabular-nums text-muted md:col-span-1">
              <time :datetime="row.created_at">{{ formatDateTime(row.created_at) }}</time>
              <p v-if="row.frozen_until">{{ t('affiliate.records.release', { time: formatDateTime(row.frozen_until) }) }}</p>
            </div>
            <span class="col-start-2 row-span-2 row-start-1 max-w-36 self-center break-all text-right font-semibold tabular-nums md:col-start-4 md:row-span-1 md:row-start-1"
              :class="isOutflow(row) ? 'text-highlighted' : 'text-emerald-700 dark:text-emerald-400'">
              {{ amount(row) }}
            </span>
          </li>
        </ul>
        <Pagination :total="result.total" :page="result.page" :page-size="result.page_size"
          @update:page="load($event, true)" @update:page-size="size = $event" />
      </template>
    </template>
  </section>
</template>
