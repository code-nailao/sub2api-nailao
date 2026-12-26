<template>
  <div
    ref="accountTableRef"
    class="flex min-h-0 flex-1 flex-col overflow-hidden"
    :aria-busy="busy"
    :inert="busy && accounts.length > 0"
  >
    <DataTable
      ref="dataTableRef"
      :columns="cols"
      :data="accounts"
      :loading="loading && accounts.length === 0"
      row-key="id"
      :server-side-sort="true"
      @sort="handleSort"
      default-sort-key="name"
      default-sort-order="asc"
      :sort-storage-key="ACCOUNT_SORT_STORAGE_KEY"
      :estimate-row-height="156"
      :overscan="5"
      :virtualize-threshold="50"
    >
      <template #header-select>
        <AccountSelectionCheckbox :selection="selection" :rows="accounts" />
      </template>
      <template #cell-select="{ row }">
        <AccountSelectionCheckbox :selection="selection" :row="row" />
      </template>
      <template #cell-id="{ value }">
        <span class="font-mono text-xs text-gray-500 dark:text-gray-400">#{{ value }}</span>
      </template>
      <template #cell-name="{ row, value }">
        <div class="flex flex-col">
          <div class="flex items-center gap-1">
            <HelpTooltip
              v-if="accountHomepageUrl(row)"
              :content="accountHomepageUrl(row)"
              width-class="w-max max-w-sm break-all"
              class="-ml-1"
            >
              <template #trigger>
                <a
                  :href="accountHomepageUrl(row)"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="border-b border-dotted border-gray-300 font-medium text-gray-900 dark:border-dark-600 dark:text-white"
                >
                  {{ value }}
                </a>
              </template>
            </HelpTooltip>
            <span v-else class="font-medium text-gray-900 dark:text-white">{{ value }}</span>
            <button
              v-if="row.type === 'apikey' || (row.platform === 'antigravity' && row.type === 'upstream')"
              type="button"
              class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-blue-600 hover:bg-blue-50 disabled:opacity-50 dark:text-blue-400 dark:hover:bg-blue-900/30"
              :title="t('admin.accounts.upstreamBilling.saveGroup')"
              :aria-label="t('admin.accounts.upstreamBilling.saveGroup')"
              :disabled="syncingUpstreamGroup.has(row.id)"
              @click.stop="syncUpstreamGroup(row)"
            >
              <Icon name="refresh" size="xs" :class="{ 'animate-spin': syncingUpstreamGroup.has(row.id) }" />
            </button>
          </div>
          <span
            v-if="accountDisplayEmail(row)"
            class="text-xs text-gray-500 dark:text-gray-400 truncate max-w-[200px]"
            :title="accountDisplayEmail(row) + (row.parent_chatgpt_account_id ? ' · ' + row.parent_chatgpt_account_id : '')"
          >
            {{ accountDisplayEmail(row) }}
          </span>
          <div v-if="row.platform === 'openai' && list.columns.isColumnVisible('quality_probe')" class="min-h-[1.625rem] min-w-40">
            <AccountProbeCell
              v-if="showProbe(qualityRows[row.id])"
              :name="row.name"
              :summary="qualityRows[row.id]"
              :schedulable="row.schedulable"
              :loading="busy || quality.loading.value"
              :unavailable="quality.errors.value.has(row.id)"
              @retry="quality.retrySummary"
              @open="dialogs.open({ kind: 'probe', account: row })"
            />
          </div>
        </div>
      </template>
      <template #cell-notes="{ value }">
        <span v-if="value" :title="value" class="block max-w-xs truncate text-sm text-gray-600 dark:text-gray-300">{{ value }}</span>
        <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
      </template>
      <template #cell-platform_type="{ row }">
        <AccountPlatformCell :row="row" />
      </template>
      <template #header-quality_metrics="{ column }">
        <div class="flex items-center gap-1">
          {{ column.label }}
          <span class="text-[11px] font-normal text-muted">{{ t('admin.accounts.quality.windowShort', { hours: windowHours }) }}</span>
          <HelpTooltip :content="metricWindowHint" width-class="w-64" />
          <button
            v-if="metrics.failed.value && !metrics.loading.value"
            type="button"
            class="inline-flex size-6 shrink-0 items-center justify-center text-muted hover:text-primary"
            :title="t('admin.accounts.quality.metricsRetryPage')"
            :aria-label="t('admin.accounts.quality.metricsRetryPage')"
            @click.stop="metrics.refresh"
          >
            <Icon name="refresh" size="xs" aria-hidden="true" />
          </button>
        </div>
      </template>
      <template #cell-quality_metrics="{ row }">
        <span v-if="row.platform !== 'openai'" class="text-gray-400">—</span>
        <div v-else class="min-h-20 w-[8.5rem] max-w-full">
          <AccountQualityCell
            v-if="showMetrics(row.id)"
            :metrics="metricRows[row.id]?.metrics"
            :status="metricRows[row.id]?.metrics_status"
            :window-hours="windowHours"
            :loading="metrics.loading.value"
            :retrying="metricRetryingIds.has(row.id)"
            :as-of="metricRows[row.id]?.asOf ?? ''"
            :unavailable="metricErrors.has(row.id) || !!metricRows[row.id]?.unavailable"
            @retry="metrics.retry(row.id)"
          />
        </div>
      </template>
      <template #cell-capacity="{ row }">
        <AccountCapacityCell :account="row" />
      </template>
      <template #cell-upstream_balance="{ row }">
        <AccountBalanceCell
          :summary="balances.summaries.value[row.id]"
          :supported="balances.supported(row)"
          :loading="balances.loading.value"
          :unavailable="balances.unavailable.value"
          @configure="dialogs.open({ kind: 'balance', account: row })"
        />
      </template>
      <template #cell-status="{ row }">
        <div class="flex items-center gap-1.5">
          <AccountStatusIndicator :account="row" @show-temp-unsched="dialogs.open({ kind: 'temp', account: $event })" />
        </div>
      </template>
      <template #cell-schedulable="{ row }">
        <div class="flex min-h-16 min-w-24 flex-col items-start gap-1.5 max-sm:items-end">
          <button role="switch" :aria-checked="row.schedulable" @click="handleToggleSchedulable(row)" :disabled="togglingSchedulable === row.id" class="relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50 dark:focus:ring-offset-dark-800" :class="[row.schedulable ? 'bg-primary-500 hover:bg-primary-600' : 'bg-gray-200 hover:bg-gray-300 dark:bg-dark-600 dark:hover:bg-dark-500']" :title="row.schedulable ? t('admin.accounts.schedulableEnabled') : t('admin.accounts.schedulableDisabled')">
            <span class="pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out" :class="[row.schedulable ? 'translate-x-4' : 'translate-x-0']" />
          </button>
          <span v-if="!row.schedulable" class="text-[11px] leading-4 text-muted">{{ t('admin.accounts.quality.stopped') }}</span>
          <button
            v-else-if="row.platform === 'openai' && quality.rows.value[row.id]?.isolated"
            type="button"
            aria-haspopup="dialog"
            class="inline-flex flex-col items-start gap-0.5 rounded text-[11px] leading-4 text-amber-700 transition-colors hover:text-amber-900 focus-visible:outline-primary dark:text-amber-400 dark:hover:text-amber-300"
            :title="t('admin.accounts.quality.reserveHint')"
            @click.stop="dialogs.open({ kind: 'probe', account: row, schedule: true })"
          >
            <span class="inline-flex items-center gap-1 font-medium"><Icon name="shield" size="xs" aria-hidden="true" />{{ t('admin.accounts.quality.reserve') }}</span>
            <span class="tabular-nums">{{ !quality.rows.value[row.id].scheduled
              ? t('admin.accounts.quality.paused')
              : t('admin.accounts.quality.recovering', { n: quality.rows.value[row.id].correct_streak }) }}</span>
          </button>
          <button
            v-if="quality.errors.value.has(row.id) && !list.columns.isColumnVisible('quality_probe')"
            type="button" class="text-xs text-muted" @click.stop="quality.retrySummary"
          >{{ t('admin.accounts.quality.retry') }}</button>
        </div>
      </template>
      <template #cell-today_stats="{ row }">
        <AccountTodayStatsCell
          :stats="todayStatsByAccountId[String(row.id)] ?? null"
          :loading="todayStatsLoading"
          :error="todayStatsError"
        />
      </template>
      <template #cell-groups="{ row }">
        <AccountGroupsCell :groups="accountGroupsForRow(row)" :max-display="4" />
      </template>
      <template #header-usage="{ column }">
        <div class="flex items-center">
          <span>{{ column.label }}</span>
          <HelpTooltip :content="t('admin.accounts.usageWindowsHint')" width-class="w-72" />
        </div>
      </template>
      <template #cell-usage="{ row }">
        <AccountUsageCell
          :account="row"
          :today-stats="todayStatsByAccountId[String(row.id)] ?? null"
          :today-stats-loading="todayStatsLoading"
          :manual-refresh-token="usageManualRefreshToken"
          :batched-usage="usageBatchByAccountId[String(row.id)] ?? null"
          :batched-usage-error="usageBatchErrorByAccountId[String(row.id)] ?? null"
          :batched-usage-loading="usageBatchLoadingByAccountId[String(row.id)] === true"
          :request-batched-usage="isDesktopViewport ? queueBatchedUsage : null"
          @account-updated="handleAccountUpdated"
          @account-error="handleAccountError"
          @usage-loaded="handleAccountUsageLoaded(row.id, $event)"
        />
      </template>
      <template #cell-proxy="{ row }">
        <div class="flex flex-col gap-1">
          <div v-if="row.proxy" class="flex items-center gap-2">
            <span class="text-sm text-gray-700 dark:text-gray-300">{{ row.proxy.name }}</span>
            <span v-if="row.proxy.country_code" class="text-xs text-gray-500 dark:text-gray-400">
              ({{ row.proxy.country_code }})
            </span>
          </div>
          <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
          <div v-if="row.proxy && row.proxy.expires_at" class="flex items-center gap-2 text-xs">
            <span class="text-gray-600 dark:text-gray-300">{{ formatDateTime(row.proxy.expires_at) }}</span>
            <span :class="proxyExpiryBadge(row.proxy)">{{ proxyExpiryText(row.proxy) }}</span>
          </div>
          <div v-if="row.proxy_fallback_origin_id" class="flex items-center gap-1">
            <span class="inline-flex items-center px-1.5 py-0.5 rounded text-xs font-medium bg-yellow-100 text-yellow-800 dark:bg-yellow-900 dark:text-yellow-200" :title="t('admin.accounts.fallbackActiveTip', { origin: row.proxy_fallback_origin_name })">
              {{ t('admin.accounts.fallbackActive') }}
            </span>
            <button class="text-xs px-1.5 py-0.5 rounded border border-gray-300 dark:border-dark-600 text-gray-600 dark:text-gray-300 hover:bg-gray-100 dark:hover:bg-dark-700" @click="onRevertFallback(row)">{{ t('admin.accounts.revertProxy') }}</button>
          </div>
        </div>
      </template>
      <template #cell-rate_multiplier="{ row }">
        <span class="inline-flex items-center gap-1 text-sm font-mono text-gray-700 dark:text-gray-300">
          <span>{{ formatMultiplier(row.rate_multiplier ?? 1) }}x</span>
          <span
            v-if="row.extra?.upstream_billing_rate_sync_enabled === true"
            class="inline-flex cursor-help text-emerald-600 dark:text-emerald-400"
            :aria-label="t('admin.accounts.upstreamBilling.syncedRateTooltip')"
            :title="t('admin.accounts.upstreamBilling.syncedRateTooltip')"
            data-testid="account-rate-sync-indicator"
          >
            <Icon name="sync" size="xs" />
          </span>
        </span>
      </template>
      <template #header-upstream_billing_rate="{ column }">
        <div class="flex items-center gap-1">
          <span>{{ column.label }}</span>
          <span @click.stop>
            <HelpTooltip :content="t('admin.accounts.upstreamBilling.trustWarning')" width-class="w-80" />
          </span>
        </div>
      </template>
      <template #cell-upstream_billing_rate="{ row }">
        <UpstreamBillingRateCell
          :account="row"
          :global-probe-enabled="upstreamBillingProbeGloballyEnabled"
          :now="upstreamBillingNow"
          :probing="probingUpstreamBilling.has(row.id)"
          @probe="handleProbeUpstreamBilling(row)"
        />
      </template>
      <template #cell-priority="{ row }">
        <AccountPriorityCell
          :ref="cell => registerQuickEditCell('priority', row.id, cell)"
          :account="row"
          :saving="accountQuickSaves.priority.has(row.id)"
          :persist="persistPriority"
          :edit-locked="isQuickEditLocked(row.id)"
          @error="(message: string) => appStore.showError(message)"
        />
      </template>
      <template #header-load_factor="{ column }">
        <div class="flex items-center gap-1">
          <span>{{ column.label }}</span>
          <HelpTooltip :content="t('admin.accounts.loadFactorQuick.hint')" width-class="w-80" />
        </div>
      </template>
      <template #cell-load_factor="{ row }">
        <AccountLoadFactorCell
          :ref="cell => registerQuickEditCell('load_factor', row.id, cell)"
          :account="row"
          :saving="accountQuickSaves.load_factor.has(row.id)"
          :persist="persistLoadFactor"
          :edit-locked="isQuickEditLocked(row.id)"
          @error="(message: string) => appStore.showError(message)"
        />
      </template>
      <template #header-scheduler_score="{ column }">
        <div class="flex items-center">
          <span>{{ column.label }}</span>
          <HelpTooltip :content="t('admin.accounts.schedulerScore.hint')" width-class="w-80" />
        </div>
      </template>
      <template #cell-scheduler_score="{ row }">
        <div v-if="getSchedulerScoreRows(row).length" class="flex min-w-[7rem] flex-col gap-0.5 font-mono text-[11px] leading-4">
          <div
            v-for="score in getSchedulerScoreRows(row)"
            :key="String(score.group_id)"
            class="flex items-center gap-1 whitespace-nowrap text-gray-700 dark:text-gray-300"
            :title="`${formatSchedulerScoreGroup(score)} / ${formatSchedulerScore(score.base_score)} / ${formatStickySchedulerScore(score)}`"
          >
            <span class="max-w-[4.75rem] truncate text-gray-500 dark:text-dark-400">{{ formatSchedulerScoreGroup(score) }}</span>
            <span class="text-gray-300 dark:text-gray-600">/</span>
            <span>{{ formatSchedulerScore(score.base_score) }}</span>
            <span class="text-gray-300 dark:text-gray-600">/</span>
            <span class="text-primary-700 dark:text-primary-300">{{ formatStickySchedulerScore(score) }}</span>
          </div>
        </div>
        <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
      </template>
      <template #cell-last_used_at="{ value }">
        <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatRelativeTime(value) }}</span>
      </template>
      <template #cell-created_at="{ value }">
        <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatDateTime(value) }}</span>
      </template>
      <template #cell-expires_at="{ row, value }">
        <div class="flex flex-col items-start gap-1">
          <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatExpiresAt(value) }}</span>
          <div v-if="isExpired(value) || (row.auto_pause_on_expired && value)" class="flex items-center gap-1">
            <span
              v-if="isExpired(value)"
              class="inline-flex items-center rounded-md bg-amber-100 px-2 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
            >
              {{ t('admin.accounts.expired') }}
            </span>
            <span
              v-if="row.auto_pause_on_expired && value"
              class="inline-flex items-center rounded-md bg-emerald-100 px-2 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
            >
              {{ t('admin.accounts.autoPauseOnExpired') }}
            </span>
          </div>
        </div>
      </template>
      <template #cell-actions="{ row }">
        <div class="flex items-center gap-1">
          <!-- Keep focus in an inline input until handleEdit discards its unconfirmed text. -->
          <button
            @pointerdown.prevent
            @click="editAccount(row, $event)"
            :data-edit-row="row.id"
            :disabled="openingEditAccount !== null"
            :aria-busy="openingEditAccount === row.id"
            class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-dark-700 dark:hover:text-primary-400"
          >
            <Icon name="edit" size="sm" />
            <span class="text-xs">{{ t('common.edit') }}</span>
          </button>
          <button @click="dialogs.open({ kind: 'delete', account: row })" class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400">
            <Icon name="trash" size="sm" />
            <span class="text-xs">{{ t('common.delete') }}</span>
          </button>
          <button @click="dialogs.openMenu(row, $event)" class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:hover:bg-dark-700 dark:hover:text-white">
            <Icon name="more" size="sm" />
            <span class="text-xs">{{ t('common.more') }}</span>
          </button>
        </div>
      </template>
    </DataTable>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useSwipeSelect } from '@/composables/useSwipeSelect'
import DataTable from '@/components/common/DataTable.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import AccountStatusIndicator from '@/components/account/AccountStatusIndicator.vue'
import AccountUsageCell from '@/components/account/AccountUsageCell.vue'
import AccountTodayStatsCell from '@/components/account/AccountTodayStatsCell.vue'
import AccountGroupsCell from '@/components/account/AccountGroupsCell.vue'
import AccountCapacityCell from '@/components/account/AccountCapacityCell.vue'
import UpstreamBillingRateCell from '@/components/account/UpstreamBillingRateCell.vue'
import AccountPriorityCell from '@/components/account/AccountPriorityCell.vue'
import AccountLoadFactorCell from '@/features/sources/accounts/AccountLoadFactorCell.vue'
import Icon from '@/components/icons/Icon.vue'
import AccountBalanceCell from '@/features/sources/balances/AccountBalanceCell.vue'
import { formatDateTime, formatRelativeTime } from '@/utils/format'
import { proxyExpiryBadgeClass, proxyExpiryLabelKey } from '@/utils/proxyExpiry'
import { sanitizeUrl } from '@/utils/url'
import { formatMultiplier } from '@/utils/formatters'
import type { Account, AccountListItem, AccountSchedulerGroupScore, Proxy as AccountProxy, AdminGroup } from '@/types'
import { ACCOUNT_SORT_STORAGE_KEY } from './accountFilters'
import AccountSelectionCheckbox from './AccountSelectionCheckbox.vue'
import AccountPlatformCell from './AccountPlatformCell.vue'
import AccountQualityCell from './quality/AccountQualityCell.vue'
import AccountProbeCell from './quality/AccountProbeCell.vue'
import type { QualityVisibilityRow } from './quality/visibilityApi'
import type { AccountDialogs } from './useAccountDialogs'
import type { AccountList } from './useAccountList'
import type { AccountRowActions } from './useAccountRowActions'

const { list, actions, dialogs } = defineProps<{
  list: AccountList
  actions: AccountRowActions
  dialogs: AccountDialogs
}>()
const appStore = useAppStore()
const { t } = useI18n()
const { openingEditAccount } = dialogs
const {
  accounts, loading, filterPending, groups, balances, selection, handleSort, quality,
  handleAccountUpdated, handleAccountError
} = list
const { cols } = list.columns
const metrics = quality.metrics
const { rows: metricRows, windowHours, errors: metricErrors, loadingIds: metricRetryingIds } = metrics
const qualityRows = computed<Record<number, QualityVisibilityRow | undefined>>(() => quality.rows.value)
const metricWindowHint = computed(() =>
  t('admin.accounts.quality.window', { duration: t('admin.accounts.quality.windowDuration', windowHours.value) })
)

function showMetrics(id: number): boolean {
  const reading = metricRows.value[id]
  return !reading?.metrics_hidden && !qualityRows.value[id]?.metrics_hidden &&
    Boolean(reading || metricErrors.value.has(id) || metricRetryingIds.value.has(id))
}

function showProbe(row?: QualityVisibilityRow): boolean {
  if (!row?.probe_hidden) return true
  // A manual run may be awaiting review even without a scheduled plan.
  return Boolean(row.scheduled || row.paused_reason || row.isolated ||
    row.recent?.some(point => point.status === 'running' || (point.status === 'unknown' && !point.reviewed)))
}

const { probingUpstreamBilling, upstreamBillingProbeGloballyEnabled, upstreamBillingNow, handleProbeUpstreamBilling } = list.rates
const {
  todayStatsByAccountId, todayStatsLoading, todayStatsError, usageManualRefreshToken,
  usageBatchByAccountId, usageBatchErrorByAccountId, usageBatchLoadingByAccountId,
  isDesktopViewport, queueBatchedUsage, handleAccountUsageLoaded
} = list.usage
const {
  syncingUpstreamGroup, syncUpstreamGroup, togglingSchedulable, handleToggleSchedulable, onRevertFallback,
  registerQuickEditCell, accountQuickSaves, persistPriority, persistLoadFactor, isQuickEditLocked, handleEdit
} = actions
// Inline edits deliberately suppress pointer focus. Remember the exact row
// button across detail loading and return focus only if it is still that row.
let editTrigger: HTMLButtonElement | undefined
function editAccount(row: AccountListItem, event: MouseEvent) {
  editTrigger = event.currentTarget as HTMLButtonElement
  void handleEdit(row)
}
watch(dialogs.active, (current, previous) => {
  if (current?.kind === 'edit') return
  const trigger = editTrigger
  editTrigger = undefined
  if (previous?.kind !== 'edit' || current || !trigger) return
  void nextTick(() => {
    if (!dialogs.active.value && trigger.isConnected && !trigger.disabled &&
        trigger.dataset.editRow === String(previous.account.id)) {
      trigger.focus({ preventScroll: true })
    }
  })
})

const busy = computed(() => loading.value || filterPending.value)

const accountTableRef = ref<HTMLElement | null>(null)
const dataTableRef = ref<InstanceType<typeof DataTable> | null>(null)
useSwipeSelect(accountTableRef, selection, {
  getVirtualizer: () => dataTableRef.value?.virtualizer ?? null,
  getSortedData: () => dataTableRef.value?.sortedData ?? accounts.value,
  getRowId: row => row.id
})

const groupsByID = computed(() => new Map(groups.value.map(group => [group.id, group])))
const accountGroupsForRow = (account: Pick<AccountListItem, 'group_ids'>): AdminGroup[] => {
  const groupIDs = account.group_ids ?? []
  if (groupIDs.length === 0) return []
  return groupIDs.map(id => groupsByID.value.get(id)).filter((group): group is AdminGroup => Boolean(group))
}

// 账号显示邮箱:优先账号自身(extra/credentials),影子账号回退母账号 parent_email。
// 供名称单元格 v-if/标题/文本三处共用,避免同一回退链在模板里重复三次。
function accountDisplayEmail(row: any): string {
  return row.extra?.email_address || row.extra?.email || row.credentials?.email || row.parent_email || ''
}

function accountHomepageUrl(row: Account): string {
  if (row.type !== 'apikey' || typeof row.credentials?.base_url !== 'string') return ''
  const baseUrl = sanitizeUrl(row.credentials.base_url)
  return baseUrl ? new URL(baseUrl).origin : ''
}

const formatSchedulerScore = (value: unknown): string => {
  const num = Number(value)
  if (!Number.isFinite(num)) return '-'
  return num.toFixed(6).replace(/\.?0+$/, '')
}

const formatStickySchedulerScore = (score: AccountSchedulerGroupScore): string => {
  if (!score) return '-'
  if (score.sticky_score_infinity) return '+∞'
  return formatSchedulerScore(score.sticky_score)
}

const getSchedulerScoreRows = (account: Account): AccountSchedulerGroupScore[] => {
  const groupRows = Array.isArray(account.scheduler_scores)
    ? account.scheduler_scores.filter(score => score.group_id != null)
    : []
  if (groupRows.length) return groupRows
  // 未分组账号没有分组维度分数，回退展示后端返回的基础分
  if (account.scheduler_score) {
    return [{ group_id: null, ...account.scheduler_score }]
  }
  return []
}

const formatSchedulerScoreGroup = (score: AccountSchedulerGroupScore): string => {
  if ('group_name' in score && score.group_name) return score.group_name
  if ('group_id' in score && score.group_id != null) return `#${score.group_id}`
  return t('admin.accounts.schedulerScore.ungrouped')
}

const formatExpiresAt = (value: number | null) => {
  if (!value) return '-'
  return formatDateTime(
    new Date(value * 1000),
    {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false
    },
    'sv-SE'
  )
}
const isExpired = (value: number | null) => {
  if (!value) return false
  return value * 1000 <= Date.now()
}
// 所绑定代理的有效期(逻辑同 /admin/proxies,见 utils/proxyExpiry)
const proxyExpiryBadge = (p: AccountProxy): string => proxyExpiryBadgeClass(p.expires_at, p.status)
const proxyExpiryText = (p: AccountProxy): string => {
  const { key, params } = proxyExpiryLabelKey(p.expires_at, p.status)
  return params ? t(key, params) : t(key)
}
</script>
