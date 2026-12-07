<template>
  <AppLayout>
    <div class="mx-auto max-w-[1600px] space-y-3">
      <!-- Counts also act as status filters; avoid repeating a summary row. -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="inline-flex max-w-full flex-wrap gap-1 rounded-xl border border-gray-200 bg-white p-1 dark:border-dark-700 dark:bg-dark-800">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            :aria-pressed="filter === tab.key"
            class="rounded-lg px-3 py-1.5 text-sm font-medium transition-colors"
            :class="filter === tab.key
              ? 'bg-primary-500 text-white shadow-sm'
              : 'text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700'"
            @click="filter = tab.key"
          >
            {{ tab.label }}
            <span
              class="ml-1 rounded-full px-1.5 py-0.5 text-[11px] tabular-nums"
              :class="filter === tab.key ? 'bg-white/20' : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-400'"
            >{{ tab.count }}</span>
          </button>
        </div>
        <div class="ml-auto flex shrink-0 items-center gap-2">
          <span v-if="overview" class="text-xs text-gray-400 dark:text-dark-500" :title="t('upstreamBalances.autoRefresh', { minutes: refreshMinutes })">
            {{ t('upstreamBalances.lastUpdated', { time: generatedLabel }) }}
          </span>
          <button class="btn btn-secondary px-2.5 py-1.5 text-xs" :disabled="loading" @click="load()">
            <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
            {{ t('upstreamBalances.refresh') }}
          </button>
        </div>
      </div>

      <!-- Native filters stay visible; less frequent target edits open a dialog. -->
      <div class="flex flex-wrap items-center gap-2">
        <SearchInput
          v-model="search"
          :placeholder="t('upstreamBalances.searchPlaceholder')"
          class="min-w-[180px] flex-1"
        />
        <Select
          :model-value="includeGroup"
          :options="groupSelectOptions"
          :aria-label="t('upstreamBalances.includeGroup')"
          :searchable="false"
          class="w-36"
          @update:model-value="includeGroup = normalizeGroupValue($event)"
        />
        <button
          type="button"
          class="btn btn-secondary gap-2 text-sm"
          :class="excludedGroups.length ? 'border-primary-500 text-primary-600 dark:text-primary-400' : ''"
          :title="excludedGroupNames"
          @click="exclusionsOpen = true"
        >
          {{ t('upstreamBalances.excludeGroup') }}
          <span v-if="excludedGroups.length" class="rounded-full bg-primary-50 px-1.5 text-xs tabular-nums dark:bg-primary-500/10">{{ excludedGroups.length }}</span>
          <Icon name="chevronDown" size="sm" />
        </button>
        <Select
          :model-value="statusFilter"
          :options="statusSelectOptions"
          :aria-label="t('upstreamBalances.statusAll')"
          :searchable="false"
          class="w-40"
          @update:model-value="applyStatusFilter"
        />
        <button
          class="btn btn-secondary max-w-full gap-2 text-sm"
          :title="targets.map(targetHoursLabel).join(' / ')"
          @click="targetsOpen = true"
        >
          {{ t('upstreamBalances.targetsLabel') }}
          <span class="max-w-28 truncate text-xs text-gray-500 dark:text-dark-400">{{ targets.map(targetHoursLabel).join(' / ') }}</span>
          <Icon name="chevronDown" size="sm" />
        </button>
        <Select
          v-model="rateHours"
          :options="rateWindowOptions"
          :searchable="false"
          :aria-label="t('upstreamBalances.rateWindow')"
          class="w-36"
        />
        <Select
          v-model="coverageTarget"
          :options="coverageOptions"
          :searchable="false"
          :aria-label="t('upstreamBalances.coverageLabel')"
          class="w-36"
        />
        <button
          v-if="hasActiveFilters"
          class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
          @click="resetFilters"
        >{{ t('upstreamBalances.resetFilters') }}</button>
        <button
          v-if="sortKey"
          class="btn btn-secondary px-2.5 py-1 text-xs"
          :title="t('upstreamBalances.groupOrderHint')"
          @click="resetGroupOrder"
        >{{ t('upstreamBalances.groupOrder') }}</button>
      </div>

      <!-- Error -->
      <div
        v-if="error"
        class="card flex items-center gap-3 border-l-4 border-l-red-500 px-4 py-3 text-sm text-red-600 dark:text-red-400"
      >
        <Icon name="exclamationTriangle" size="md" />
        {{ error }}
      </div>

      <!-- Native table: group-ordered sections, filters, inline rename -->
      <div class="card overflow-hidden lg:flex lg:h-[calc(100vh-17rem)] lg:min-h-[380px] lg:flex-col">
        <DataTable
          ref="tableRef"
          :columns="columns"
          :data="tableRows"
          :loading="loading && !overview"
          row-key="key"
          :server-side-sort="true"
          :estimate-row-height="104"
          :virtualize-threshold="300"
          @sort="handleSort"
        >
          <template #cell-name="{ row }">
            <div class="min-w-[200px] max-w-[300px] whitespace-normal">
              <div
                v-if="row.group_first"
                class="mb-2 flex items-center gap-2 border-b border-gray-200 pb-1.5 dark:border-dark-700"
              >
                <PlatformIcon
                  v-if="row.group_id !== null && groupsByID.get(row.group_id)?.platform"
                  :platform="groupsByID.get(row.group_id)?.platform"
                  size="sm"
                  class="text-gray-500 dark:text-dark-400"
                />
                <span class="text-[11px] font-semibold uppercase tracking-wider text-gray-500 dark:text-dark-400">{{ row.group_label }}</span>
                <span class="rounded-full bg-gray-100 px-1.5 py-0.5 text-[11px] tabular-nums text-gray-500 dark:bg-dark-700 dark:text-dark-400">
                  {{ row.group_count }}
                </span>
              </div>
              <div class="flex flex-wrap items-center gap-1.5">
                <a
                  v-if="overviewSiteURL(row)"
                  :href="overviewSiteURL(row)!"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="group inline-flex min-w-0 max-w-full items-center gap-1 font-medium text-gray-900 hover:text-primary-600 hover:underline dark:text-white dark:hover:text-primary-400"
                  :title="t('upstreamBalances.openSite')"
                >
                  <span class="truncate">{{ row.name }}</span>
                  <Icon name="arrowRight" size="sm" class="shrink-0 text-gray-300 group-hover:text-primary-500 dark:text-dark-500" />
                </a>
                <button
                  v-else
                  class="truncate text-left font-medium text-gray-900 hover:text-primary-600 hover:underline dark:text-white dark:hover:text-primary-400"
                  :title="t('upstreamBalances.configureSite')"
                  @click="openBalance(row, 'query')"
                >{{ row.name }}</button>
                <span class="rounded px-1.5 py-0.5 text-[11px] font-medium" :class="kindBadge(row.kind)">{{ kindLabel(row) }}</span>
                <button
                  v-if="row.kind === 'candidate'"
                  type="button"
                  class="rounded px-1.5 py-0.5 text-xs font-medium text-primary-600 hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-500/10"
                  @click="openMerge(row)"
                >{{ t('upstreamBalances.merge') }}</button>
                <span v-if="row.ip_only" class="rounded bg-violet-50 px-1.5 py-0.5 text-[11px] text-violet-600 dark:bg-violet-500/10 dark:text-violet-400">{{ t('upstreamBalances.ipLinked') }}</span>
                <button
                  class="rounded p-0.5 text-gray-300 hover:bg-gray-100 hover:text-primary-600 dark:text-dark-500 dark:hover:bg-dark-700 dark:hover:text-primary-400"
                  :title="t('upstreamBalances.rename')"
                  :aria-label="t('upstreamBalances.rename')"
                  @click.stop="openRename(row)"
                >
                  <Icon name="edit" size="sm" />
                </button>
              </div>
              <div v-if="groupsForRow(row).length" class="mt-1 flex flex-wrap items-center gap-1">
                <span
                  v-for="group in groupsForRow(row).slice(0, 2)"
                  :key="group.id"
                  class="rounded px-1 py-0.5 text-[11px]"
                  :class="groupChipClass(group)"
                  :title="group.name"
                >{{ group.name }}</span>
                <span
                  v-if="groupsForRow(row).length > 2"
                  class="rounded bg-gray-100 px-1 py-0.5 text-[11px] text-gray-500 dark:bg-dark-700 dark:text-dark-400"
                  :title="groupsForRow(row).map((group) => group.name).join(' · ')"
                >+{{ groupsForRow(row).length - 2 }}</span>
              </div>
              <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-gray-500 dark:text-dark-400">
                <span>{{ t('upstreamBalances.members', { count: row.members.length }) }}</span>
                <span v-for="host in memberHosts(row).slice(0, 2)" :key="host" class="truncate font-mono" :title="host">{{ host }}</span>
                <span v-if="memberHosts(row).length > 2">+{{ memberHosts(row).length - 2 }}</span>
              </div>
              <p v-if="row.name_stale && row.suggested_name" class="mt-1 text-xs text-amber-600 dark:text-amber-400">
                {{ t('upstreamBalances.suggestedName', { name: row.suggested_name }) }}
              </p>
              <button
                v-if="row.members.length > 1"
                class="mt-1 text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
                @click.stop="toggleMembers(row.key)"
              >
                {{ expanded.has(row.key) ? t('upstreamBalances.collapse') : t('upstreamBalances.expand') }}
              </button>
              <ul
                v-if="expanded.has(row.key)"
                class="mt-2 space-y-1 rounded-lg bg-gray-50 p-2 dark:bg-dark-900/50"
              >
                <li
                  v-for="member in row.members"
                  :key="member.account_id"
                  class="flex items-center justify-between gap-2 text-xs text-gray-600 dark:text-dark-300"
                >
                  <router-link
                    :to="{ path: '/admin/accounts', query: { search: member.name } }"
                    class="truncate hover:text-primary-600 hover:underline dark:hover:text-primary-400"
                    :title="member.name"
                  >{{ member.name }}</router-link>
                  <span class="flex shrink-0 items-center gap-1.5 text-[11px] text-gray-400 dark:text-dark-500">
                    <span v-if="member.representative" class="rounded bg-primary-50 px-1 py-0.5 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400">{{ t('upstreamBalances.memberRepresentative') }}</span>
                    <span :class="member.schedulable ? 'text-emerald-600 dark:text-emerald-400' : ''">{{ memberStatusLabel(member) }}</span>
                  </span>
                </li>
              </ul>
            </div>
          </template>

          <template #cell-balance="{ row }">
            <AccountBalanceCell
              :summary="overviewBalanceSummary(row)"
              :supported="true"
              @configure="openBalance(row)"
            />
            <p class="mt-1 text-[11px] text-gray-400 dark:text-dark-500">{{ sourceLabel(row) }}</p>
          </template>

          <template #cell-rate="{ row }">
            <p v-if="rateText(row)" class="font-medium tabular-nums text-gray-900 dark:text-white">
              {{ row.rate_source === 'measured'
                ? t('upstreamBalances.perHour', { amount: rateText(row), unit: walletRateUnit(row) || '' })
                : t('upstreamBalances.rateCost', { amount: rateText(row) }) }}
            </p>
            <p v-else class="text-gray-400 dark:text-dark-500">—</p>
            <p class="mt-0.5 text-[11px] text-gray-400 dark:text-dark-500" :title="rateDetails(row)">
              {{ rateCaption(row) }}
            </p>
          </template>

          <template #cell-hours="{ row }">
            <p class="text-base font-semibold tabular-nums" :class="hoursTone(row)" :title="runwayHint(row)">
              {{ hoursLabel(row) }}
            </p>
            <div v-if="walletRunwayHours(row, balanceNow) !== null" class="mt-1.5 h-1.5 w-24 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
              <div
                class="h-full rounded-full transition-all"
                :class="barTone(row)"
                :style="{ width: coveragePercent(row, coverageTarget, balanceNow) + '%' }"
              />
            </div>
            <p v-if="walletRunwayHours(row, balanceNow) !== null" class="mt-1 text-[11px] text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.coverageTarget', { hours: targetHoursLabel(coverageTarget) }) }}</p>
          </template>

          <template #cell-shortfall="{ row }">
            <div class="flex max-w-[150px] flex-wrap gap-x-3 gap-y-1 text-[11px] tabular-nums">
              <span
                v-for="item in shortfallsFor(row)"
                :key="item.hours"
                class="whitespace-nowrap"
                :title="item.value === null
                  ? runwayHint(row) || t('upstreamBalances.noRate')
                  : item.value <= 0
                    ? t('upstreamBalances.covered')
                    : '+' + estimateText(item.value) + ' ' + (row.balance?.unit || '')"
              >
                <span class="text-gray-400 dark:text-dark-500">{{ targetHoursLabel(item.hours) }}</span>
                <span class="ml-0.5" :class="shortfallTone(item.value)">
                  <template v-if="item.value === null">—</template>
                  <template v-else-if="item.value <= 0">✓</template>
                  <template v-else>+{{ estimateText(item.value) }}</template>
                </span>
              </span>
            </div>
          </template>

          <template #cell-alert="{ row }">
            <div class="max-w-[160px] whitespace-normal">
              <p v-if="row.alert_threshold" class="mb-1 text-xs tabular-nums" :class="walletBelowThreshold(row, balanceNow) ? 'font-medium text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-dark-400'">
                {{ t('upstreamBalances.thresholdValue', { amount: row.alert_threshold, unit: row.alert_unit || '' }) }}
                <span v-if="walletBelowThreshold(row, balanceNow)">· {{ t('upstreamBalances.belowThreshold') }}</span>
              </p>
              <p v-else class="mb-1 text-xs text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.noThreshold') }}</p>
              <div class="flex flex-wrap gap-1">
                <span
                  v-for="reason in visibleReasons(row)"
                  :key="reason"
                  class="whitespace-nowrap rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-dark-300"
                >{{ reasonText(reason) }}</span>
                <span
                  v-if="hiddenReasonCount(row) > 0"
                  class="whitespace-nowrap rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-500 dark:bg-dark-700 dark:text-dark-400"
                  :title="hiddenReasons(row).map(reasonText).join(' · ')"
                >+{{ hiddenReasonCount(row) }}</span>
              </div>
            </div>
          </template>

          <template #empty>
            <div class="flex flex-col items-center gap-2 py-6 text-sm text-gray-400 dark:text-dark-500">
              <Icon name="inbox" size="xl" class="h-10 w-10" />
              <span>{{ emptyLabel }}</span>
              <div v-if="rows.length" class="flex flex-wrap justify-center gap-3">
                <button v-if="hasActiveFilters" class="text-primary-600 hover:underline dark:text-primary-400" @click="resetFilters">{{ t('upstreamBalances.resetFilters') }}</button>
                <button v-if="excludedGroups.length" class="text-primary-600 hover:underline dark:text-primary-400" @click="exclusionsOpen = true">{{ t('upstreamBalances.reviewExclusions') }}</button>
              </div>
            </div>
          </template>
        </DataTable>
      </div>
    </div>

    <BaseDialog
      :show="exclusionsOpen"
      :title="t('upstreamBalances.excludeGroup')"
      width="narrow"
      @close="exclusionsOpen = false"
    >
      <p class="mb-3 text-sm text-gray-500 dark:text-dark-400">{{ t('upstreamBalances.exclusionHint') }}</p>
      <p v-if="groupsError" role="alert" class="mb-3 text-sm text-red-600">{{ t('upstreamBalances.groupsFailed') }}</p>
      <div class="max-h-80 overflow-y-auto rounded-lg border border-gray-200 dark:border-dark-700">
        <label
          v-for="option in exclusionOptions"
          :key="option.value"
          class="flex cursor-pointer items-center gap-3 border-b border-gray-100 px-3 py-2.5 last:border-0 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-800"
        >
          <input v-model="excludedGroups" type="checkbox" :value="option.value" class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-500 focus:ring-primary-500 dark:border-dark-500" />
          <PlatformIcon v-if="option.platform" :platform="option.platform" size="sm" class="shrink-0" />
          <span v-else class="h-4 w-4 shrink-0" aria-hidden="true" />
          <span class="min-w-0 flex-1 break-words text-sm">{{ option.label }}</span>
          <span class="text-xs tabular-nums text-gray-400">{{ option.count }}</span>
        </label>
      </div>
      <p class="mt-3 text-xs text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.exclusionSharedHint') }}</p>
      <template #footer>
        <button class="btn btn-secondary" :disabled="!excludedGroups.length" @click="excludedGroups = []">{{ t('upstreamBalances.clearExclusions') }}</button>
        <button class="btn btn-primary" @click="exclusionsOpen = false">{{ t('common.close') }}</button>
      </template>
    </BaseDialog>

    <WalletManagementDrawer
      :account="mergeAccount"
      :initial-tab="walletTab"
      :initial-member-ids="mergeMemberIDs"
      @close="mergeAccount = null"
      @changed="load()"
    />

    <BaseDialog
      :show="targetsOpen"
      :title="t('upstreamBalances.targetsLabel')"
      width="narrow"
      @close="targetsOpen = false"
    >
      <p class="mb-4 text-sm text-gray-500 dark:text-dark-400">{{ t('upstreamBalances.targetsHint') }}</p>
      <div class="flex flex-wrap items-center gap-2">
        <button
          v-for="preset in targetPresets"
          :key="preset"
          class="rounded-full border px-2.5 py-0.5 text-xs font-medium tabular-nums transition-colors"
          :class="targets.includes(preset)
            ? 'border-primary-500 bg-primary-50 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400'
            : 'border-gray-200 text-gray-500 hover:border-gray-300 dark:border-dark-600 dark:text-dark-400'"
          :aria-pressed="targets.includes(preset)"
          @click="toggleTarget(preset)"
        >
          {{ targetHoursLabel(preset) }}
        </button>
        <button
          v-for="custom in customTargets"
          :key="custom"
          class="rounded-full border border-primary-500 bg-primary-50 px-2.5 py-0.5 text-xs font-medium tabular-nums text-primary-600 dark:bg-primary-500/10 dark:text-primary-400"
          :title="t('upstreamBalances.removeTarget', { hours: targetHoursLabel(custom) })"
          @click="toggleTarget(custom)"
        >
          {{ targetHoursLabel(custom) }} ×
        </button>
        <input
          v-model="customInput"
          type="number"
          min="0.25"
          max="720"
          step="0.25"
          :placeholder="t('upstreamBalances.customTarget')"
          :aria-label="t('upstreamBalances.customTarget')"
          class="input w-20 py-0.5 text-xs"
          @keyup.enter="addCustomTarget"
        />
        <button class="btn btn-secondary px-2 py-0.5 text-xs" @click="addCustomTarget">
          {{ t('upstreamBalances.addTarget') }}
        </button>
      </div>
      <p class="mt-4 text-xs text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.freshnessHint') }}</p>
      <template #footer>
        <button class="btn btn-primary" @click="targetsOpen = false">{{ t('common.close') }}</button>
      </template>
    </BaseDialog>

    <BaseDialog
      :show="renameKey !== ''"
      :title="t('upstreamBalances.renameTitle')"
      width="narrow"
      @close="closeRename"
    >
      <div class="space-y-3">
        <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('upstreamBalances.renameHint') }}</p>
        <input
          v-model="renameName"
          class="input w-full"
          maxlength="160"
          :disabled="savingThisName"
          :placeholder="renameOriginal"
          @keyup.enter="submitRename"
        />
        <p v-if="renameError" role="alert" class="text-xs text-red-600 dark:text-red-400">{{ renameError }}</p>
        <p v-else-if="savingNameKey" role="status" class="text-xs text-gray-500 dark:text-dark-400">{{ t('common.saving') }}</p>
      </div>
      <template #footer>
        <button class="btn btn-secondary" @click="closeRename">{{ t(savingThisName ? 'common.close' : 'common.cancel') }}</button>
        <button class="btn btn-primary" :disabled="Boolean(savingNameKey) || !renameName.trim()" @click="submitRename">
          {{ t('common.save') }}
        </button>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useIntervalFn } from '@vueuse/core'
import type { AdminGroup, GroupPlatform } from '@/types'
import { adminAPI } from '@/api/admin'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import DataTable from '@/components/common/DataTable.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import WalletManagementDrawer from './WalletManagementDrawer.vue'
import type { BalanceAccount } from './types'
import SearchInput from '@/components/common/SearchInput.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import type { Column } from '@/components/common/types'
import AccountBalanceCell from './AccountBalanceCell.vue'
import {
  DEFAULT_TARGET_HOURS,
  MAX_TARGET_HOURS,
  balanceOverviewAPI,
  coveragePercent,
  estimateText,
  hasFreshWalletBalance,
  hoursText,
  memberHosts,
  matchesOverviewGroups,
  normalizeExcludedGroups,
  overviewBalanceSummary,
  overviewSiteURL,
  normalizeTargetHours,
  primaryGroup,
  rateText,
  walletBelowThreshold,
  walletNoObservedDebit,
  walletRateUnit,
  walletRateUnitMismatch,
  walletRunwayHours,
  rowEnabled,
  rowGroupIDs,
  rowSchedulable,
  severityOf,
  shortfallFor,
  sortRowsByGroup,
  targetHoursLabel,
  type OverviewSeverity,
  type WalletOverview,
  type WalletOverviewKind,
  type WalletOverviewMember,
  type WalletOverviewRow
} from './overview'

type FilterKey = 'all' | 'urgent' | 'unknown' | 'attention' | 'candidate'
type StatusFilter = 'all' | 'enabled' | 'disabled' | 'schedulable' | 'unschedulable'

interface GroupOption {
  platform?: GroupPlatform
  value: number
  label: string
  count: number
}

interface TableRow extends WalletOverviewRow {
  balance_value: number | null
  group_label: string
  group_id: number | null
  group_first: boolean
  group_count: number
}

interface SavedFilters {
  /** Include is a single group; exclusions persist independently of temporary filters. */
  include: number
  exclude: number[]
  status: StatusFilter
}

const { t } = useI18n()

const TARGETS_STORAGE_KEY = 'sources.walletOverview.targets'
const COVERAGE_STORAGE_KEY = 'sources.walletOverview.coverageTarget'
const FILTERS_STORAGE_KEY = 'sources.walletOverview.filters'
const PRESET_TARGETS = [6, 12, 24, 48]
const DEFAULT_COVERAGE_TARGET = 24
const UNGROUPED_FILTER = -1
const STATUS_FILTERS: StatusFilter[] = ['all', 'enabled', 'disabled', 'schedulable', 'unschedulable']
const REASON_KEYS = new Set([
  'balance_unknown', 'balance_stale', 'recharge_within_24h', 'below_alert_threshold',
  'same_site_not_merged', 'ip_linked_unverified', 'wallet_name_legacy', 'no_balance_source'
])

const overview = ref<WalletOverview | null>(null)
const balanceNow = ref(Date.now())
let overviewReceivedAt = performance.now()

// Use the server clock from the snapshot and advance it while the page is open.
// A failed refresh must not let an old snapshot keep producing a forecast.
function updateBalanceClock() {
  const generatedAt = Date.parse(overview.value?.generated_at ?? '')
  balanceNow.value = Number.isFinite(generatedAt) ? generatedAt + performance.now() - overviewReceivedAt : Date.now()
}
watch(overview, () => {
  overviewReceivedAt = performance.now()
  updateBalanceClock()
}, { flush: 'sync' })
useIntervalFn(updateBalanceClock, 30_000)

const groups = ref<AdminGroup[]>([])
const groupsLoaded = ref(false)
const groupsError = ref(false)
const loading = ref(false)
const error = ref('')
const filter = ref<FilterKey>('all')
const search = ref('')
const expanded = ref<Set<string>>(new Set())
const customInput = ref('')
const targets = ref<number[]>(loadTargets())
const targetsOpen = ref(false)
const rateHours = ref<number>(loadNumericPreference('sources.walletOverview.rateHours', [0, 1, 6, 24, 72], 0))
const availableCoverageTargets = computed(() => normalizeTargetHours([...PRESET_TARGETS, ...targets.value]))
const coverageTarget = ref<number>(loadNumericPreference(COVERAGE_STORAGE_KEY, availableCoverageTargets.value, DEFAULT_COVERAGE_TARGET))
const rateWindowOptions = computed<SelectOption[]>(() => [
  { value: 0, label: t('upstreamBalances.rateAuto') },
  ...[1, 6, 24, 72].map(value => ({ value, label: t('upstreamBalances.rateWindowOption', { hours: value }) }))
])
const coverageOptions = computed<SelectOption[]>(() => availableCoverageTargets.value
  .map(value => ({ value, label: t('upstreamBalances.coverageOption', { hours: value }) })))
function loadNumericPreference(key: string, allowed: number[], fallback: number): number {
  try {
    const raw = localStorage.getItem(key)
    if (raw !== null && allowed.includes(Number(raw))) return Number(raw)
  } catch { /* Use defaults if browser storage is unavailable. */ }
  return fallback
}
function saveNumericPreference(key: string, value: number) {
  try { localStorage.setItem(key, String(value)) } catch { /* Preferences are optional. */ }
}
watch(rateHours, value => { saveNumericPreference('sources.walletOverview.rateHours', value); void load() })
watch(coverageTarget, value => saveNumericPreference(COVERAGE_STORAGE_KEY, value), { immediate: true })
const exclusionsOpen = ref(false)
const mergeAccount = ref<BalanceAccount | null>(null)
const walletTab = ref<'alerts' | 'members' | 'query'>('query')
const mergeMemberIDs = ref<number[]>([])
const savedFilters = loadFilters()
const includeGroup = ref<number>(savedFilters.include)
const excludedGroups = ref<number[]>(savedFilters.exclude)
const statusFilter = ref<StatusFilter>(savedFilters.status)
const sortKey = ref('')
const sortOrder = ref<'asc' | 'desc'>('asc')
const tableRef = ref<InstanceType<typeof DataTable> | null>(null)
const renameKey = ref('')
const renameOriginal = ref('')
const renameName = ref('')
const renameError = ref('')
const savingNameKey = ref('')
const savingThisName = computed(() => renameKey.value !== '' && renameKey.value === savingNameKey.value)
let renameDialog = 0
let controller: AbortController | null = null
let namesSavedDuringLoad: Map<string, string> | null = null
let timer: ReturnType<typeof setInterval> | undefined

function loadTargets(): number[] {
  try {
    const raw = localStorage.getItem(TARGETS_STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw) as unknown
      if (Array.isArray(parsed)) {
        const cleaned = normalizeTargetHours(parsed.filter((v): v is number => typeof v === 'number'))
        if (cleaned.length > 0) return cleaned
      }
    }
  } catch {
    // Fall through to defaults; a corrupt preference must not break the page.
  }
  return [...DEFAULT_TARGET_HOURS]
}

function loadFilters(): SavedFilters {
  const empty: SavedFilters = { include: 0, exclude: [], status: 'all' }
  try {
    const raw = localStorage.getItem(FILTERS_STORAGE_KEY)
    if (!raw) return empty
    const parsed = JSON.parse(raw) as Partial<SavedFilters>
    const group = (value: unknown): number =>
      typeof value === 'number' && Number.isInteger(value) ? value : 0
    return {
      include: group(parsed.include),
      exclude: normalizeExcludedGroups(parsed.exclude),
      status: STATUS_FILTERS.includes(parsed.status as StatusFilter) ? parsed.status as StatusFilter : 'all'
    }
  } catch {
    return empty
  }
}

function persistFilters() {
  try {
    localStorage.setItem(FILTERS_STORAGE_KEY, JSON.stringify({
      include: includeGroup.value,
      exclude: excludedGroups.value,
      status: statusFilter.value
    }))
  } catch {
    // Storage can be unavailable in private browsing; the selection still works in memory.
  }
}

watch(targets, (value) => {
  if (!availableCoverageTargets.value.includes(coverageTarget.value)) coverageTarget.value = DEFAULT_COVERAGE_TARGET
  try {
    localStorage.setItem(TARGETS_STORAGE_KEY, JSON.stringify(value))
  } catch {
    // Storage can be unavailable in private browsing; the selection still works in memory.
  }
}, { deep: true })

watch([includeGroup, excludedGroups, statusFilter], persistFilters, { deep: true })

const targetPresets = PRESET_TARGETS
const customTargets = computed(() => targets.value.filter((hour) => !PRESET_TARGETS.includes(hour)))

function toggleTarget(hours: number) {
  const next = targets.value.includes(hours)
    ? targets.value.filter((value) => value !== hours)
    : normalizeTargetHours([...targets.value, hours])
  // Keep a target when removing the last custom value; the shortfall column needs one.
  if (next.length) targets.value = next
  else if (!PRESET_TARGETS.includes(hours)) targets.value = [DEFAULT_COVERAGE_TARGET]
}

function addCustomTarget() {
  const value = Number(customInput.value)
  if (!Number.isFinite(value) || value <= 0 || value > MAX_TARGET_HOURS) return
  targets.value = normalizeTargetHours([...targets.value, value])
  customInput.value = ''
}

const generatedLabel = computed(() => overview.value ? absoluteTime(overview.value.generated_at) : '')
const refreshMinutes = computed(() => Math.max(1, Math.round((overview.value?.refresh_every_seconds ?? 300) / 60)))

async function load(showSpinner = true) {
  controller?.abort()
  const requestController = new AbortController()
  const savedNames = new Map<string, string>()
  controller = requestController
  namesSavedDuringLoad = savedNames
  if (showSpinner) loading.value = true
  error.value = ''
  try {
    const result = await balanceOverviewAPI.overview(requestController.signal, rateHours.value)
    if (controller === requestController) {
      for (const row of result.rows ?? []) {
        const name = savedNames.get(row.key)
        if (name !== undefined) applySavedName(row, name)
      }
      overview.value = result
    }
  } catch (err) {
    if ((err as { name?: string }).name === 'CanceledError' || (err as { name?: string }).name === 'AbortError') return
    if (controller !== requestController) return
    const status = (err as { response?: { status?: number } }).response?.status
    error.value = t(status === 503 ? 'upstreamBalances.unavailable' : 'upstreamBalances.loadFailed')
  } finally {
    if (controller === requestController) {
      namesSavedDuringLoad = null
      loading.value = false
    }
  }
}

async function loadGroups() {
  try {
    groups.value = await adminAPI.groups.getAllIncludingInactive()
    groupsLoaded.value = true
    groupsError.value = false
  } catch {
    groupsError.value = true
  }
}

function scheduleRefresh() {
  if (timer) clearInterval(timer)
  const seconds = Math.max(60, overview.value?.refresh_every_seconds ?? 300)
  timer = setInterval(() => {
    if (document.visibilityState === 'visible') void load(false)
  }, seconds * 1000)
}

onMounted(async () => {
  await Promise.all([load(), loadGroups()])
  sanitizeFilters()
  scheduleRefresh()
})

onBeforeUnmount(() => {
  renameDialog++
  controller?.abort()
  if (timer) clearInterval(timer)
})

const rows = computed(() => overview.value?.rows ?? [])
const groupsByID = computed(() => new Map(groups.value.map((group) => [group.id, group])))

const groupOptions = computed<GroupOption[]>(() => {
  const counts = new Map<number, number>()
  let ungrouped = 0
  for (const row of rows.value) {
    const ids = rowGroupIDs(row)
    if (ids.length === 0) ungrouped++
    for (const id of ids) counts.set(id, (counts.get(id) ?? 0) + 1)
  }
  const options = groups.value
    .filter((group) => (counts.get(group.id) ?? 0) > 0)
    .sort((a, b) => a.sort_order - b.sort_order || a.id - b.id)
    .map((group) => ({ value: group.id, label: group.name, count: counts.get(group.id) ?? 0 }))
  if (ungrouped > 0) {
    options.push({ value: UNGROUPED_FILTER, label: t('upstreamBalances.ungrouped'), count: ungrouped })
  }
  return options
})

// Use the complete group list, so temporarily empty groups stay excluded.
const exclusionOptions = computed<GroupOption[]>(() => [
  ...[...groups.value].sort((a, b) => a.sort_order - b.sort_order || a.id - b.id).map((group) => ({
    value: group.id,
    platform: group.platform,
    label: group.name,
    count: rows.value.filter((row) => rowGroupIDs(row).includes(group.id)).length
  })),
  { value: UNGROUPED_FILTER, label: t('upstreamBalances.ungrouped'), count: rows.value.filter((row) => !rowGroupIDs(row).length).length }
])

const excludedGroupNames = computed(() => exclusionOptions.value
  .filter((option) => excludedGroups.value.includes(option.value)).map((option) => option.label).join(' / '))

function sanitizeFilters() {
  // A failed group request must never erase a persisted exclusion list.
  if (!groupsLoaded.value) return
  const valid = new Set([UNGROUPED_FILTER, ...groups.value.map((group) => group.id)])
  if (includeGroup.value && !valid.has(includeGroup.value)) includeGroup.value = 0
  excludedGroups.value = excludedGroups.value.filter((id) => valid.has(id))
}

const groupSelectOptions = computed<SelectOption[]>(() => [
  { value: 0, label: t('upstreamBalances.groupAll') },
  ...groupOptions.value.map((option) => ({ value: option.value, label: option.label }))
])

const STATUS_LABEL_KEYS: Record<StatusFilter, string> = {
  all: 'upstreamBalances.statusAll',
  enabled: 'upstreamBalances.statusEnabled',
  disabled: 'upstreamBalances.statusDisabled',
  schedulable: 'upstreamBalances.statusSchedulable',
  unschedulable: 'upstreamBalances.statusUnschedulable'
}

const statusSelectOptions = computed<SelectOption[]>(() =>
  STATUS_FILTERS.map((value) => ({ value, label: t(STATUS_LABEL_KEYS[value]) }))
)

const hasActiveFilters = computed(() => Boolean(
  search.value.trim() || includeGroup.value || statusFilter.value !== 'all' || filter.value !== 'all'
))

function normalizeGroupValue(value: string | number | boolean | null): number {
  return typeof value === 'number' && Number.isInteger(value) ? value : 0
}

function applyStatusFilter(value: string | number | boolean | null) {
  statusFilter.value = STATUS_FILTERS.includes(value as StatusFilter) ? value as StatusFilter : 'all'
}

function resetFilters() {
  search.value = ''
  includeGroup.value = 0
  statusFilter.value = 'all'
  filter.value = 'all'
}

function openBalance(row: WalletOverviewRow, tab: 'alerts' | 'query' = 'query') {
  const member = row.members.find((item) => item.representative) ?? row.members[0]
  if (!member) return
  walletTab.value = tab
  mergeMemberIDs.value = []
  mergeAccount.value = { id: member.account_id, name: member.name, type: member.type, platform: member.platform }
}

function openMerge(row: WalletOverviewRow) {
  if (row.kind !== 'candidate') return
  const member = row.members.find((item) => item.representative) ?? row.members[0]
  if (!member) return
  walletTab.value = 'members'
  mergeMemberIDs.value = row.members.map((item) => item.account_id)
  mergeAccount.value = { id: member.account_id, name: member.name, type: member.type, platform: member.platform }
}

function matchesStatusFilter(row: WalletOverviewRow): boolean {
  switch (statusFilter.value) {
    case 'enabled': return rowEnabled(row)
    case 'disabled': return !rowEnabled(row)
    case 'schedulable': return rowSchedulable(row)
    case 'unschedulable': return !rowSchedulable(row)
    default: return true
  }
}

const baseRows = computed(() => {
  const query = search.value.trim().toLowerCase()
  return rows.value.filter((row) => {
    if (!matchesOverviewGroups(row, includeGroup.value, excludedGroups.value) || !matchesStatusFilter(row)) return false
    if (!query) return true
    return [row.name, row.suggested_name ?? '', ...row.members.map((member) => member.name), ...memberHosts(row)]
      .some((value) => value.toLowerCase().includes(query))
  })
})

const tabs = computed(() => [
  { key: 'all' as FilterKey, label: t('upstreamBalances.filterAll'), count: baseRows.value.length },
  { key: 'urgent' as FilterKey, label: t('upstreamBalances.filterUrgent'), count: baseRows.value.filter(isUrgent).length },
  { key: 'unknown' as FilterKey, label: t('upstreamBalances.filterUnknown'), count: baseRows.value.filter(isUnknown).length },
  { key: 'attention' as FilterKey, label: t('upstreamBalances.summaryAttention'), count: baseRows.value.filter(needsAttention).length },
  { key: 'candidate' as FilterKey, label: t('upstreamBalances.filterCandidate'), count: baseRows.value.filter((row) => row.kind === 'candidate').length }
])

const filteredRows = computed(() => {
  const list = baseRows.value
  if (filter.value === 'urgent') return list.filter(isUrgent)
  if (filter.value === 'unknown') return list.filter(isUnknown)
  if (filter.value === 'attention') return list.filter(needsAttention)
  if (filter.value === 'candidate') return list.filter((row) => row.kind === 'candidate')
  return list
})

const emptyLabel = computed(() => {
  if (rows.value.length > 0) return t('upstreamBalances.noMatches')
  return t('upstreamBalances.empty')
})

function balanceValue(row: WalletOverviewRow): number | null {
  const raw = row.balance?.remaining
  if (!raw) return null
  const value = Number(raw)
  return Number.isFinite(value) ? value : null
}

function columnValue(row: WalletOverviewRow, key: string): string | number | null {
  switch (key) {
    case 'name': return row.name.toLocaleLowerCase()
    case 'balance': return balanceValue(row)
    case 'rate': return row.rate_per_hour ?? null
    case 'hours': return walletRunwayHours(row, balanceNow.value)
    default: return null
  }
}

function sortByColumn<T extends WalletOverviewRow>(list: T[], key: string, order: 'asc' | 'desc'): T[] {
  const sign = order === 'desc' ? -1 : 1
  return list
    .map((row, index) => ({ row, index }))
    .sort((a, b) => {
      const left = columnValue(a.row, key)
      const right = columnValue(b.row, key)
      if (left === null && right === null) return a.index - b.index
      if (left === null) return 1
      if (right === null) return -1
      const cmp = typeof left === 'number' && typeof right === 'number'
        ? left - right
        : String(left).localeCompare(String(right), undefined, { numeric: true, sensitivity: 'base' })
      return cmp !== 0 ? sign * cmp : a.index - b.index
    })
    .map((item) => item.row)
}

const tableRows = computed<TableRow[]>(() => {
  const ordered = sortKey.value
    ? sortByColumn(filteredRows.value, sortKey.value, sortOrder.value)
    : sortRowsByGroup(filteredRows.value, groupsByID.value)
  const counts = new Map<string, number>()
  for (const row of ordered) {
    const group = primaryGroup(row, groupsByID.value)
    const key = group ? `g${group.id}` : 'none'
    counts.set(key, (counts.get(key) ?? 0) + 1)
  }
  let previous = '__start__'
  return ordered.map((row) => {
    const group = primaryGroup(row, groupsByID.value)
    const key = group ? `g${group.id}` : 'none'
    const first = key !== previous
    previous = key
    return {
      ...row,
      balance_value: balanceValue(row),
      group_label: group ? group.name : t('upstreamBalances.ungrouped'),
      group_id: group ? group.id : null,
      group_first: sortKey.value === '' && first,
      group_count: counts.get(key) ?? 0
    }
  })
})

function handleSort(key: string, order: 'asc' | 'desc') {
  sortKey.value = key
  sortOrder.value = order
}

function resetGroupOrder() {
  sortKey.value = ''
  sortOrder.value = 'asc'
  tableRef.value?.clearSort()
}

const columns = computed<Column[]>(() => [
  { key: 'name', label: t('upstreamBalances.colUpstream'), sortable: true, class: 'min-w-[200px] align-top' },
  { key: 'balance', label: t('upstreamBalances.colBalance'), sortable: true, class: 'w-[112px] align-top' },
  { key: 'rate', label: t('upstreamBalances.colRate'), sortable: true, class: 'w-[140px] align-top' },
  { key: 'hours', label: t('upstreamBalances.colHours'), sortable: true, class: 'w-[110px] align-top' },
  { key: 'shortfall', label: t('upstreamBalances.colShortfall'), class: 'w-[150px] align-top' },
  { key: 'alert', label: t('upstreamBalances.colAlert'), class: 'w-[160px] align-top' }
])

function isUrgent(row: WalletOverviewRow) {
  const hours = walletRunwayHours(row, balanceNow.value)
  return hours !== null && hours < 24
}

function isUnknown(row: WalletOverviewRow) {
  return !hasFreshWalletBalance(row, balanceNow.value)
}

function needsAttention(row: WalletOverviewRow) {
  return isUnknown(row) || isUrgent(row) || walletBelowThreshold(row, balanceNow.value)
}

function toggleMembers(key: string) {
  const next = new Set(expanded.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  expanded.value = next
}

function groupsForRow(row: WalletOverviewRow): AdminGroup[] {
  return rowGroupIDs(row)
    .map((id) => groupsByID.value.get(id))
    .filter((group): group is AdminGroup => Boolean(group))
    .sort((a, b) => a.sort_order - b.sort_order || a.id - b.id)
}

function groupChipClass(group: AdminGroup): string {
  return group.status === 'active'
    ? 'bg-primary-50 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400'
    : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-400'
}

function memberStatusLabel(member: WalletOverviewMember): string {
  if (member.schedulable) return t('upstreamBalances.memberSchedulable')
  return member.status === 'active' ? t('upstreamBalances.memberPaused') : member.status
}

function severity(row: WalletOverviewRow): OverviewSeverity {
  return severityOf(row, balanceNow.value)
}

const SEVERITY_BAR: Record<OverviewSeverity, string> = {
  critical: 'bg-red-500',
  warning: 'bg-amber-400',
  healthy: 'bg-emerald-500',
  unknown: 'bg-gray-400 dark:bg-dark-500'
}
const SEVERITY_TEXT: Record<OverviewSeverity, string> = {
  critical: 'text-red-600 dark:text-red-400',
  warning: 'text-amber-600 dark:text-amber-400',
  healthy: 'text-emerald-600 dark:text-emerald-400',
  unknown: 'text-gray-400 dark:text-dark-500'
}

function barTone(row: WalletOverviewRow) {
  return SEVERITY_BAR[severity(row)]
}
function hoursTone(row: WalletOverviewRow) {
  return SEVERITY_TEXT[walletRunwayHours(row, balanceNow.value) === null ? 'unknown' : severity(row)]
}

const KIND_BADGES: Record<WalletOverviewKind, string> = {
  wallet: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10 dark:text-emerald-400',
  candidate: 'bg-violet-50 text-violet-600 dark:bg-violet-500/10 dark:text-violet-400',
  account: 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-300'
}

function kindBadge(kind: WalletOverviewKind) {
  return KIND_BADGES[kind]
}

function kindLabel(row: WalletOverviewRow) {
  return row.kind === 'candidate'
    ? t('upstreamBalances.kindCandidate')
    : row.kind === 'wallet' && row.members.length > 1
      ? t('upstreamBalances.kindWallet')
      : t('upstreamBalances.kindAccount')
}



function hoursLabel(row: WalletOverviewRow) {
  const text = hoursText(row, balanceNow.value)
  if (text === null) {
    if (row.kind === 'candidate' || isUnknown(row) || walletNoObservedDebit(row, balanceNow.value)) return '—'
    if (row.rate_source === 'measured' && walletRateUnitMismatch(row)) return t('upstreamBalances.rateUnitMismatch')
    return t('upstreamBalances.runwayPending')
  }
  if (text === '<1') return t('upstreamBalances.hoursLessThanOne')
  return text.endsWith('d')
    ? t('upstreamBalances.daysValue', { days: text.slice(0, -1) })
    : t('upstreamBalances.hoursValue', { hours: text })
}

function isReferenceRate(row: WalletOverviewRow) {
  return row.rate_source === 'estimated' || row.rate_source === 'low_sample'
}

function rateCaption(row: WalletOverviewRow) {
  const window = row.rate_window || '24h'
  if (isReferenceRate(row)) return t('upstreamBalances.rateReferenceCaption', { window })
  if (row.rate_source !== 'measured') return t('upstreamBalances.noRate')
  if (isUnknown(row)) return t('upstreamBalances.rateHistoricalCaption', { window })
  if (walletNoObservedDebit(row, balanceNow.value)) return t('upstreamBalances.noConsumption')
  return t('upstreamBalances.rateMeasuredCaption', { window })
}

function runwayHint(row: WalletOverviewRow) {
  if (row.kind === 'candidate') return t('upstreamBalances.runwayCandidateHint')
  if (isUnknown(row)) return t('upstreamBalances.runwayBalanceHint')
  if (isReferenceRate(row)) return t('upstreamBalances.rateReferenceHint')
  if (row.rate_source === 'measured' && walletRateUnitMismatch(row)) {
    return t('upstreamBalances.rateUnitMismatchHint', { balanceUnit: row.balance?.unit, rateUnit: walletRateUnit(row) })
  }
  if (walletNoObservedDebit(row, balanceNow.value)) return t('upstreamBalances.runwayNoDebitHint')
  if (walletRunwayHours(row, balanceNow.value) === null) return t('upstreamBalances.runwayPendingHint')
  return undefined
}

function rateDetails(row: WalletOverviewRow) {
  return isReferenceRate(row) ? t('upstreamBalances.rateReferenceHint') : runwayHint(row)
}

function sourceLabel(row: WalletOverviewRow) {
  switch (row.balance?.source) {
    case 'portal': return t('upstreamBalances.sourcePortal')
    case 'automatic': return t('upstreamBalances.sourceAutomatic')
    default: return t('upstreamBalances.sourceNone')
  }
}

function shortfallsFor(row: WalletOverviewRow) {
  return targets.value.map((hours) => ({ hours, value: shortfallFor(row, hours, balanceNow.value) }))
}

function shortfallTone(value: number | null) {
  if (value === null) return 'text-gray-300 dark:text-dark-600'
  if (value <= 0) return 'text-emerald-600 dark:text-emerald-400'
  return 'font-medium text-red-600 dark:text-red-400'
}

function displayReasons(row: WalletOverviewRow) {
  return (row.reasons ?? []).filter((reason) => {
    if (reason === 'recharge_within_24h') return isUrgent(row)
    if (reason === 'below_alert_threshold') return walletBelowThreshold(row, balanceNow.value)
    // The rate caption already explains a zero measured rate.
    return reason !== 'no_consumption'
  })
}

function visibleReasons(row: WalletOverviewRow) {
  return displayReasons(row).slice(0, 2)
}

function hiddenReasons(row: WalletOverviewRow) {
  return displayReasons(row).slice(2)
}

function hiddenReasonCount(row: WalletOverviewRow) {
  return hiddenReasons(row).length
}

function reasonText(reason: string) {
  return REASON_KEYS.has(reason) ? t(`upstreamBalances.reason.${reason}`) : reason
}



function openRename(row: WalletOverviewRow) {
  renameDialog++
  renameKey.value = row.key
  renameOriginal.value = row.name
  renameName.value = row.name
  renameError.value = ''
}

function closeRename() {
  renameDialog++
  renameKey.value = ''
  renameName.value = ''
  renameError.value = ''
}

function applySavedName(row: WalletOverviewRow, name: string) {
  row.name = name
  row.name_stale = false
  row.reasons = row.reasons?.filter(reason => reason !== 'wallet_name_legacy')
}

async function submitRename() {
  const name = renameName.value.trim()
  const key = renameKey.value
  if (!key || !name || savingNameKey.value) return
  const dialog = renameDialog
  savingNameKey.value = key
  renameError.value = ''
  try {
    await balanceOverviewAPI.rename(key, name)
    // Keep this name if a poll started before the write returns the old label.
    namesSavedDuringLoad?.set(key, name)
    const row = overview.value?.rows.find(row => row.key === key)
    if (row) applySavedName(row, name)
    if (dialog === renameDialog) closeRename()
  } catch {
    if (dialog === renameDialog) renameError.value = t('upstreamBalances.renameFailed')
  } finally {
    savingNameKey.value = ''
  }
}

function absoluteTime(iso: string | undefined) {
  if (!iso) return '—'
  const date = new Date(iso)
  if (!Number.isFinite(date.getTime())) return '—'
  return date.toLocaleString(undefined, {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit'
  })
}
</script>
