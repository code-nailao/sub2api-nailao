<script setup lang="ts">
import UsageGroupBadge from '@/components/admin/usage/UsageGroupBadge.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { getAllIncludingInactive } from '@/api/admin/groups'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import SourcesAdminRefreshButton from '@/components/admin/SourcesAdminRefreshButton.vue'
import DataTable from '@/components/common/DataTable.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatDateTime } from '@/utils/format'
import { listConnections, type ConnectionPage, type ConnectionQuery } from './api'
import CollectionSettings from './CollectionSettings.vue'
import ConnectionDetailDrawer from './ConnectionDetailDrawer.vue'
import DiagnosticAccountFilter from './DiagnosticAccountFilter.vue'
import DiagnosticId from './DiagnosticId.vue'
import { actualCost, coverageLabel, duration, firstTiming, formatTokenCount, outcomeClass, totalTiming, useDiagnosticText } from './messages'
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
  { key: 'sampled', name: 'sampled_only', label: 'sampledOnly' },
  { key: 'slow', name: 'slow_only', label: 'slowOnly' },
  { key: 'zero', name: 'zero_output', label: 'zeroSignal' },
  { key: 'errors', name: 'errors_only', label: 'errorSignal' }
] as const
const columns = computed(() => [
  { key: 'request', label: diagText('request'), class: 'diagnostic-request' },
  { key: 'model', label: diagText('modelAccount'), class: 'diagnostic-model' },
  { key: 'group', label: diagText('actualGroup'), class: 'diagnostic-group' },
  { key: 'latency', label: diagText('latency'), class: 'diagnostic-latency' },
  { key: 'coverage', label: diagText('timingCoverage'), class: 'diagnostic-coverage' },
  { key: 'outcome', label: diagText('outcome'), class: 'diagnostic-outcome' },
  { key: 'cost', label: diagText('cost'), class: 'diagnostic-cost' },
  { key: 'actions', label: t('common.actions'), class: 'diagnostic-actions' }
])

function defaults(id = '', group: number | null = null) {
  return { id, group, account: '', accountName: '', hours: id ? 168 : 24, upstream: false, zero: false, errors: false, sampled: false, slow: false }
}

interface DiagnosticReturnState {
  filters: ReturnType<typeof defaults>
  query: ConnectionQuery
  selected: string
}

const filters = ref(defaults())
function positiveId(value: unknown) {
  if (typeof value !== 'string' || !/^[1-9]\d*$/.test(value)) return undefined
  const id = Number(value)
  return Number.isSafeInteger(id) ? id : undefined
}
const accountId = computed(() => positiveId(filters.value.account.trim()))
const groups = shallowRef<SelectOption[]>([])
const groupLoadFailed = ref(false)
const groupOptions = computed<SelectOption[]>(() => {
  const options = [{ value: null, label: diagText('allGroups') }, ...groups.value]
  const group = filters.value.group
  if (group != null && !groups.value.some(option => option.value === group)) {
    options.push({ value: group, label: '#' + group })
  }
  return options
})

async function loadGroups() {
  groupLoadFailed.value = false
  try {
    const catalog = await getAllIncludingInactive()
    groups.value = [...catalog]
      .sort((a, b) => a.sort_order - b.sort_order || a.id - b.id)
      .map(group => ({ value: group.id, label: group.name }))
  } catch {
    groupLoadFailed.value = true
  }
}

const validation = ref('')
const query = shallowRef<ConnectionQuery>()
const displayed = shallowRef<{ query: ConnectionQuery; data: ConnectionPage }>()
const result = computed(() => displayed.value?.data)
const rows = computed(() => result.value?.items.map(row => ({
  ...row,
  accountLabel: row.account_name?.trim() || (row.account_id != null ? '#' + row.account_id : ''),
  groupLabel: row.group_name?.trim() || (row.group_id != null ? '#' + row.group_id : ''),
  coverageLabel: coverageLabel(row),
  timings: [totalTiming(row), firstTiming(row)].filter(timing => timing != null),
  cost: actualCost(row, true)
})) ?? [])
const selected = ref<string>()
const settingsOpen = ref(false)
const filtersLocked = computed(() => !!selected.value || settingsOpen.value)
const loading = ref(false)
const failure = ref('')
const table = ref<InstanceType<typeof DataTable>>()
const resultsTop = ref<HTMLElement>()
const page = computed(() => displayed.value?.query.page ?? query.value?.page ?? 1)
const atLimit = computed(() => page.value >= 20)
const changingResults = computed(() => loading.value && displayed.value?.query !== query.value)
let request: AbortController | undefined

async function load(params: ConnectionQuery, openUnique = false, restoredSelection?: string) {
  request?.abort()
  const current = new AbortController()
  request = current
  const refresh = params === displayed.value?.query
  const paginating = displayed.value && displayed.value.query.page !== params.page
  if (!refresh) selected.value = restoredSelection
  query.value = params
  failure.value = ''
  loading.value = true
  try {
    const data = await listConnections(params, current.signal)
    if (current.signal.aborted) return
    displayed.value = { query: params, data }
    if (openUnique && !data.truncated && !data.has_more && data.items.length === 1) {
      selected.value = data.items[0].id
    }
  } catch (error) {
    if (current.signal.aborted) return
    const badRequest = (error as { status?: number })?.status === 400
    if (!refresh) displayed.value = undefined
    failure.value = refresh ? 'refreshFailed' : badRequest ? 'invalidQuery' : 'loadFailed'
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
  if ((draft.id.trim() || draft.upstream) && !id) {
    validation.value = 'invalidId'
    return
  }
  if (draft.account.trim() && accountId.value == null) {
    validation.value = Number.isNaN(Number(draft.account)) ? 'selectAccount' : 'invalidAccount'
    return
  }
  validation.value = ''
  const params: ConnectionQuery = { page: 1, page_size: pageSize, hours: draft.hours }
  if (id) params[draft.upstream ? 'upstream_request_id' : 'request_id'] = id
  if (accountId.value != null) params.account_id = accountId.value
  if (draft.group != null) params.group_id = draft.group
  if (draft.zero) params.zero_output = true
  if (draft.errors) params.errors_only = true
  if (draft.sampled) params.sampled_only = true
  if (draft.slow) params.slow_only = true
  void load(params, !!id)
}

function changePage(delta: number) {
  if (!query.value || loading.value) return
  void load({ ...query.value, page: page.value + delta })
}

function refresh() {
  if (query.value) void load(query.value)
}

function rememberUsageReturn() {
  if (!selected.value || !displayed.value) return
  const history = router.options.history
  // Save the current entry so Back can restore it without adding information to either URL.
  const diagnosticsUsageReturn = {
    query: { ...displayed.value.query },
    filters: {
      ...filters.value,
      // Only persist a validated identifier, not an arbitrary unsent draft.
      id: diagnosticRequestId(filters.value.id),
      account: accountId.value == null ? '' : String(accountId.value)
    },
    selected: selected.value
  }
  history.replace(route.fullPath, { ...history.state, diagnosticsUsageReturn })
}

function restoreUsageReturn(): boolean {
  const history = router.options.history
  const saved = history.state.diagnosticsUsageReturn as DiagnosticReturnState | undefined
  if (!saved) return false
  history.replace(route.fullPath, { ...history.state, diagnosticsUsageReturn: null })
  filters.value = { ...saved.filters }
  void load(saved.query, false, saved.selected)
  return true
}

// Submit handles its own search. Route changes from outside the form restore a fresh query.
let routeUpdate: { groupId?: string } | undefined
watch([() => route.query.request_id, () => route.query.group_id], ([requestId, rawGroupId]) => {
  if (route.path !== '/admin/connections') return
  if (routeUpdate && requestId === undefined && rawGroupId === routeUpdate.groupId) return
  const id = diagnosticRequestId(requestId)
  const group = positiveId(rawGroupId)
  filters.value = defaults(id, group)
  const invalid = requestId !== undefined && !id ? 'invalidId'
    : rawGroupId !== undefined && group == null ? 'invalidGroup' : ''
  if (invalid) {
    request?.abort()
    selected.value = undefined
    query.value = undefined
    displayed.value = undefined
    loading.value = false
    failure.value = ''
    validation.value = invalid
    return
  }
  search()
}, { immediate: !restoreUsageReturn() })

async function submit(clear = false) {
  if (clear) filters.value = defaults()
  search()
  if (validation.value) return
  const groupId = filters.value.group == null ? undefined : String(filters.value.group)
  if (!routeUpdate && route.query.request_id === undefined && route.query.group_id === groupId) return
  const update = { groupId }
  routeUpdate = update
  try {
    await router.replace({ query: { ...route.query, request_id: undefined, group_id: groupId } })
  } finally {
    if (routeUpdate === update) routeUpdate = undefined
  }
}

onMounted(loadGroups)
onBeforeUnmount(() => request?.abort())
</script>

<template>
  <AppLayout>
    <TablePageLayout class="diagnostics-page">
      <template #filters>
        <form class="console-toolbar card space-y-3 p-4" autocomplete="off" @submit.prevent="submit()">
          <div class="grid min-w-0 gap-3 lg:flex lg:items-start">
            <div class="flex items-center justify-between gap-3 lg:contents">
              <h1 class="text-lg font-semibold text-highlighted lg:hidden">{{ t('nav.requestDiagnostics') }}</h1>
              <button type="button" class="btn btn-secondary ml-auto shrink-0 lg:order-last" aria-haspopup="dialog" @click="settingsOpen = true">
                <Icon name="cog" size="sm" aria-hidden="true" /> {{ diagText('collectionSettings') }}
              </button>
            </div>
            <div class="flex min-w-0 flex-wrap items-center gap-2 lg:flex-1">
              <label class="relative min-w-0 basis-full sm:flex-1 sm:basis-44 xl:basis-40">
                <Icon name="search" size="md" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted" aria-hidden="true" />
                <input v-model="filters.id" name="request_id" class="input pl-10" spellcheck="false"
                  :aria-label="diagText('idSearch')" :placeholder="diagText('idSearch')" :aria-invalid="validation === 'invalidId'" />
              </label>
              <DiagnosticAccountFilter v-model="filters.account" v-model:name="filters.accountName"
                :invalid="validation === 'invalidAccount' || validation === 'selectAccount'" :disabled="filtersLocked"
                class="min-w-0 basis-full sm:flex-1 sm:basis-40 xl:basis-32" />
              <Select v-model="filters.hours" :options="periods" :searchable="false" :aria-label="diagText('period')"
                :key="'period-' + filtersLocked" :disabled="filtersLocked" class="min-w-0 flex-1 basis-28 sm:w-36 sm:flex-none" />
              <Select v-model="filters.group" :options="groupOptions" :placeholder="diagText('allGroups')" :aria-label="diagText('group')"
                :error="validation === 'invalidGroup'" :key="'group-' + filtersLocked" :disabled="filtersLocked"
                searchable class="min-w-0 flex-1 basis-28 sm:basis-40 xl:basis-36 xl:max-w-64" />
              <div class="flex w-full items-center gap-2 sm:w-auto">
                <button type="submit" class="btn btn-primary flex-1 sm:flex-none">{{ diagText('search') }}</button>
                <button type="button" class="btn btn-secondary flex-1 sm:flex-none" @click="submit(true)">{{ t('common.reset') }}</button>
                <SourcesAdminRefreshButton v-if="query" class="min-w-9" :loading="loading" @refresh="refresh" />
              </div>
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm text-toned">
            <label v-for="option in options" :key="option.key" class="inline-flex cursor-pointer items-center gap-2"
              :title="option.key === 'slow' ? diagText('slowFilterNote') : undefined">
              <input v-model="filters[option.key]" type="checkbox" :name="option.name" class="size-4 accent-primary"
                :aria-describedby="option.key === 'slow' ? 'diagnostics-slow-filter' : undefined" />
              {{ diagText(option.label) }}
            </label>
            <span id="diagnostics-slow-filter" class="sr-only">{{ diagText('slowFilterNote') }}</span>
          </div>
          <p v-if="validation" class="text-sm text-error" role="alert">{{ diagText(validation) }}</p>
          <div v-if="groupLoadFailed" class="flex items-baseline gap-2 text-xs text-toned">
            <p role="status">{{ diagText('groupLoadFailed') }}</p>
            <button type="button" class="font-medium text-primary hover:underline" @click="loadGroups">{{ t('admin.dashboard.retry') }}</button>
          </div>
          <p class="text-xs leading-5 text-muted">
            {{ diagText('scope') }}
            <template v-if="result?.retention_hours">{{ diagText('retention', { n: result.retention_hours }) }}</template>
            {{ diagText('sampleLimits') }}
          </p>
        </form>
      </template>

      <template #table>
        <div ref="resultsTop" class="scroll-mt-20" role="status">
          <span v-if="loading && result" class="sr-only">{{ t('common.loading') }}</span>
        </div>
        <SourcesAdminLoadError v-if="failure" :message="diagText(failure)" @retry="refresh" />
        <DataTable v-if="query && (!failure || result)" ref="table" row-key="id" :columns="columns"
          :loading="loading && !result" :data="rows" :expandable-actions="false">
          <template #cell-request="{ row }">
            <time class="block whitespace-normal tabular-nums" :datetime="row.created_at">{{ formatDateTime(row.created_at, undefined, locale) }}</time>
            <div v-if="row.request_id" class="max-w-40 text-muted md:max-w-full">
              <DiagnosticId :value="row.request_id" :label="diagText('requestId')" truncate />
            </div>
            <span v-if="row.cost != null" class="diagnostic-inline-cost text-xs tabular-nums text-muted" :title="diagText('cost')">{{ row.cost }}</span>
          </template>
          <template #cell-model="{ row }">
            <div class="diagnostic-cell">
              <span v-if="row.model" class="block max-w-32 truncate font-medium 2xl:max-w-48" :title="row.model">{{ row.model }}</span>
              <bdi v-if="row.accountLabel" :title="row.accountLabel"
                class="line-clamp-2 max-w-56 whitespace-normal text-xs leading-4 text-toned [overflow-wrap:anywhere] md:max-w-full">{{ row.accountLabel }}</bdi>
              <div v-if="row.input_tokens != null || row.output_tokens != null" role="group" :aria-label="diagText('tokenUsage')"
                class="flex flex-wrap justify-end gap-x-2 text-xs text-muted tabular-nums md:justify-start">
                <span v-if="row.input_tokens != null">{{ diagText('inputCount', { n: formatTokenCount(row.input_tokens) }) }}</span>
                <span v-if="row.output_tokens != null">{{ diagText('outputCount', { n: formatTokenCount(row.output_tokens) }) }}</span>
              </div>
            </div>
          </template>
          <template #cell-group="{ row }">
            <div class="diagnostic-cell">
              <UsageGroupBadge v-if="row.groupLabel" :name="row.groupLabel" compact />
            </div>
          </template>
          <template #cell-latency="{ row }">
            <dl class="diagnostic-cell space-y-1">
              <div v-for="timing in row.timings" :key="timing.label" class="flex flex-wrap items-baseline justify-between gap-x-1 text-xs">
                <dt class="text-muted">{{ diagText(timing.label) }}</dt>
                <dd class="shrink-0 font-medium tabular-nums text-highlighted">{{ duration(timing.ms) }}</dd>
              </div>
            </dl>
          </template>
          <template #cell-coverage="{ row }">
            <div class="diagnostic-cell space-y-1">
              <span v-if="row.coverageLabel" :class="['badge', row.coverage === 'full' ? 'badge-primary' : 'badge-gray']">{{ diagText(row.coverageLabel) }}</span>
              <span v-if="row.slow" class="block text-xs font-medium text-primary">{{ diagText('slowSignal') }}</span>
            </div>
          </template>
          <template #cell-outcome="{ row }">
            <div class="diagnostic-cell flex flex-col items-end gap-1 md:items-start">
              <span v-if="row.outcome && row.outcome !== 'unknown'" :class="['badge', outcomeClass[row.outcome as keyof typeof outcomeClass]]">
                {{ diagText('status.' + row.outcome) }}
              </span>
              <span v-if="row.status_code != null" class="text-xs text-muted">HTTP {{ row.status_code }}</span>
              <span v-if="row.attempt_count > 1" class="text-xs font-medium text-default">{{ diagText('retryCount', { n: row.attempt_count }) }}</span>
              <span v-else-if="row.sample_reason === 'retry'" class="text-xs font-medium text-default">{{ diagText('retrySignal') }}</span>
              <span v-if="row.has_error" class="text-xs text-amber-700 dark:text-amber-300">{{ diagText('errorSignal') }}</span>
              <span v-if="row.zero_output === true" class="text-xs text-muted">{{ diagText('zeroSignal') }}</span>
            </div>
          </template>
          <template #cell-cost="{ row }">
            <div class="diagnostic-cell">
              <span v-if="row.cost != null" :title="row.actual_cost" class="whitespace-normal text-xs tabular-nums [overflow-wrap:anywhere]">{{ row.cost }}</span>
              <span v-if="row.billing_type" class="block text-xs text-muted">{{ diagText(row.billing_type) }}</span>
            </div>
          </template>
          <template #cell-actions="{ row }">
            <button type="button" class="btn btn-ghost btn-sm min-h-10 w-full md:min-h-8 md:w-auto md:px-1!" :disabled="changingResults" @click="selected = row.id">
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
    <ConnectionDetailDrawer :id="selected" @close="selected = undefined" @open-usage="rememberUsageReturn" />
    <CollectionSettings :show="settingsOpen" :account-id="accountId" @close="settingsOpen = false" @saved="refresh" />
  </AppLayout>
</template>

<style scoped>
.diagnostics-page :deep([data-field]:has(.diagnostic-cell:empty)) { display: none; }
/* Budget space against the actual pane, not the viewport: the console
   sidebar can change width without a resize event. Preserve the full amount
   under the request ID when the dedicated fee column no longer fits. */
.diagnostic-inline-cost { display: none; }
.diagnostics-page :deep(.table-wrapper) { container: diagnostic-list / inline-size; }
.diagnostics-page :deep(table) { table-layout: fixed; min-width: 0; }
.diagnostics-page :deep(:is(th, td)) { padding-inline: clamp(0.4rem, 0.9cqi, 1rem); }
.diagnostics-page :deep(th.diagnostic-request) { width: 17%; }
.diagnostics-page :deep(th.diagnostic-model) { width: 19%; }
.diagnostics-page :deep(th.diagnostic-group) { width: 14%; }
.diagnostics-page :deep(th.diagnostic-latency) { width: 17%; }
.diagnostics-page :deep(th.diagnostic-coverage) { width: 9%; }
.diagnostics-page :deep(th.diagnostic-outcome) { width: 10%; }
.diagnostics-page :deep(th.diagnostic-actions) { width: 5.25rem; }
.diagnostics-page :deep(.diagnostic-outcome) { white-space: normal; }
@container diagnostic-list (max-width: 74rem) {
  .diagnostics-page :deep(th.diagnostic-request) { width: 16%; }
  .diagnostics-page :deep(th.diagnostic-model) { width: 18%; }
  .diagnostics-page :deep(th.diagnostic-group) { width: 13%; }
  .diagnostics-page :deep(th.diagnostic-latency) { width: 16%; }
  .diagnostics-page :deep(.diagnostic-request time) { font-size: 0.75rem; }
  .diagnostics-page :deep(th.diagnostic-actions) { width: 4.5rem; }
}
@container diagnostic-list (max-width: 64rem) {
  .diagnostics-page :deep(.diagnostic-cost) { display: none; }
  .diagnostics-page :deep(th.diagnostic-request) { width: 18%; }
  .diagnostics-page :deep(th.diagnostic-model) { width: 19%; }
  .diagnostics-page :deep(th.diagnostic-group) { width: 15%; }
  .diagnostics-page :deep(th.diagnostic-latency) { width: 19%; }
  .diagnostics-page :deep(th.diagnostic-coverage) { width: 10%; }
  .diagnostics-page :deep(th.diagnostic-outcome) { width: auto; }
  .diagnostic-inline-cost { display: block; white-space: normal; overflow-wrap: anywhere; }
}
@container diagnostic-list (max-width: 51rem) {
  .diagnostics-page :deep(th.diagnostic-actions) { width: 4rem; }
  .diagnostics-page :deep(.diagnostic-actions svg) { display: none; }
  .diagnostics-page :deep(.diagnostic-coverage .badge) { white-space: normal; padding-inline: 0.25rem; }
}
@media (min-width: 1024px) and (max-height: 640px) {
  .diagnostics-page { min-height: 34rem; }
}
</style>
