<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import SourcesAdminRefreshButton from '@/components/admin/SourcesAdminRefreshButton.vue'
import DataTable from '@/components/common/DataTable.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatDateTime } from '@/utils/format'
import { listConnections, type ConnectionPage, type ConnectionQuery, type Outcome } from './api'
import ConnectionDetailDrawer from './ConnectionDetailDrawer.vue'
import { actualCost, duration, outcomeClass, useDiagnosticText } from './messages'
import { diagnosticRequestId } from './requestId'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const { t: diagText, locale } = useDiagnosticText()
const pageSize = Math.min(50, getPersistedPageSize())
const periods = computed(() => [1, 6, 24, 72, 168].map(value => ({
  value,
  label: value === 1 ? diagText('hour') : value > 24 ? diagText('days', { n: value / 24 }) : diagText('hours', { n: value })
})))
const options = [
  { key: 'upstream', name: 'upstream_request_id', label: 'upstreamOnly' },
  { key: 'zero', name: 'zero_output', label: 'zeroSignal' },
  { key: 'errors', name: 'errors_only', label: 'errorSignal' }
] as const
const columns = computed(() => [
  { key: 'request', label: diagText('request') },
  { key: 'model', label: diagText('modelAccount') },
  { key: 'outcome', label: diagText('outcome') },
  { key: 'signals', label: diagText('signals') },
  { key: 'latency', label: diagText('latency') },
  { key: 'cost', label: diagText('cost') },
  { key: 'actions', label: t('common.actions') }
])

function defaults(id = '') {
  return { id, account: '', hours: id ? 168 : 24, upstream: false, zero: false, errors: false }
}
const filters = ref(defaults())
const validation = ref('')
// Pagination and refresh use the last submitted filters, never a partially edited form.
const query = shallowRef<ConnectionQuery>()
const result = shallowRef<ConnectionPage>()
const selected = ref<string>()
const loading = ref(false)
const failure = ref('')
const table = ref<InstanceType<typeof DataTable>>()
const resultsTop = ref<HTMLElement>()
const page = computed(() => query.value?.page ?? 1)
const atLimit = computed(() => page.value >= 20)
let request: AbortController | undefined

async function load(params: ConnectionQuery, openUnique = false) {
  request?.abort()
  const current = new AbortController()
  request = current
  selected.value = undefined
  const refresh = params === query.value
  const paginating = query.value && query.value.page !== params.page
  if (!refresh) result.value = undefined
  query.value = params
  failure.value = ''
  loading.value = true
  try {
    const data = await listConnections(params, current.signal)
    if (current.signal.aborted) return
    result.value = data
    if (openUnique && !data.truncated && !data.has_more && data.items.length === 1) {
      selected.value = data.items[0].id
    }
  } catch (error) {
    if (current.signal.aborted) return
    const badRequest = (error as { status?: number })?.status === 400
    failure.value = result.value ? 'refreshFailed' : badRequest ? 'invalidQuery' : 'loadFailed'
  } finally {
    if (!current.signal.aborted) loading.value = false
  }
  if (refresh) return
  await nextTick()
  if (current.signal.aborted) return
  const wrapper = table.value?.tableWrapperEl
  if (wrapper) wrapper.scrollTop = 0
  if (paginating && !selected.value && window.innerWidth < 1024) {
    resultsTop.value?.scrollIntoView({ block: 'start', behavior: 'instant' })
  }
}

function search() {
  const draft = filters.value
  const id = diagnosticRequestId(draft.id)
  const account = draft.account.trim()
  if ((draft.id.trim() || draft.upstream) && !id) {
    validation.value = 'invalidId'
    return
  }
  if (account && (!/^[1-9]\d*$/.test(account) || !Number.isSafeInteger(Number(account)))) {
    validation.value = 'invalidAccount'
    return
  }
  validation.value = ''
  const params: ConnectionQuery = { page: 1, page_size: pageSize, hours: draft.hours }
  if (id) params[draft.upstream ? 'upstream_request_id' : 'request_id'] = id
  if (account) params.account_id = Number(account)
  if (draft.zero) params.zero_output = true
  if (draft.errors) params.errors_only = true
  void load(params, !!id)
}

function changePage(delta: number) {
  if (!query.value || loading.value) return
  void load({ ...query.value, page: page.value + delta })
}

function refresh() {
  if (query.value) void load(query.value)
}

// Consume a lookup from Ops. Keep manually entered filters out of browser history.
let clearingLink = false
watch(() => route.query.request_id, value => {
  if (clearingLink && value === undefined) return
  if (route.path !== '/admin/connections') return
  const id = diagnosticRequestId(value)
  filters.value = defaults(id)
  if (value !== undefined && !id) {
    request?.abort()
    selected.value = undefined
    query.value = undefined
    result.value = undefined
    loading.value = false
    failure.value = ''
    validation.value = 'invalidId'
    return
  }
  search()
}, { immediate: true })

async function submit(clear = false) {
  if (clear) filters.value = defaults()
  search()
  if (!validation.value && route.query.request_id !== undefined) {
    clearingLink = true
    try {
      await router.replace({ query: { ...route.query, request_id: undefined } })
    } finally {
      clearingLink = false
    }
  }
}

onBeforeUnmount(() => request?.abort())
</script>

<template>
  <AppLayout>
    <TablePageLayout class="diagnostics-page">
      <template #filters>
        <h1 class="mb-3 text-lg font-semibold text-highlighted lg:hidden">{{ t('nav.requestDiagnostics') }}</h1>
        <form class="console-toolbar card space-y-3 p-4" autocomplete="off" @submit.prevent="submit()">
          <div class="flex flex-wrap items-center gap-3">
            <label class="relative min-w-0 basis-full sm:flex-1 sm:basis-48">
              <Icon name="search" size="md" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted" aria-hidden="true" />
              <input v-model="filters.id" name="request_id" class="input pl-10" spellcheck="false"
                :aria-label="diagText('idSearch')" :placeholder="diagText('idSearch')" :aria-invalid="validation === 'invalidId'" />
            </label>
            <input v-model="filters.account" name="account_id" inputmode="numeric" class="input min-w-24 flex-1 sm:min-w-28 sm:max-w-32"
              :placeholder="diagText('account')" :aria-label="diagText('account')" :aria-invalid="validation === 'invalidAccount'" />
            <Select v-model="filters.hours" :options="periods" :searchable="false" :aria-label="diagText('period')" class="w-36" />
            <div class="flex w-full items-center gap-2 sm:w-auto">
              <button type="submit" class="btn btn-primary flex-1 sm:flex-none">{{ diagText('search') }}</button>
              <button type="button" class="btn btn-secondary flex-1 sm:flex-none" @click="submit(true)">{{ t('common.reset') }}</button>
              <SourcesAdminRefreshButton v-if="query" class="min-w-9" :loading="loading" @refresh="refresh" />
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm text-toned">
            <label v-for="option in options" :key="option.key" class="inline-flex cursor-pointer items-center gap-2">
              <input v-model="filters[option.key]" type="checkbox" :name="option.name" class="size-4 accent-primary" />
              {{ diagText(option.label) }}
            </label>
          </div>
          <p v-if="validation" class="text-sm text-error" role="alert">{{ diagText(validation) }}</p>
          <p class="text-xs leading-5 text-muted">{{ diagText('scope') }} {{ diagText('signalNote') }}</p>
        </form>
      </template>

      <template #table>
        <div ref="resultsTop" class="scroll-mt-20" />
        <SourcesAdminLoadError v-if="failure" :message="diagText(failure)" @retry="refresh" />
        <DataTable v-if="query && (!failure || result)" ref="table" row-key="id" :columns="columns"
          :loading="loading && !result" :data="result?.items ?? []" :expandable-actions="false">
          <template #cell-request="{ row }">
            <time class="block tabular-nums" :datetime="row.created_at">{{ formatDateTime(row.created_at, undefined, locale) }}</time>
            <code class="mt-1 block max-w-40 truncate text-xs text-muted 2xl:max-w-56" :title="row.request_id">{{ row.request_id || '—' }}</code>
          </template>
          <template #cell-model="{ row }">
            <span class="block max-w-32 truncate font-medium 2xl:max-w-48" :title="row.model">{{ row.model || '—' }}</span>
            <span class="mt-1 block text-xs text-muted">{{ row.account_id == null ? '—' : '#' + row.account_id }}</span>
          </template>
          <template #cell-outcome="{ row }">
            <span :class="['badge', outcomeClass[row.outcome as Outcome]]">{{ diagText('status.' + row.outcome) }}</span>
            <span class="mt-1 block text-xs text-muted">HTTP {{ row.status_code ?? '—' }}</span>
          </template>
          <template #cell-signals="{ row }">
            <div class="flex flex-col items-end gap-1 md:items-start">
              <span v-if="row.has_error" class="badge badge-warning">{{ diagText('errorSignal') }}</span>
              <span v-if="row.zero_output === true" class="badge badge-gray">{{ diagText('zeroSignal') }}</span>
              <span v-if="!row.has_error && row.zero_output !== true" class="text-muted">—</span>
            </div>
          </template>
          <template #cell-latency="{ row }">
            <div class="tabular-nums">{{ duration(row.total_ms) }}</div>
            <div class="mt-1 text-xs text-muted tabular-nums">{{ duration(row.first_token_ms) }}</div>
          </template>
          <template #cell-cost="{ row }">
            <span class="tabular-nums">{{ actualCost(row) }}</span>
            <span v-if="row.billing_type" class="mt-1 block text-xs text-muted">{{ diagText(row.billing_type) }}</span>
          </template>
          <template #cell-actions="{ row }">
            <button type="button" class="btn btn-secondary btn-sm min-h-10 w-full md:min-h-8 md:w-auto" @click="selected = row.id">
              {{ diagText('details') }} <Icon name="chevronRight" size="xs" aria-hidden="true" />
            </button>
          </template>
          <template #empty>
            <div class="mx-auto max-w-sm space-y-2 text-center" role="status">
              <p class="font-medium text-default">{{ diagText('empty') }}</p>
              <p class="text-sm text-muted">{{ diagText('emptyHint') }}</p>
            </div>
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <div class="flex flex-wrap items-center justify-between gap-3 text-sm text-toned">
          <p v-if="result?.truncated || (atLimit && result?.has_more)" class="text-xs text-amber-700 dark:text-amber-300" role="status">
            {{ diagText('truncated') }}
          </p>
          <nav v-if="query" class="ml-auto flex flex-wrap items-center gap-3">
            <span class="tabular-nums" aria-live="polite">{{ diagText('page', { page }) }}</span>
            <button class="btn btn-secondary" :disabled="loading || page <= 1" @click="changePage(-1)">{{ t('pagination.previous') }}</button>
            <button class="btn btn-secondary" :disabled="loading || atLimit || !result?.has_more" @click="changePage(1)">{{ t('pagination.next') }}</button>
          </nav>
        </div>
      </template>
    </TablePageLayout>
    <ConnectionDetailDrawer :id="selected" @close="selected = undefined" />
  </AppLayout>
</template>

<style scoped>
@media (min-width: 768px) and (max-width: 1279px) {
  .diagnostics-page :deep(:is(th, td)) { padding-inline: 0.5rem; }
}
@media (min-width: 1024px) and (max-height: 640px) {
  .diagnostics-page { min-height: 34rem; }
}
</style>
