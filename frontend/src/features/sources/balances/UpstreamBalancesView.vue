<template>
  <AppLayout>
    <div class="mx-auto max-w-[1600px] space-y-5">
      <!-- Status line + refresh -->
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <p class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-gray-500 dark:text-dark-400">
          <span v-if="overview">{{ t('upstreamBalances.lastUpdated', { time: generatedLabel }) }}</span>
          <span v-if="overview">{{ t('upstreamBalances.autoRefresh', { minutes: refreshMinutes }) }}</span>
          <span class="text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.freshnessHint') }}</span>
        </p>
        <button
          class="btn btn-secondary shrink-0"
          :disabled="loading"
          @click="load()"
        >
          <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
          {{ t('upstreamBalances.refresh') }}
        </button>
      </div>

      <!-- Summary tiles -->
      <div class="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
        <div
          v-for="tile in tiles"
          :key="tile.key"
          class="card flex items-center gap-3 px-4 py-3"
        >
          <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg" :class="tile.iconTone">
            <Icon :name="tile.icon" size="md" />
          </span>
          <div class="min-w-0">
            <p class="truncate text-xs text-gray-500 dark:text-dark-400">{{ tile.label }}</p>
            <p class="text-xl font-semibold tabular-nums text-gray-900 dark:text-white">{{ tile.value }}</p>
          </div>
        </div>
      </div>

      <!-- Filters -->
      <div class="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
        <div class="inline-flex w-max max-w-full flex-wrap rounded-xl border border-gray-200 bg-white p-1 dark:border-dark-700 dark:bg-dark-800">
          <button
            v-for="tab in tabs"
            :key="tab.key"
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

        <div class="relative w-full xl:w-72">
          <Icon
            name="search"
            size="md"
            class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-dark-500"
          />
          <input
            v-model="search"
            type="search"
            :placeholder="t('upstreamBalances.searchPlaceholder')"
            class="input pl-10"
          />
        </div>
      </div>

      <!-- Shortfall targets -->
      <div class="card flex flex-col gap-2 px-4 py-3">
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-xs font-medium text-gray-600 dark:text-dark-300">{{ t('upstreamBalances.targetsLabel') }}</span>
          <button
            v-for="preset in targetPresets"
            :key="preset"
            class="rounded-full border px-2.5 py-1 text-xs font-medium tabular-nums transition-colors"
            :class="targets.includes(preset)
              ? 'border-primary-500 bg-primary-50 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400'
              : 'border-gray-200 text-gray-500 hover:border-gray-300 dark:border-dark-600 dark:text-dark-400'"
            @click="toggleTarget(preset)"
          >
            {{ targetHoursLabel(preset) }}
          </button>
          <button
            v-for="custom in customTargets"
            :key="custom"
            class="rounded-full border border-primary-500 bg-primary-50 px-2.5 py-1 text-xs font-medium tabular-nums text-primary-600 dark:bg-primary-500/10 dark:text-primary-400"
            :title="t('upstreamBalances.removeTarget', { hours: targetHoursLabel(custom) })"
            @click="toggleTarget(custom)"
          >
            {{ targetHoursLabel(custom) }} ×
          </button>
          <span class="mx-1 hidden h-4 w-px bg-gray-200 dark:bg-dark-600 sm:block" />
          <input
            v-model="customInput"
            type="number"
            min="0.25"
            max="720"
            step="0.25"
            :placeholder="t('upstreamBalances.customTarget')"
            class="input w-24 py-1 text-xs"
            @keyup.enter="addCustomTarget"
          />
          <button class="btn btn-secondary px-2.5 py-1 text-xs" @click="addCustomTarget">
            {{ t('upstreamBalances.addTarget') }}
          </button>
        </div>
        <p class="text-xs text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.targetsHint') }}</p>
      </div>

      <!-- Error -->
      <div
        v-if="error"
        class="card flex items-center gap-3 border-l-4 border-l-red-500 px-4 py-3 text-sm text-red-600 dark:text-red-400"
      >
        <Icon name="exclamationTriangle" size="md" />
        {{ error }}
      </div>

      <!-- Desktop table -->
      <div class="card hidden overflow-hidden lg:block">
        <div class="overflow-x-auto">
          <table class="min-w-[920px] w-full border-collapse text-sm">
            <thead>
              <tr class="border-b border-gray-100 text-left text-xs font-medium text-gray-500 dark:border-dark-700 dark:text-dark-400">
                <th class="px-4 py-3">{{ t('upstreamBalances.colUpstream') }}</th>
                <th class="w-[132px] px-4 py-3">{{ t('upstreamBalances.colBalance') }}</th>
                <th class="w-[152px] px-4 py-3">{{ t('upstreamBalances.colRate') }}</th>
                <th class="w-[142px] px-4 py-3">{{ t('upstreamBalances.colHours') }}</th>
                <th class="w-[196px] px-4 py-3">{{ t('upstreamBalances.colShortfall') }}</th>
                <th class="w-[196px] px-4 py-3">{{ t('upstreamBalances.colAlert') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700/60">
              <tr
                v-for="row in filteredRows"
                :key="row.key"
                class="border-l-4 align-top transition-colors hover:bg-gray-50/70 dark:hover:bg-dark-800/40"
                :class="severityBorder(row)"
              >
                <td class="max-w-[300px] px-4 py-4">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <router-link
                      :to="{ path: '/admin/accounts', query: { search: primaryMember(row) } }"
                      class="group inline-flex min-w-0 max-w-full items-center gap-1 font-medium text-gray-900 hover:text-primary-600 hover:underline dark:text-white dark:hover:text-primary-400"
                      :title="t('upstreamBalances.openAccounts')"
                    >
                      <span class="truncate">{{ row.name }}</span>
                      <Icon name="arrowRight" size="sm" class="shrink-0 text-gray-300 group-hover:text-primary-500 dark:text-dark-500" />
                    </router-link>
                    <span class="rounded px-1.5 py-0.5 text-[11px] font-medium" :class="kindBadge(row.kind)">{{ kindLabel(row.kind) }}</span>
                    <span v-if="row.ip_only" class="rounded bg-violet-50 px-1.5 py-0.5 text-[11px] text-violet-600 dark:bg-violet-500/10 dark:text-violet-400">{{ t('upstreamBalances.ipLinked') }}</span>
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
                    @click="toggleMembers(row.key)"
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
                        <span>{{ member.status }}</span>
                      </span>
                    </li>
                  </ul>
                </td>

                <td class="px-4 py-4">
                  <p class="whitespace-nowrap text-base font-semibold tabular-nums text-gray-900 dark:text-white">
                    {{ balanceLabel(row) }}
                    <span v-if="row.balance?.unit" class="text-xs font-normal text-gray-400 dark:text-dark-500">{{ row.balance.unit }}</span>
                  </p>
                  <div class="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-gray-400 dark:text-dark-500">
                    <span v-if="row.balance?.checked_at">{{ t('upstreamBalances.checkedAt', { time: absoluteTime(row.balance.checked_at) }) }}</span>
                    <span v-else>{{ t('upstreamBalances.neverChecked') }}</span>
                    <span v-if="row.balance?.stale" class="rounded bg-amber-50 px-1 py-0.5 text-amber-600 dark:bg-amber-500/10 dark:text-amber-400">{{ t('upstreamBalances.stale') }}</span>
                  </div>
                  <p class="mt-0.5 text-[11px] text-gray-400 dark:text-dark-500">{{ sourceLabel(row) }}</p>
                </td>

                <td class="whitespace-nowrap px-4 py-4">
                  <p v-if="rateText(row)" class="font-medium tabular-nums text-gray-900 dark:text-white">
                    {{ row.rate_source === 'measured'
                      ? t('upstreamBalances.perHour', { amount: rateText(row), unit: row.balance?.unit || '' })
                      : t('upstreamBalances.rateCost', { amount: rateText(row) }) }}
                  </p>
                  <p v-else class="text-gray-400 dark:text-dark-500">—</p>
                  <p class="mt-0.5 text-[11px] text-gray-400 dark:text-dark-500">
                    {{ rateSourceLabel(row.rate_source) }}<span v-if="row.rate_window"> · {{ row.rate_window }}</span>
                  </p>
                  <p class="mt-0.5 whitespace-nowrap text-[11px] text-gray-400 dark:text-dark-500">
                    {{ t('upstreamBalances.cost24h', { amount: (row.cost_24h ?? 0).toFixed(2), count: row.requests_24h }) }}
                  </p>
                </td>

                <td class="whitespace-nowrap px-4 py-4">
                  <p class="text-base font-semibold tabular-nums" :class="hoursTone(row)">
                    {{ hoursLabel(row) }}
                  </p>
                  <div class="mt-1.5 h-1.5 w-24 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
                    <div
                      class="h-full rounded-full transition-all"
                      :class="barTone(row)"
                      :style="{ width: coveragePercent(row, longestTarget) + '%' }"
                    />
                  </div>
                  <p class="mt-1 text-[11px] text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.coverageTarget', { hours: targetHoursLabel(longestTarget) }) }}</p>
                </td>

                <td class="px-4 py-4">
                  <div class="flex max-w-[220px] flex-wrap gap-x-3 gap-y-1 text-[11px] tabular-nums">
                    <span
                      v-for="item in shortfallsFor(row)"
                      :key="item.hours"
                      class="whitespace-nowrap"
                      :title="item.value === null
                        ? t('upstreamBalances.noRate')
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
                </td>

                <td class="max-w-[240px] px-4 py-4">
                  <p v-if="row.alert_threshold" class="mb-1 text-xs tabular-nums" :class="row.below_threshold ? 'font-medium text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-dark-400'">
                    {{ t('upstreamBalances.thresholdValue', { amount: row.alert_threshold, unit: row.alert_unit || '' }) }}
                    <span v-if="row.below_threshold">· {{ t('upstreamBalances.belowThreshold') }}</span>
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
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="!loading && filteredRows.length === 0" class="px-6 py-16 text-center text-sm text-gray-400 dark:text-dark-500">
          {{ emptyLabel }}
        </div>
        <div v-if="loading && !overview" class="space-y-2 p-4">
          <div v-for="n in 6" :key="n" class="h-12 animate-pulse rounded-lg bg-gray-100 dark:bg-dark-700/40" />
        </div>
      </div>

      <!-- Mobile cards -->
      <div class="space-y-3 lg:hidden">
        <template v-if="loading && !overview">
          <div
            v-for="n in 4"
            :key="'skeleton-' + n"
            class="h-40 animate-pulse rounded-2xl bg-gray-100 dark:bg-dark-700/40"
          />
        </template>
        <template v-else>
        <div
          v-for="row in filteredRows"
          :key="row.key"
          class="card overflow-hidden border-l-4 p-4"
          :class="severityBorder(row)"
        >
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-1.5">
                <router-link
                  :to="{ path: '/admin/accounts', query: { search: primaryMember(row) } }"
                  class="truncate font-medium text-gray-900 hover:text-primary-600 hover:underline dark:text-white dark:hover:text-primary-400"
                  :title="t('upstreamBalances.openAccounts')"
                >{{ row.name }}</router-link>
                <span class="rounded px-1.5 py-0.5 text-[11px] font-medium" :class="kindBadge(row.kind)">{{ kindLabel(row.kind) }}</span>
              </div>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
                {{ t('upstreamBalances.members', { count: row.members.length }) }}
                <span v-if="memberHosts(row).length" class="font-mono">· {{ memberHosts(row)[0] }}</span>
              </p>
            </div>
            <p class="shrink-0 text-right text-lg font-semibold tabular-nums" :class="hoursTone(row)">
              {{ hoursLabel(row) }}
            </p>
          </div>

          <dl class="mt-3 grid grid-cols-2 gap-2 text-xs">
            <div>
              <dt class="text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.colBalance') }}</dt>
              <dd class="font-medium tabular-nums text-gray-900 dark:text-white">{{ balanceLabel(row) }} <span class="text-gray-400">{{ row.balance?.unit }}</span></dd>
            </div>
            <div>
              <dt class="text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.colRate') }}</dt>
              <dd class="tabular-nums text-gray-900 dark:text-white">{{ rateText(row) || '—' }} <span class="text-[11px] text-gray-400">{{ rateSourceLabel(row.rate_source) }}</span></dd>
            </div>
            <div>
              <dt class="text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.colCost') }}</dt>
              <dd class="tabular-nums text-gray-900 dark:text-white">${{ (row.cost_24h ?? 0).toFixed(2) }} <span class="text-[11px] text-gray-400">{{ t('upstreamBalances.requests', { count: row.requests_24h }) }}</span></dd>
            </div>
            <div>
              <dt class="text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.colAlert') }}</dt>
              <dd class="text-gray-600 dark:text-dark-300">{{ row.alert_threshold ? t('upstreamBalances.thresholdValue', { amount: row.alert_threshold, unit: row.alert_unit || '' }) : t('upstreamBalances.noThreshold') }}</dd>
            </div>
          </dl>

          <div class="mt-3 flex flex-wrap gap-1.5">
            <span
              v-for="item in shortfallsFor(row)"
              :key="item.hours"
              class="rounded-lg px-2 py-1 text-[11px] tabular-nums"
              :class="item.value === null
                ? 'bg-gray-100 text-gray-400 dark:bg-dark-700 dark:text-dark-500'
                : item.value <= 0
                  ? 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10 dark:text-emerald-400'
                  : 'bg-red-50 font-medium text-red-600 dark:bg-red-500/10 dark:text-red-400'"
            >
              {{ targetHoursLabel(item.hours) }}
              <template v-if="item.value === null">—</template>
              <template v-else-if="item.value <= 0">{{ t('upstreamBalances.covered') }}</template>
              <template v-else>+{{ estimateText(item.value) }}</template>
            </span>
          </div>

          <div class="mt-2 flex flex-wrap gap-1">
            <span
              v-for="reason in visibleReasons(row)"
              :key="reason"
              class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-dark-300"
            >{{ reasonText(reason) }}</span>
          </div>

          <div class="mt-3 flex items-center justify-between text-[11px] text-gray-400 dark:text-dark-500">
            <span>{{ row.balance?.checked_at ? t('upstreamBalances.checkedAt', { time: absoluteTime(row.balance.checked_at) }) : t('upstreamBalances.neverChecked') }}</span>
            <button
              v-if="row.members.length > 1"
              class="font-medium text-primary-600 dark:text-primary-400"
              @click="toggleMembers(row.key)"
            >
              {{ expanded.has(row.key) ? t('upstreamBalances.collapse') : t('upstreamBalances.expand') }}
            </button>
          </div>
          <ul v-if="expanded.has(row.key)" class="mt-2 space-y-1 rounded-lg bg-gray-50 p-2 dark:bg-dark-900/50">
            <li v-for="member in row.members" :key="member.account_id" class="flex items-center justify-between gap-2 text-xs">
              <router-link
                :to="{ path: '/admin/accounts', query: { search: member.name } }"
                class="truncate text-gray-600 dark:text-dark-300"
              >{{ member.name }}</router-link>
              <span class="shrink-0 text-[11px] text-gray-400">{{ member.status }}</span>
            </li>
          </ul>
        </div>
        <div v-if="!loading && filteredRows.length === 0" class="card px-4 py-10 text-center text-sm text-gray-400 dark:text-dark-500">
          {{ emptyLabel }}
        </div>
        </template>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { decimalAmount } from './presentation'
import {
  DEFAULT_TARGET_HOURS,
  MAX_TARGET_HOURS,
  balanceOverviewAPI,
  coveragePercent,
  estimateText,
  hoursText,
  memberHosts,
  normalizeTargetHours,
  rateText,
  severityOf,
  shortfallFor,
  targetHoursLabel,
  type OverviewSeverity,
  type WalletOverview,
  type WalletOverviewKind,
  type WalletOverviewRateSource,
  type WalletOverviewRow
} from './overview'

type FilterKey = 'all' | 'urgent' | 'unknown' | 'candidate'

const { t } = useI18n()

const TARGETS_STORAGE_KEY = 'sources.walletOverview.targets'
const PRESET_TARGETS = [6, 12, 24, 48]
const REASON_KEYS = new Set([
  'balance_unknown', 'balance_stale', 'recharge_within_24h', 'below_alert_threshold',
  'same_site_not_merged', 'ip_linked_unverified', 'wallet_name_legacy', 'no_consumption', 'no_balance_source'
])

const overview = ref<WalletOverview | null>(null)
const loading = ref(false)
const error = ref('')
const filter = ref<FilterKey>('all')
const search = ref('')
const expanded = ref<Set<string>>(new Set())
const customInput = ref('')
const targets = ref<number[]>(loadTargets())
let controller: AbortController | null = null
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

watch(targets, (value) => {
  try {
    localStorage.setItem(TARGETS_STORAGE_KEY, JSON.stringify(value))
  } catch {
    // Storage can be unavailable in private browsing; the selection still works in memory.
  }
}, { deep: true })

const targetPresets = PRESET_TARGETS
const customTargets = computed(() => targets.value.filter((hour) => !PRESET_TARGETS.includes(hour)))
const longestTarget = computed(() => Math.max(targets.value.length ? Math.max(...targets.value) : 0, 1))

function toggleTarget(hours: number) {
  const next = targets.value.includes(hours)
    ? targets.value.filter((value) => value !== hours)
    : normalizeTargetHours([...targets.value, hours])
  // Keep at least one target so the column always has a meaning.
  targets.value = next.length ? next : [hours]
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
  controller = new AbortController()
  if (showSpinner) loading.value = true
  error.value = ''
  try {
    overview.value = await balanceOverviewAPI.overview(controller.signal)
  } catch (err) {
    if ((err as { name?: string }).name === 'CanceledError' || (err as { name?: string }).name === 'AbortError') return
    const status = (err as { response?: { status?: number } }).response?.status
    error.value = t(status === 503 ? 'upstreamBalances.unavailable' : 'upstreamBalances.loadFailed')
  } finally {
    loading.value = false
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
  await load()
  scheduleRefresh()
})

onBeforeUnmount(() => {
  controller?.abort()
  if (timer) clearInterval(timer)
})

const rows = computed(() => overview.value?.rows ?? [])

const tabs = computed(() => [
  { key: 'all' as FilterKey, label: t('upstreamBalances.filterAll'), count: rows.value.length },
  { key: 'urgent' as FilterKey, label: t('upstreamBalances.filterUrgent'), count: rows.value.filter(isUrgent).length },
  { key: 'unknown' as FilterKey, label: t('upstreamBalances.filterUnknown'), count: rows.value.filter(isUnknown).length },
  { key: 'candidate' as FilterKey, label: t('upstreamBalances.filterCandidate'), count: rows.value.filter((row) => row.kind === 'candidate').length }
])

const emptyLabel = computed(() => {
  if (!overview.value) return ''
  return rows.value.length > 0 ? t('upstreamBalances.noMatches') : t('upstreamBalances.empty')
})

const filteredRows = computed(() => {
  let list = rows.value
  if (filter.value === 'urgent') list = list.filter(isUrgent)
  else if (filter.value === 'unknown') list = list.filter(isUnknown)
  else if (filter.value === 'candidate') list = list.filter((row) => row.kind === 'candidate')
  const query = search.value.trim().toLowerCase()
  if (!query) return list
  return list.filter((row) =>
    [row.name, row.suggested_name ?? '', ...row.members.map((member) => member.name), ...memberHosts(row)]
      .some((value) => value.toLowerCase().includes(query))
  )
})

function isUrgent(row: WalletOverviewRow) {
  return row.hours_remaining !== undefined && row.hours_remaining < 24
}

function isUnknown(row: WalletOverviewRow) {
  return !row.balance || row.balance.stale || !row.balance.remaining ||
    ['error', 'pending', 'rebind_required'].includes(row.balance.status)
}

type TileIcon = 'creditCard' | 'fire' | 'questionCircle' | 'exclamationTriangle' | 'swap'
interface SummaryTile {
  key: string
  label: string
  value: number
  icon: TileIcon
  iconTone: string
}

const tiles = computed<SummaryTile[]>(() => {
  const list = rows.value
  return [
    { key: 'total', label: t('upstreamBalances.summaryTotal'), value: list.length, icon: 'creditCard', iconTone: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300' },
    { key: 'urgent', label: t('upstreamBalances.summaryUrgent'), value: list.filter(isUrgent).length, icon: 'fire', iconTone: 'bg-red-50 text-red-600 dark:bg-red-500/10 dark:text-red-400' },
    { key: 'unknown', label: t('upstreamBalances.summaryUnknown'), value: list.filter(isUnknown).length, icon: 'questionCircle', iconTone: 'bg-amber-50 text-amber-600 dark:bg-amber-500/10 dark:text-amber-400' },
    { key: 'attention', label: t('upstreamBalances.summaryAttention'), value: list.filter((row) => row.needs_attention).length, icon: 'exclamationTriangle', iconTone: 'bg-orange-50 text-orange-600 dark:bg-orange-500/10 dark:text-orange-400' },
    { key: 'candidate', label: t('upstreamBalances.summaryCandidate'), value: list.filter((row) => row.kind === 'candidate').length, icon: 'swap', iconTone: 'bg-violet-50 text-violet-600 dark:bg-violet-500/10 dark:text-violet-400' }
  ]
})

function toggleMembers(key: string) {
  const next = new Set(expanded.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  expanded.value = next
}

function severity(row: WalletOverviewRow): OverviewSeverity {
  return severityOf(row)
}

const SEVERITY_BORDER: Record<OverviewSeverity, string> = {
  critical: 'border-l-red-500',
  warning: 'border-l-amber-400',
  healthy: 'border-l-emerald-400',
  unknown: 'border-l-gray-300 dark:border-l-dark-600'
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

function severityBorder(row: WalletOverviewRow) {
  return SEVERITY_BORDER[severity(row)]
}
function barTone(row: WalletOverviewRow) {
  return SEVERITY_BAR[severity(row)]
}
function hoursTone(row: WalletOverviewRow) {
  return SEVERITY_TEXT[severity(row)]
}

const KIND_BADGES: Record<WalletOverviewKind, string> = {
  wallet: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10 dark:text-emerald-400',
  candidate: 'bg-violet-50 text-violet-600 dark:bg-violet-500/10 dark:text-violet-400',
  account: 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-300'
}

function kindBadge(kind: WalletOverviewKind) {
  return KIND_BADGES[kind]
}

function kindLabel(kind: WalletOverviewKind) {
  return kind === 'wallet'
    ? t('upstreamBalances.kindWallet')
    : kind === 'candidate'
      ? t('upstreamBalances.kindCandidate')
      : t('upstreamBalances.kindAccount')
}

function balanceLabel(row: WalletOverviewRow) {
  return row.balance?.remaining ? decimalAmount(row.balance.remaining) : t('upstreamBalances.unknownBalance')
}

function hoursLabel(row: WalletOverviewRow) {
  const text = hoursText(row)
  if (text === null) return '—'
  if (text === '<1') return t('upstreamBalances.hoursLessThanOne')
  return text.endsWith('d')
    ? t('upstreamBalances.daysValue', { days: text.slice(0, -1) })
    : t('upstreamBalances.hoursValue', { hours: text })
}

function rateSourceLabel(source: WalletOverviewRateSource) {
  switch (source) {
    case 'measured': return t('upstreamBalances.measuredRate')
    case 'estimated': return t('upstreamBalances.estimatedRate')
    case 'low_sample': return t('upstreamBalances.lowSampleRate')
    default: return t('upstreamBalances.noRate')
  }
}

function sourceLabel(row: WalletOverviewRow) {
  switch (row.balance?.source) {
    case 'portal': return t('upstreamBalances.sourcePortal')
    case 'automatic': return t('upstreamBalances.sourceAutomatic')
    default: return t('upstreamBalances.sourceNone')
  }
}

function shortfallsFor(row: WalletOverviewRow) {
  return targets.value.map((hours) => ({ hours, value: shortfallFor(row, hours) }))
}

function shortfallTone(value: number | null) {
  if (value === null) return 'text-gray-300 dark:text-dark-600'
  if (value <= 0) return 'text-emerald-600 dark:text-emerald-400'
  return 'font-medium text-red-600 dark:text-red-400'
}

function visibleReasons(row: WalletOverviewRow) {
  return (row.reasons ?? []).slice(0, 2)
}

function hiddenReasons(row: WalletOverviewRow) {
  return (row.reasons ?? []).slice(2)
}

function hiddenReasonCount(row: WalletOverviewRow) {
  return Math.max(0, (row.reasons ?? []).length - 2)
}

function reasonText(reason: string) {
  return REASON_KEYS.has(reason) ? t(`upstreamBalances.reason.${reason}`) : reason
}

function primaryMember(row: WalletOverviewRow) {
  return row.members[0]?.name ?? row.name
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
