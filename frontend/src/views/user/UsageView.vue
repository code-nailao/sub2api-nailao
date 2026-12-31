<template>
  <AppLayout>
    <div class="space-y-6">
      <UsageStatsCards :stats="usageStats" :loading="endpointStatsLoading" :show-account-cost="false" :strike-standard-cost="true" />

      <div class="space-y-4">
        <div class="card console-toolbar p-4">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex min-w-0 flex-wrap items-center gap-2" role="group" :aria-label="t('admin.dashboard.timeRange')">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.dashboard.timeRange') }}:</span>
              <DateRangePicker
                v-model:start-date="startDate"
                v-model:end-date="endDate"
                @change="onDateRangeChange"
              />
            </div>
            <div class="flex items-center gap-2">
              <label for="usage-granularity" class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.dashboard.granularity') }}:</label>
              <div class="w-28">
                <Select id="usage-granularity" v-model="granularity" :aria-label="t('admin.dashboard.granularity')" :options="granularityOptions" @change="loadChartData" />
              </div>
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <ModelDistributionChart
            v-model:metric="modelDistributionMetric"
            :model-stats="requestedModelStats"
            :loading="modelStatsLoading"
            :show-source-toggle="false"
            :show-metric-toggle="true"
            :enable-breakdown="false"
            :show-account-cost="false"
            :start-date="startDate"
            :end-date="endDate"
          />
          <GroupDistributionChart
            v-model:metric="groupDistributionMetric"
            :group-stats="groupStats"
            :loading="chartsLoading"
            :show-metric-toggle="true"
            :enable-breakdown="false"
            :show-account-cost="false"
            :start-date="startDate"
            :end-date="endDate"
          />
        </div>

        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <EndpointDistributionChart
            v-model:source="endpointDistributionSource"
            v-model:metric="endpointDistributionMetric"
            :endpoint-stats="inboundEndpointStats"
            :upstream-endpoint-stats="upstreamEndpointStats"
            :endpoint-path-stats="endpointPathStats"
            :loading="endpointStatsLoading"
            :show-source-toggle="false"
            :show-metric-toggle="true"
            :enable-breakdown="false"
            :show-account-cost="false"
            :title="t('usage.endpointDistribution')"
            :start-date="startDate"
            :end-date="endDate"
          />
          <TokenUsageTrend :trend-data="trendData" :loading="chartsLoading" />
        </div>
      </div>

      <PendingChargesNotice />

      <div class="card @container p-4 sm:p-5" role="group" :aria-label="t('common.filter')">
        <div class="usage-filters" :class="{ 'error-filters': activeTab === 'errors' }">
          <template v-if="activeTab === 'errors'">
            <div>
              <label for="usage-error-key" class="input-label">{{ t('usage.errors.keyName') }}</label>
              <Select id="usage-error-key" :aria-label="t('usage.errors.keyName')" v-model="errorFilter.api_key_id" :options="errorKeyOptions" @change="applyErrorFilters" />
            </div>
            <div>
              <label for="usage-error-model" class="input-label">{{ t('usage.errors.model') }}</label>
              <Select
                id="usage-error-model"
                :aria-label="t('usage.errors.model')"
                v-model="errorFilter.model"
                :options="errorModelOptions"
                searchable
                creatable
                clearable
                :placeholder="t('usage.errors.modelPlaceholder')"
                @change="applyErrorFilters"
              />
            </div>
            <div>
              <label for="usage-error-category" class="input-label">{{ t('usage.errors.category') }}</label>
              <Select id="usage-error-category" :aria-label="t('usage.errors.category')" v-model="errorFilter.category" :options="errorCategoryOptions" @change="applyErrorFilters" />
            </div>
            <div>
              <label for="usage-error-status" class="input-label">{{ t('usage.errors.status') }}</label>
              <Select id="usage-error-status" :aria-label="t('usage.errors.status')" v-model="errorFilter.status_code" :options="errorStatusOptions" @change="applyErrorFilters" />
            </div>
          </template>
          <template v-else>
            <UsageLookupBar
              :model-value="draft"
              :mode="requestFilter.mode.value"
              :clearable="Boolean(draft || applied || error || requestFilter.mode.value === 'prefix')"
              :invalid="Boolean(error || rangeInvalid)"
              :message="error ? lookupText(error) : rangeInvalid ? lookupText('prefixRange') : ''"
              @update:model-value="requestFilter.edit"
              @update:mode="requestFilter.chooseMode"
              @search="submitSearch"
              @clear="clearSearch"
            />
            <div>
              <label for="usage-key" class="input-label">{{ t('usage.apiKeyFilter') }}</label>
              <Select id="usage-key" :aria-label="t('usage.apiKeyFilter')" :placeholder="t('usage.allApiKeys')"
                v-model="filters.api_key_id" :options="apiKeyOptions" @change="applyFilters" />
            </div>
            <div>
              <label for="usage-model" class="input-label">{{ t('usage.model') }}</label>
              <Select id="usage-model" :aria-label="t('usage.model')" :placeholder="t('admin.usage.allModels')"
                v-model="filters.model" :options="modelOptions" searchable @change="applyFilters" />
            </div>
            <div>
              <label for="usage-group" class="input-label">{{ t('admin.usage.group') }}</label>
              <Select id="usage-group" :aria-label="t('admin.usage.group')" :placeholder="t('admin.usage.allGroups')"
                v-model="filters.group_id" :options="groupOptions" searchable @change="applyFilters" />
            </div>
            <div>
              <label for="usage-type" class="input-label">{{ t('usage.type') }}</label>
              <Select id="usage-type" :aria-label="t('usage.type')" :placeholder="t('admin.usage.allTypes')"
                v-model="filters.request_type" :options="requestTypeOptions" @change="applyFilters" />
            </div>
            <div>
              <label for="usage-compaction" class="input-label">{{ t('usage.compactionFilter') }}</label>
              <Select id="usage-compaction" :aria-label="t('usage.compactionFilter')" v-model="filters.native_compaction_v2" :options="compactionOptions" @change="applyFilters" />
            </div>
            <div v-if="subscriptionFeatureEnabled">
              <label for="usage-billing-type" class="input-label">{{ t('admin.usage.billingType') }}</label>
              <Select id="usage-billing-type" :aria-label="t('admin.usage.billingType')" v-model="filters.billing_type" :options="billingTypeOptions" @change="applyFilters" />
            </div>
            <div>
              <label for="usage-billing-mode" class="input-label">{{ t('admin.usage.billingMode') }}</label>
              <Select id="usage-billing-mode" :aria-label="t('admin.usage.billingMode')" v-model="filters.billing_mode" :options="billingModeOptions" @change="applyFilters" />
            </div>
          </template>

          <div class="console-toolbar ml-auto grid w-full grid-cols-[1fr_1fr_auto] items-center gap-2 sm:flex sm:w-auto sm:flex-wrap">
            <button type="button" @click="refreshData" :disabled="recordsLoading" :aria-busy="recordsLoading" class="btn btn-secondary">
              <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': recordsLoading }" aria-hidden="true" />
              {{ t('common.refresh') }}
            </button>
            <button type="button" @click="resetFilters" class="btn btn-secondary">
              {{ t('common.reset') }}
            </button>
            <div class="relative" ref="columnDropdownRef">
              <button
                type="button"
                data-testid="usage-column-settings"
                @click="showColumnDropdown = !showColumnDropdown"
                class="btn btn-secondary min-w-[var(--su-control-height)] px-2 md:px-3"
                :aria-label="t('admin.users.columnSettings')"
                :aria-expanded="showColumnDropdown"
                :title="t('admin.users.columnSettings')"
              >
                <Icon name="grid" size="sm" />
                <span class="hidden md:inline">{{ t('admin.users.columnSettings') }}</span>
              </button>
              <div
                v-if="showColumnDropdown"
                :style="columnMenuStyle"
                role="group"
                :aria-label="t('admin.users.columnSettings')"
                class="absolute z-50 overflow-y-auto overscroll-contain rounded-lg border border-gray-200 bg-white p-1 shadow-lg dark:border-dark-600 dark:bg-dark-800"
              >
                <button
                  v-for="col in currentToggleableColumns"
                  :key="col.key"
                  type="button"
                  :data-testid="`usage-column-toggle-${col.key}`"
                  :aria-pressed="isCurrentColumnVisible(col.key)"
                  @click="toggleCurrentColumn(col.key)"
                  class="flex w-full items-center justify-between gap-2 rounded-md px-3 py-2 text-left text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
                >
                  <span>{{ col.label }}</span>
                  <Icon v-if="isCurrentColumnVisible(col.key)" name="check" size="sm" class="shrink-0 text-primary-600 dark:text-primary-400" aria-hidden="true" />
                </button>
              </div>
            </div>
            <button v-if="activeTab !== 'errors'" type="button" @click="exportToCSV" :disabled="exporting || rangeInvalid || loading || !!listError || matchBlocked" :aria-busy="exporting" class="btn btn-primary col-span-full">
              <Icon name="download" size="sm" aria-hidden="true" />
              {{ exporting ? t('usage.exporting') : t('usage.exportCsv') }}
            </button>
          </div>
        </div>
        <p v-if="activeTab === 'usage' && applied && !rangeInvalid" role="status" class="mt-3 text-xs text-muted [overflow-wrap:anywhere]">
          {{ lookupText('filtered', { mode: lookupText(applied.startsWith('^') ? 'prefix' : 'exact'), id: applied.replace(/^\^/, '') }) }}
          <span v-if="exactLookup && coverage && !listError">{{ lookupText('coverage.' + coverage) }}</span>
        </p>
        <p v-if="activeTab === 'usage' && exactLookup && matchWarning" role="alert" class="mt-2 text-sm text-amber-700 dark:text-amber-300">
          {{ lookupText(matchWarning) }}
          <button type="button" class="ml-1 rounded text-primary hover:underline" :disabled="loading || exporting" @click="reloadDetails">{{ lookupText('retry') }}</button>
        </p>
      </div>

      <div v-if="errorViewEnabled" class="tabs w-fit max-w-full rounded-[var(--su-panel-radius)] [&>.tab]:rounded-[var(--su-control-radius)]" role="group" :aria-label="t('usage.title')">
        <button type="button" class="tab" :class="{ 'tab-active': activeTab === 'usage' }" :aria-pressed="activeTab === 'usage'" @click="activeTab = 'usage'">
          {{ t('usage.tabs.usage') }}
        </button>
        <button type="button" class="tab" :class="{ 'tab-active': activeTab === 'errors' }" :aria-pressed="activeTab === 'errors'" @click="switchToErrors">
          {{ t('usage.tabs.errors') }}
        </button>
      </div>

      <template v-if="activeTab === 'usage'">
        <UsageLivePanel
          v-if="!rangeInvalid"
          v-model:paused="livePaused"
          :params="liveParams"
          :history="exactLookup && (matchBlocked || coverage || pagination.totalIsLowerBound || pagination.total > usageLogs.length) ? [] : usageLogs"
          :busy="loading || !!listError || exporting || inspecting || showColumnDropdown || requestFilter.editing()"
          :read="(params, options) => usageAPI.inflight(params, options)"
          :read-page="signal => readUsagePage(liveParams, signal)"
          @refresh="applyLivePage"
        />
        <div v-if="listError" role="alert" class="card p-4 text-sm text-error">{{ listError }}</div>
        <UsageLookupEmpty
          v-else-if="applied && !rangeInvalid && !loading && !usageLogs.length"
          :lookup="applied"
          :blocked="matchBlocked"
          class="card p-6"
        />
        <UsageTable
          v-else-if="!rangeInvalid"
          :data="usageLogs"
          :loading="loading"
          :columns="visibleColumns"
          :server-side-sort="true"
          :show-account-billing="false"
          :show-upstream-endpoint="false"
          @inspecting="inspecting = $event"
          :default-sort-key="sortState.sort_by"
          :default-sort-order="sortState.sort_order"
          @sort="handleSort"
          @ipGeoBatchFailed="handleIpGeoBatchFailed"
        />

        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :total-is-lower-bound="pagination.totalIsLowerBound"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </template>

      <UserErrorRequestsTable
        v-else-if="errorViewEnabled"
        :rows="errorRows"
        :total="errorTotal"
        :loading="errorLoading"
        :page="errorPage"
        :page-size="errorPageSize"
        :visible-column-keys="errVisibleColumnKeys"
        @sort="onErrorSort"
        @update:page="onErrorPage"
        @update:pageSize="onErrorPageSize"
        @ipGeoBatchFailed="handleIpGeoBatchFailed"
      />
    </div>
  </AppLayout>

</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import UsageLookupBar from '@/features/sources/usage-lookup/UsageLookupBar.vue'
import UsageLookupEmpty from '@/features/sources/usage-lookup/UsageLookupEmpty.vue'
import type { UsageListRow } from '@/features/sources/usage/summary'
import { useUsageLookupText } from '@/features/sources/usage-lookup/messages'
import { useRequestFilter } from '@/features/sources/usage-lookup/useRequestFilter'
import { guardUsageExport } from '@/features/sources/usage-lookup/usageExport'
import { UnconfirmedUsageExport, useRequestMatch } from '@/features/sources/usage-lookup/useRequestMatch'
import { isBroadRequestSearch, usageRequestLookupId } from '@/features/sources/usage-lookup/query'
import UsageLivePanel from '@/features/sources/usage-lookup/UsageLivePanel.vue'
import { reconcileHistory } from '@/features/sources/usage-lookup/liveRows'
import { validBillingRange } from '@/features/sources/billing/api'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { keysAPI, usageAPI, userGroupsAPI } from '@/api'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import PendingChargesNotice from '@/components/common/PendingChargesNotice.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import UsageStatsCards from '@/components/admin/usage/UsageStatsCards.vue'
import UsageTable from '@/components/admin/usage/UsageTable.vue'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import GroupDistributionChart from '@/components/charts/GroupDistributionChart.vue'
import EndpointDistributionChart from '@/components/charts/EndpointDistributionChart.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import Icon from '@/components/icons/Icon.vue'
import UserErrorRequestsTable from '@/components/user/UserErrorRequestsTable.vue'
import { useToolbarMenu } from '@/features/sources/console/useToolbarMenu'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatReasoningEffort, getBrowserTimeZone } from '@/utils/format'
import { getBillingModeLabel, getDisplayBillingMode as resolveDisplayBillingMode } from '@/utils/billingMode'
import { resolveUsageRequestType, requestTypeToLegacyStream } from '@/utils/usageRequestType'
import type {
  ApiKey,
  EndpointStat,
  Group,
  GroupStat,
  ModelStat,
  UsagePage,
  TrendDataPoint,
  UsageLog,
  UsageQueryParams,
  UsageStatsResponse,
  UserErrorRequest,
} from '@/types'
import type { Column } from '@/components/common/types'
import { COMMON_ERROR_STATUS_CODES } from '@/utils/errorBadges'

const { t } = useI18n()
const appStore = useAppStore()

type DistributionMetric = 'tokens' | 'actual_cost'
type EndpointSource = 'inbound' | 'upstream' | 'path'

const usageStats = ref<UsageStatsResponse | null>(null)
// Use the common usage fields for matching and live reconciliation. The
// original label objects remain on the same rows passed to the table.
type HistoryRow = Omit<UsageListRow, 'api_key' | 'group'>
const usageLogs = ref<HistoryRow[]>([])
const trendData = ref<TrendDataPoint[]>([])
const requestedModelStats = ref<ModelStat[]>([])
const groupStats = ref<GroupStat[]>([])
const inboundEndpointStats = ref<EndpointStat[]>([])
const upstreamEndpointStats = ref<EndpointStat[]>([])
const endpointPathStats = ref<EndpointStat[]>([])

const loading = ref(false)
const chartsLoading = ref(false)
const modelStatsLoading = ref(false)
const endpointStatsLoading = ref(true)
const exporting = ref(false)
let exportController: AbortController | undefined
const errorRows = ref<UserErrorRequest[]>([])
const errorLoading = ref(false)
const errorPage = ref(1)
const errorPageSize = ref(20)
const errorSortBy = ref('created_at')
const errorSortOrder = ref<'asc' | 'desc'>('desc')
const errorTotal = ref(0)
const errorFilter = ref<{ model: string | null; category: string; api_key_id: number | null; status_code: number | null }>({
  model: '',
  category: '',
  api_key_id: null,
  status_code: null,
})

const errorKeyOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.errors.allKeys') },
  ...apiKeys.value.map((k) => ({ value: k.id, label: k.name })),
])

// 模型候选取自当前已加载错误中出现过的模型；creatable 允许输入任意片段做后端模糊。
const errorModelOptions = computed<SelectOption[]>(() => {
  const seen = new Set<string>()
  const opts: SelectOption[] = []
  for (const r of errorRows.value) {
    if (r.model && !seen.has(r.model)) {
      seen.add(r.model)
      opts.push({ value: r.model, label: r.model })
    }
  }
  return opts
})

const errorCategoryCodes = ['auth', 'rate_limit', 'quota', 'invalid_request', 'service_unavailable', 'upstream', 'internal', 'cyber']

const errorCategoryOptions = computed<SelectOption[]>(() => [
  { value: '', label: t('usage.errors.allCategories') },
  ...errorCategoryCodes.map((c) => ({ value: c, label: t('usage.errors.categories.' + c) })),
])

// 状态码候选用固定常用列表(与管理端 UsageFilters 共用常量),不受当前页数据限制:
// 后端 status_code 过滤对全量生效,若只列当前页出现过的码,用户就选不到仅在后续页的码。
const errorStatusOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.errors.allStatuses') },
  ...COMMON_ERROR_STATUS_CODES.map((c) => ({ value: c, label: String(c) })),
])

const applyErrorFilters = () => {
  errorPage.value = 1
  void loadErrors()
}

let abortController: AbortController | null = null
let chartReqSeq = 0
let statsReqSeq = 0
let errorReqSeq = 0
let modelStatsReqSeq = 0

const formatLocalDate = (date: Date): string =>
  `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`

const getLast24HoursRangeDates = () => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return { start: formatLocalDate(start), end: formatLocalDate(end) }
}

const getGranularityForRange = (start: string, end: string): 'day' | 'hour' => {
  const startTime = new Date(`${start}T00:00:00`).getTime()
  const endTime = new Date(`${end}T00:00:00`).getTime()
  return Math.ceil((endTime - startTime) / (1000 * 60 * 60 * 24)) <= 1 ? 'hour' : 'day'
}

const props = defineProps<{ billingDate?: string }>()
function initialRange(date?: string) {
  return date && validBillingRange(date, date) ? { start: date, end: date } : getLast24HoursRangeDates()
}
const defaultRange = initialRange(props.billingDate)
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)
const { t: lookupText } = useUsageLookupText()
const requestFilter = useRequestFilter(startDate, endDate)
const { draft, applied, error, rangeInvalid } = requestFilter
const match = useRequestMatch()
const { warning: matchWarning, coverage } = match
const exactLookup = computed(() => !!requestFilter.params.value.request_id)
const matchBlocked = computed(() => exactLookup.value && !match.confirmed.value)
const listError = ref('')
const granularity = ref<'day' | 'hour'>(getGranularityForRange(startDate.value, endDate.value))

const modelDistributionMetric = ref<DistributionMetric>('tokens')
const groupDistributionMetric = ref<DistributionMetric>('tokens')
const endpointDistributionMetric = ref<DistributionMetric>('tokens')
const endpointDistributionSource = ref<EndpointSource>('inbound')
const activeTab = ref<'usage' | 'errors'>('usage')
const recordsLoading = computed(() => activeTab.value === 'errors' ? errorLoading.value : loading.value)
const errorViewEnabled = computed(() => appStore.cachedPublicSettings?.allow_user_view_error_requests ?? false)

const filters = ref<UsageQueryParams>({
  start_date: startDate.value,
  end_date: endDate.value,
  request_type: undefined,
  native_compaction_v2: null,
  billing_type: null,
  billing_mode: null,
})

const pagination = reactive({
  page: 1,
  page_size: getPersistedPageSize(),
  total: 0,
  totalIsLowerBound: false,
})
const sortState = reactive<{ sort_by: string; sort_order: 'asc' | 'desc' }>({
  sort_by: 'created_at',
  sort_order: 'desc',
})

const granularityOptions = computed<SelectOption[]>(() => [
  { value: 'day', label: t('admin.dashboard.day') },
  { value: 'hour', label: t('admin.dashboard.hour') },
])
const requestTypeOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allTypes') },
  { value: 'ws_v2', label: t('usage.ws') },
  { value: 'live', label: t('usage.live') },
  { value: 'stream', label: t('usage.stream') },
  { value: 'sync', label: t('usage.sync') },
])
const compactionOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.allCompactionTypes') },
  { value: true, label: t('usage.compactionOnly') },
])
// 订阅功能关闭后只剩余额计费，「计费类型」筛选（余额/订阅）失去意义，整块隐藏。
const subscriptionFeatureEnabled = computed(() => resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.subscription))
const billingTypeOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allBillingTypes') },
  { value: 0, label: t('admin.usage.billingTypeBalance') },
  { value: 1, label: t('admin.usage.billingTypeSubscription') },
])
const billingModeOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allBillingModes') },
  { value: 'token', label: t('admin.usage.billingModeToken') },
  { value: 'per_request', label: t('admin.usage.billingModePerRequest') },
  { value: 'image', label: t('admin.usage.billingModeImage') },
  { value: 'video', label: t('admin.usage.billingModeVideo') },
])

const apiKeys = ref<ApiKey[]>([])
const groups = ref<Group[]>([])
const modelOptionValues = ref<string[]>([])

const apiKeyOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.allApiKeys') },
  ...apiKeys.value.map((key) => ({ value: key.id, label: key.name })),
])
const groupOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allGroups') },
  ...groups.value.map((group) => ({ value: group.id, label: group.name })),
])
const modelOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allModels') },
  ...modelOptionValues.value.map((model) => ({ value: model, label: model })),
])

const normalizedFilters = computed<UsageQueryParams>(() => {
  const requestType = filters.value.request_type
  const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
  return {
    ...filters.value,
    start_date: startDate.value,
    end_date: endDate.value,
    stream: legacyStream === null ? undefined : legacyStream,
  }
})

const buildUsageListParams = (page: number, pageSize: number): UsageQueryParams => ({
  page,
  page_size: pageSize,
  ...normalizedFilters.value,
  ...requestFilter.params.value,
  sort_by: sortState.sort_by,
  sort_order: sortState.sort_order,
})

const livePaused = ref(false)
const inspecting = ref(false)
const liveParams = computed(() => buildUsageListParams(pagination.page, pagination.page_size))
function readUsagePage(params: UsageQueryParams, signal: AbortSignal): Promise<UsagePage<HistoryRow>> {
  return usageAPI.query(params, { signal, view: 'summary' })
}

function applyLivePage(page: UsagePage<HistoryRow>) {
  if (exactLookup.value) match.observe(page)
  usageLogs.value = reconcileHistory(usageLogs.value, page.items)
  pagination.total = page.total
  pagination.totalIsLowerBound = page.total_is_lower_bound === true
}

function submitSearch(value: string) {
  if (!requestFilter.submit(value)) return
  requestFilter.commit()
  reloadDetails()
}

function clearSearch() {
  const changed = Boolean(applied.value)
  requestFilter.reset()
  if (changed) reloadDetails()
}

function reloadDetails() {
  match.reset()
  pagination.page = 1
  pagination.total = 0
  pagination.totalIsLowerBound = false
  usageLogs.value = []
  void loadLogs()
}

const loadLogs = async () => {
  abortController?.abort()
  listError.value = ''
  if (rangeInvalid.value) {
    loading.value = false
    return
  }
  const controller = new AbortController()
  abortController = controller
  loading.value = true
  try {
    const res = await readUsagePage(buildUsageListParams(pagination.page, pagination.page_size), controller.signal)
    if (!controller.signal.aborted) {
      if (exactLookup.value) match.observe(res)
      usageLogs.value = res.items
      pagination.total = res.total
      pagination.totalIsLowerBound = res.total_is_lower_bound === true
    }
  } catch (error: any) {
    if (!controller.signal.aborted && error?.name !== 'AbortError' && error?.code !== 'ERR_CANCELED') {
      usageLogs.value = []
      pagination.total = 0
      pagination.totalIsLowerBound = false
      listError.value = isBroadRequestSearch(error) ? lookupText('tooBroad')
        : exactLookup.value && error?.status === 503 ? lookupText('exactUnavailable') : t('usage.failedToLoad')
      appStore.showError(listError.value)
    }
  } finally {
    if (abortController === controller) loading.value = false
  }
}

const loadStats = async () => {
  const seq = ++statsReqSeq
  endpointStatsLoading.value = true
  try {
    const stats = await usageAPI.getStats(normalizedFilters.value)
    if (seq !== statsReqSeq) return
    usageStats.value = stats
    inboundEndpointStats.value = stats.endpoints || []
    upstreamEndpointStats.value = []
    endpointPathStats.value = []
  } catch (error) {
    if (seq !== statsReqSeq) return
    usageStats.value = null
    console.error('Failed to load usage stats:', error)
    inboundEndpointStats.value = []
    upstreamEndpointStats.value = []
    endpointPathStats.value = []
  } finally {
    if (seq === statsReqSeq) endpointStatsLoading.value = false
  }
}

const loadModelStats = async () => {
  const seq = ++modelStatsReqSeq
  modelStatsLoading.value = true
  try {
    const response = await usageAPI.getDashboardModels({
      ...normalizedFilters.value,
      model_source: 'requested',
    })
    if (seq !== modelStatsReqSeq) return
    requestedModelStats.value = response.models || []
    refreshModelOptions(response.models || [])
  } catch (error) {
    if (seq !== modelStatsReqSeq) return
    console.error('Failed to load model stats:', error)
    requestedModelStats.value = []
  } finally {
    if (seq === modelStatsReqSeq) modelStatsLoading.value = false
  }
}

const loadChartData = async () => {
  const seq = ++chartReqSeq
  chartsLoading.value = true
  try {
    const snapshot = await usageAPI.getDashboardSnapshotV2({
      ...normalizedFilters.value,
      granularity: granularity.value,
      include_trend: true,
      include_model_stats: false,
      include_group_stats: true,
    })
    if (seq !== chartReqSeq) return
    trendData.value = snapshot.trend || []
    groupStats.value = snapshot.groups || []
  } catch (error) {
    if (seq !== chartReqSeq) return
    console.error('Failed to load chart data:', error)
    trendData.value = []
    groupStats.value = []
  } finally {
    if (seq === chartReqSeq) chartsLoading.value = false
  }
}

const refreshModelOptions = (models: ModelStat[]) => {
  const current = filters.value.model
  const set = new Set(modelOptionValues.value)
  models.forEach((item) => {
    if (item.model) set.add(item.model)
  })
  if (current) set.add(current)
  modelOptionValues.value = Array.from(set).sort()
}

const applyFilters = () => {
  usageStats.value = null
  reloadDetails()
  void loadStats()
  void loadModelStats()
  void loadChartData()
  resetErrorRows()
}

const refreshData = () => {
  void loadLogs()
  void loadStats()
  void loadModelStats()
  void loadChartData()
  if (activeTab.value === 'errors') void loadErrors()
}

const resetFilters = () => {
  const range = getLast24HoursRangeDates()
  startDate.value = range.start
  endDate.value = range.end
  if (activeTab.value === 'errors') {
    errorFilter.value = { model: '', category: '', api_key_id: null, status_code: null }
    filters.value.start_date = range.start
    filters.value.end_date = range.end
  } else {
    requestFilter.reset()
    filters.value = {
      start_date: range.start,
      end_date: range.end,
      request_type: undefined,
      native_compaction_v2: null,
      billing_type: null,
      billing_mode: null,
    }
  }
  granularity.value = getGranularityForRange(range.start, range.end)
  applyFilters()
}

const onDateRangeChange = (range: { startDate: string; endDate: string; preset: string | null }) => {
  startDate.value = range.startDate
  endDate.value = range.endDate
  filters.value.start_date = range.startDate
  filters.value.end_date = range.endDate
  granularity.value = getGranularityForRange(range.startDate, range.endDate)
  applyFilters()
}

watch(() => props.billingDate, date => {
  const { start, end } = initialRange(date)
  onDateRangeChange({ startDate: start, endDate: end, preset: null })
})

const handlePageChange = (page: number) => {
  pagination.page = page
  void loadLogs()
}

const handlePageSizeChange = (pageSize: number) => {
  pagination.page_size = pageSize
  pagination.page = 1
  void loadLogs()
}

const handleSort = (key: string, order: 'asc' | 'desc') => {
  if (key !== sortState.sort_by || order !== sortState.sort_order) match.reset()
  sortState.sort_by = key
  sortState.sort_order = order
  pagination.page = 1
  void loadLogs()
}

const handleIpGeoBatchFailed = () => {
  appStore.showError(t('usage.ipGeo.batchFailed'))
}

const getRequestTypeExportText = (log: UsageLog): string => {
  const requestType = resolveUsageRequestType(log)
  if (requestType === 'cyber') return 'Cyber'
  if (requestType === 'live') return 'Live'
  if (requestType === 'ws_v2') return 'WS'
  if (requestType === 'stream') return 'Stream'
  if (requestType === 'sync') return 'Sync'
  return 'Unknown'
}

const getDisplayBillingMode = (
  row: Pick<UsageLog, 'billing_mode' | 'image_count'> | null | undefined
): string | null | undefined => resolveDisplayBillingMode(row)

const escapeCSVValue = (value: unknown): string => {
  if (value == null) return ''
  const str = String(value)
  const escaped = str.replace(/"/g, '""')
  if (str === '-') return str
  if (/^[=+\-@\t\r]/.test(str)) return `"\'${escaped}"`
  if (/[,"\n\r]/.test(str)) return `"${escaped}"`
  return str
}

const EXPORT_PAGE_SIZE = 1000
const EXPORT_RATE_LIMIT_MAX_RETRIES = 3
const EXPORT_RATE_LIMIT_MAX_WAIT_SECONDS = 60

// 导出逐页请求计入按用户的重查询限流；429 时按 Retry-After 等待后重试同一页。
const queryExportPage = async (params: UsageQueryParams, guard: ReturnType<typeof guardUsageExport>) => {
  for (let attempt = 0; ; attempt++) {
    guard.check()
    try {
      const page = await usageAPI.query(params, { signal: guard.signal })
      guard.check(page.items)
      return page
    } catch (error: any) {
      guard.check()
      if (error?.status !== 429 || attempt >= EXPORT_RATE_LIMIT_MAX_RETRIES) throw error
      const waitSeconds = Math.min(
        Math.max(error.retry_after_seconds ?? EXPORT_RATE_LIMIT_MAX_WAIT_SECONDS, 1),
        EXPORT_RATE_LIMIT_MAX_WAIT_SECONDS
      )
      appStore.showInfo(t('usage.exportRateLimited', { seconds: waitSeconds }))
      await guard.delay(waitSeconds * 1000)
      guard.check()
    }
  }
}

const exportToCSV = async () => {
  if (rangeInvalid.value || listError.value || exporting.value || loading.value || matchBlocked.value) return
  if (pagination.total === 0) {
    appStore.showWarning(t('usage.noDataToExport'))
    return
  }
  const exportParams = buildUsageListParams(1, EXPORT_PAGE_SIZE)
  exportParams.timezone ||= getBrowserTimeZone()
  const verify = exportParams.request_id ? match.captureExport() : undefined
  const totalPages = Math.ceil(pagination.total / EXPORT_PAGE_SIZE)
  const controller = new AbortController()
  const guard = guardUsageExport(controller, false)
  exportController = controller
  exporting.value = true
  try {
    guard.check()
    appStore.showInfo(t('usage.preparingExport'))
    const allLogs: UsageLog[] = []
    for (let page = 1; ; page++) {
      const response = await queryExportPage({ ...exportParams, page }, guard)
      guard.check(response.items)
      const total = verify?.(response, page, EXPORT_PAGE_SIZE)
      allLogs.push(...response.items)
      if (total != null ? allLogs.length === total : page >= totalPages) break
    }
    if (allLogs.length === 0) {
      appStore.showWarning(t('usage.noDataToExport'))
      return
    }
    const includeRequestId = exportParams.request_id || exportParams.request_prefix
    guard.check()
    const headers = [
      ...(includeRequestId ? ['Request ID'] : []),
      'Time',
      'API Key Name',
      'Model',
      'Reasoning Effort',
      'Inbound Endpoint',
      'IP Address',
      'Type',
      'Billing Mode',
      'Input Tokens',
      'Output Tokens',
      'Cache Read Tokens',
      'Cache Creation Tokens',
      'Rate Multiplier',
      'Billed Cost',
      'Original Cost',
      'First Token (ms)',
      'Duration (ms)',
    ]
    const rows = allLogs.map((log) => [
      ...(includeRequestId ? [usageRequestLookupId(log.request_id)] : []),
      log.created_at,
      log.api_key?.name || '',
      log.model,
      formatReasoningEffort(log.reasoning_effort),
      log.inbound_endpoint || '',
      log.ip_address || '',
      getRequestTypeExportText(log),
      getBillingModeLabel(getDisplayBillingMode(log), t),
      log.input_tokens,
      log.output_tokens,
      log.cache_read_tokens,
      log.cache_creation_tokens,
      log.rate_multiplier,
      log.actual_cost.toFixed(8),
      log.total_cost.toFixed(8),
      log.first_token_ms ?? '',
      log.duration_ms ?? '',
    ].map(escapeCSVValue))
    const csvContent = [
      headers.map(escapeCSVValue).join(','),
      ...rows.map((row) => row.join(',')),
    ].join('\n')
    guard.check()
    const blob = new Blob(['\uFEFF' + csvContent], { type: 'text/csv;charset=utf-8;' })
    const url = window.URL.createObjectURL(blob)
    try {
      const link = document.createElement('a')
      link.href = url
      link.download = `usage_${exportParams.start_date}_to_${exportParams.end_date}.csv`
      guard.check()
      link.click()
    } finally {
      window.URL.revokeObjectURL(url)
    }
    appStore.showSuccess(t('usage.exportSuccess'))
  } catch (error) {
    if (guard.changed(error)) appStore.showError(lookupText('exportIdentityChanged'))
    else if (!guard.signal.aborted) appStore.showError(error instanceof UnconfirmedUsageExport
      ? lookupText('exportIncomplete') : t('usage.exportFailed'))
  } finally {
    guard.dispose()
    exportController = undefined
    exporting.value = false
  }
}

const ALWAYS_VISIBLE = ['created_at']
const DEFAULT_HIDDEN_COLUMNS = ['user_agent']
const HIDDEN_COLUMNS_KEY = 'user-usage-hidden-columns'
// Old hidden-column preferences predate the request ID column. Keep it opt-in.
const REQUEST_ID_VISIBLE_KEY = 'user-usage-show-request-id'
const showRequestId = ref(false)

const allColumns = computed<Column[]>(() => [
  { key: 'api_key', label: t('usage.apiKeyFilter'), sortable: false },
  { key: 'model', label: t('usage.model'), sortable: true },
  { key: 'reasoning_effort', label: t('usage.reasoningEffort'), sortable: false },
  { key: 'endpoint', label: t('usage.endpoint'), sortable: false },
  { key: 'ip_address', label: 'IP', sortable: false },
  { key: 'group', label: t('admin.usage.group'), sortable: false },
  { key: 'stream', label: t('usage.type'), sortable: false },
  { key: 'billing_mode', label: t('admin.usage.billingMode'), sortable: false },
  { key: 'tokens', label: t('usage.tokens'), sortable: false },
  { key: 'cost', label: t('usage.cost'), sortable: false },
  { key: 'latency', label: t('usage.latency'), sortable: false },
  { key: 'cache_hit_rate', label: t('usage.performanceCache'), sortable: false },
  { key: 'created_at', label: t('usage.time'), sortable: true },
  { key: 'request_id', label: lookupText('inputLabel'), sortable: false },
  { key: 'user_agent', label: t('usage.userAgent'), sortable: false },
])

const hiddenColumns = reactive<Set<string>>(new Set())
const toggleableColumns = computed(() => allColumns.value.filter((col) => !ALWAYS_VISIBLE.includes(col.key) && !(applied.value && col.key === 'request_id')))
const isColumnVisible = (key: string) => key === 'request_id' ? showRequestId.value : !hiddenColumns.has(key)
const visibleColumns = computed(() => [
  ...(applied.value ? [{ key: 'request_id', label: lookupText('inputLabel'), sortable: false }] : []),
  ...allColumns.value.filter((col) => !(applied.value && col.key === 'request_id') && (ALWAYS_VISIBLE.includes(col.key) || isColumnVisible(col.key)))
])
const toggleColumn = (key: string) => {
  if (key === 'request_id') {
    showRequestId.value = !showRequestId.value
    localStorage.setItem(REQUEST_ID_VISIBLE_KEY, String(showRequestId.value))
    return
  }
  if (hiddenColumns.has(key)) hiddenColumns.delete(key)
  else hiddenColumns.add(key)
  localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
}
const loadSavedColumns = () => {
  try {
    showRequestId.value = localStorage.getItem(REQUEST_ID_VISIBLE_KEY) === 'true'
    const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
    const values = saved ? JSON.parse(saved) as string[] : DEFAULT_HIDDEN_COLUMNS
    values.forEach((key) => hiddenColumns.add(key))
  } catch {
    DEFAULT_HIDDEN_COLUMNS.forEach((key) => hiddenColumns.add(key))
  }
}

// 错误请求 tab 独立列设置(机制同用量列设置,存储互不影响)
const ERR_ALWAYS_VISIBLE = ['status', 'created_at']
const ERR_DEFAULT_HIDDEN_COLUMNS = ['user_agent']
const ERR_HIDDEN_COLUMNS_KEY = 'user-usage-error-hidden-columns'

// key 须与 UserErrorRequestsTable 的 allColumns 一致
const errAllColumns = computed<Column[]>(() => [
  { key: 'key_name', label: t('usage.errors.keyName') },
  { key: 'model', label: t('usage.errors.model') },
  { key: 'endpoint', label: t('usage.errors.endpoint') },
  { key: 'client_ip', label: 'IP' },
  { key: 'group', label: t('admin.usage.group') },
  { key: 'type', label: t('usage.type') },
  { key: 'platform', label: t('usage.errors.platform') },
  { key: 'category', label: t('usage.errors.category') },
  { key: 'status', label: t('usage.errors.status') },
  { key: 'message', label: t('usage.errors.message') },
  { key: 'created_at', label: t('usage.errors.time') },
  { key: 'user_agent', label: t('usage.userAgent') },
])

const errHiddenColumns = reactive<Set<string>>(new Set())
const errToggleableColumns = computed(() =>
  errAllColumns.value.filter((col) => !ERR_ALWAYS_VISIBLE.includes(col.key))
)
const errVisibleColumnKeys = computed(() =>
  errAllColumns.value
    .filter((col) => ERR_ALWAYS_VISIBLE.includes(col.key) || !errHiddenColumns.has(col.key))
    .map((col) => col.key)
)
const isErrColumnVisible = (key: string) => !errHiddenColumns.has(key)
const toggleErrColumn = (key: string) => {
  if (errHiddenColumns.has(key)) errHiddenColumns.delete(key)
  else errHiddenColumns.add(key)
  localStorage.setItem(ERR_HIDDEN_COLUMNS_KEY, JSON.stringify([...errHiddenColumns]))
}
const loadSavedErrColumns = () => {
  try {
    const saved = localStorage.getItem(ERR_HIDDEN_COLUMNS_KEY)
    const values = saved ? (JSON.parse(saved) as string[]) : ERR_DEFAULT_HIDDEN_COLUMNS
    values.forEach((key) => errHiddenColumns.add(key))
  } catch {
    ERR_DEFAULT_HIDDEN_COLUMNS.forEach((key) => errHiddenColumns.add(key))
  }
}

// 列设置下拉按当前 tab 分发
const currentToggleableColumns = computed(() =>
  activeTab.value === 'errors' ? errToggleableColumns.value : toggleableColumns.value
)
const isCurrentColumnVisible = (key: string) =>
  activeTab.value === 'errors' ? isErrColumnVisible(key) : isColumnVisible(key)
const toggleCurrentColumn = (key: string) => {
  if (activeTab.value === 'errors') toggleErrColumn(key)
  else toggleColumn(key)
}

const { open: showColumnDropdown, root: columnDropdownRef, style: columnMenuStyle } = useToolbarMenu(208)
watch(activeTab, () => { showColumnDropdown.value = false })

const loadApiKeys = async () => {
  const firstPage = await keysAPI.list(1, 100)
  const keys = [...firstPage.items]
  for (let page = 2; page <= firstPage.pages && keys.length > 0; page++) {
    const response = await keysAPI.list(page, 100)
    if (response.items.length === 0) break
    keys.push(...response.items)
  }
  return keys
}

const loadFilterOptions = async () => {
  try {
    const [keys, availableGroups] = await Promise.all([
      loadApiKeys(),
      userGroupsAPI.getAvailable(),
    ])
    apiKeys.value = keys
    groups.value = availableGroups
  } catch (error) {
    console.error('Failed to load usage filter options:', error)
  }
}

const resetErrorRows = () => {
  errorPage.value = 1
  if (activeTab.value === 'errors') {
    void loadErrors()
  } else {
    ++errorReqSeq
    errorLoading.value = false
    errorRows.value = []
    errorTotal.value = 0
  }
}

const loadErrors = async () => {
  const seq = ++errorReqSeq
  errorLoading.value = true
  try {
    const resp = await usageAPI.listMyErrorRequests({
      page: errorPage.value,
      page_size: errorPageSize.value,
      start_date: startDate.value,
      end_date: endDate.value,
      model: (errorFilter.value.model ?? '').trim() || undefined,
      category: errorFilter.value.category || undefined,
      api_key_id: errorFilter.value.api_key_id ?? undefined,
      status_code: errorFilter.value.status_code ?? undefined,
      sort_by: errorSortBy.value,
      sort_order: errorSortOrder.value,
    })
    if (seq !== errorReqSeq) return
    errorRows.value = resp.items
    errorTotal.value = resp.total
  } catch (error) {
    if (seq !== errorReqSeq) return
    errorRows.value = []
    errorTotal.value = 0
    console.error('[UsageView] loadErrors failed:', error)
    appStore.showError(t('usage.errors.failedToLoad'))
  } finally {
    if (seq === errorReqSeq) errorLoading.value = false
  }
}

const onErrorSort = (sortBy: string, sortOrder: 'asc' | 'desc') => {
  errorSortBy.value = sortBy
  errorSortOrder.value = sortOrder
  errorPage.value = 1
  void loadErrors()
}

const onErrorPage = (page: number) => {
  errorPage.value = page
  void loadErrors()
}

const onErrorPageSize = (pageSize: number) => {
  errorPageSize.value = pageSize
  errorPage.value = 1
  void loadErrors()
}

const switchToErrors = () => {
  activeTab.value = 'errors'
  if (errorRows.value.length === 0) void loadErrors()
}

onMounted(() => {
  loadSavedColumns()
  loadSavedErrColumns()
  void loadFilterOptions()
  refreshData()
})

onUnmounted(() => {
  ++chartReqSeq
  ++statsReqSeq
  ++modelStatsReqSeq
  ++errorReqSeq
  abortController?.abort()
  exportController?.abort()
})

watch(endpointDistributionSource, () => {
  // Endpoint source switching is handled by the chart component using already loaded stats.
})
</script>

<style scoped>
.usage-filters {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr));
  align-items: end;
  gap: .75rem 1rem;
}
.usage-filters .console-toolbar { grid-column: 1 / -1; }
/* Keep actions at the end of the last filter row when space allows. */
@container (min-width: 59rem) {
  .usage-filters .console-toolbar { grid-column: span 2 / -1; }
  .error-filters { grid-template-columns: repeat(4, minmax(0, 1fr)) auto; }
  .error-filters .console-toolbar { grid-column: auto; }
}
</style>
