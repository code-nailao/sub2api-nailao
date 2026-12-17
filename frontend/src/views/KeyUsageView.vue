<template>
  <div class="relative flex min-h-screen flex-col bg-muted text-default">
    <!-- Header (same pattern as HomeView) -->
    <header class="relative z-20 px-4 py-4 sm:px-6">
      <nav class="mx-auto flex max-w-6xl items-center justify-between gap-3">
        <router-link to="/home" class="flex min-w-0 items-center gap-2 rounded-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary sm:gap-3">
          <div class="size-10 shrink-0 overflow-hidden rounded-[var(--su-panel-radius)] bg-default shadow-sm ring ring-default">
            <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
          </div>
          <span class="truncate text-lg font-semibold tracking-tight text-highlighted">{{ siteName }}</span>
        </router-link>
        <div class="flex shrink-0 items-center gap-1 sm:gap-3">
          <LocaleSwitcher />
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="btn btn-ghost p-2"
            :aria-label="t('home.viewDocs')"
            :title="t('home.viewDocs')"
          >
            <Icon name="book" size="md" />
          </a>
          <ModeMenu :icon="Icon" :locale="modeLocale" />
        </div>
      </nav>
    </header>

    <!-- Main Content -->
    <main class="mx-auto w-full min-w-0 max-w-5xl flex-1 px-4 py-6 sm:px-6 sm:py-12">
      <!-- Hero -->
      <div class="mb-7 text-center sm:mb-10">
        <h1 class="mb-3 text-2xl font-semibold tracking-tight text-highlighted sm:text-4xl">
          {{ t('keyUsage.title') }}
        </h1>
        <p class="mx-auto max-w-xl text-balance text-sm leading-6 text-muted sm:text-base">
          {{ t('keyUsage.subtitle') }}
        </p>
      </div>

      <!-- Input Section -->
      <div class="mx-auto mb-8 max-w-xl sm:mb-12">
        <div class="flex flex-col gap-3 sm:flex-row">
          <UInput
            id="usage-key"
            v-model="apiKey"
            :type="keyVisible ? 'text' : 'password'"
            :placeholder="t('keyUsage.placeholder')"
            :aria-label="t('keys.apiKey')"
            aria-describedby="usage-privacy"
            autocomplete="off"
            :spellcheck="false"
            size="xl"
            class="w-full min-w-0 sm:flex-1"
            :ui="{ base: 'h-12 min-w-0 ps-11 pe-12 text-base sm:text-sm', trailing: 'pe-1' }"
            @keydown.enter="queryKey"
          >
            <template #leading>
              <Icon name="lock" size="md" class="text-muted" aria-hidden="true" />
            </template>
            <template #trailing>
              <button
                type="button"
                aria-controls="usage-key"
                :aria-label="`${t('common.view')} ${t('keys.apiKey')}`"
                :aria-pressed="keyVisible"
                class="btn btn-ghost size-10 p-0"
                @click="keyVisible = !keyVisible"
              >
                <Icon :name="keyVisible ? 'eye' : 'eyeOff'" size="md" aria-hidden="true" />
              </button>
            </template>
          </UInput>
          <UButton
            type="button"
            size="xl"
            :loading="isQuerying"
            :disabled="isQuerying"
            :aria-busy="isQuerying"
            class="h-12 justify-center px-7"
            @click="queryKey"
          >
            <template #leading>
              <LoadingSpinner v-if="isQuerying" size="sm" style="color: inherit" aria-hidden="true" />
              <Icon v-else name="search" size="md" aria-hidden="true" />
            </template>
            {{ isQuerying ? t('keyUsage.querying') : t('keyUsage.query') }}
          </UButton>
        </div>
        <p id="usage-privacy" class="mt-3 text-center text-xs leading-5 text-muted">
          {{ t('keyUsage.privacyNote') }}
        </p>

        <!-- Date Range Picker -->
        <div v-if="showDatePicker" class="mt-5">
          <div role="group" aria-labelledby="usage-date-range" class="grid grid-cols-2 items-center justify-center gap-2 min-[380px]:flex min-[380px]:flex-wrap">
            <span id="usage-date-range" class="col-span-2 w-full text-center text-sm text-muted sm:w-auto">{{ t('keyUsage.dateRange') }}</span>
            <UButton
              v-for="range in dateRanges"
              :key="range.key"
              type="button"
              size="sm"
              :color="currentRange === range.key ? 'primary' : 'neutral'"
              :variant="currentRange === range.key ? 'solid' : 'outline'"
              :aria-pressed="currentRange === range.key"
              class="min-h-9 grow justify-center sm:grow-0"
              @click="setDateRange(range.key)"
            >
              {{ range.label }}
            </UButton>
          </div>
          <div v-if="currentRange === 'custom'" class="mt-3 grid gap-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
            <label>
              <span class="input-label">{{ t('dates.startDate') }}</span>
              <input v-model="customStartDate" type="date" class="input min-w-0 text-base sm:text-sm" />
            </label>
            <label>
              <span class="input-label">{{ t('dates.endDate') }}</span>
              <input v-model="customEndDate" type="date" class="input min-w-0 text-base sm:text-sm" />
            </label>
            <UButton type="button" class="min-h-10 justify-center sm:min-h-9" @click="queryKey">
              {{ t('keyUsage.apply') }}
            </UButton>
          </div>
        </div>
      </div>

      <!-- Results Container -->
      <div v-if="showResults" :aria-busy="showLoading">
        <div v-if="showLoading" class="space-y-6" role="status">
          <span class="sr-only">{{ t('keyUsage.querying') }}</span>
          <div class="grid grid-cols-1 gap-6 md:grid-cols-2">
            <div v-for="i in 2" :key="i" class="card p-5 sm:p-8">
              <USkeleton class="mb-6 h-5 w-24" />
              <USkeleton class="mx-auto size-44 rounded-full" />
            </div>
          </div>
          <div class="card space-y-4 p-5 sm:p-8">
            <USkeleton class="mb-6 h-5 w-32" />
            <USkeleton class="h-4 w-full" />
            <USkeleton class="h-4 w-3/4" />
            <USkeleton class="h-4 w-5/6" />
            <USkeleton class="h-4 w-2/3" />
          </div>
        </div>

        <!-- Result Content -->
        <div v-else-if="resultData" class="space-y-6">
          <div v-if="statusInfo" role="status" class="fade-up flex flex-wrap items-center justify-center gap-2">
            <span class="text-sm font-medium text-highlighted [overflow-wrap:anywhere]">{{ statusInfo.label }}</span>
            <UBadge
              :color="statusInfo.isActive ? 'success' : 'error'"
              variant="subtle"
              class="max-w-full whitespace-normal [overflow-wrap:anywhere]"
              :class="statusInfo.isActive ? 'text-emerald-800 dark:text-emerald-300' : 'text-red-800 dark:text-red-300'"
            >
              {{ statusInfo.statusText }}
            </UBadge>
          </div>

          <!-- Ring Cards Grid -->
          <div v-if="ringItems.length > 0" :class="ringGridClass">
            <div
              v-for="(ring, i) in ringItems"
              :key="i"
              class="card fade-up p-5 sm:p-8"
              :class="`fade-up-delay-${Math.min(i + 1, 4)}`"
            >
              <div class="mb-6 flex items-center justify-between gap-2 [overflow-wrap:anywhere]">
                <h2 class="text-base font-semibold text-highlighted">
                  {{ ring.title }}
                </h2>
                <Icon :name="ring.iconType" size="md" class="shrink-0 text-muted" aria-hidden="true" />
              </div>
              <div class="flex justify-center">
                <div class="relative">
                  <svg aria-hidden="true" class="size-44" viewBox="0 0 160 160">
                    <circle cx="80" cy="80" r="68" fill="none" :stroke="ringTrackColor" stroke-width="10"/>
                    <circle
                      class="progress-ring"
                      cx="80" cy="80" r="68" fill="none"
                      :stroke="`url(#ring-grad-${i})`"
                      stroke-width="10" stroke-linecap="round"
                      :stroke-dasharray="CIRCUMFERENCE.toFixed(2)"
                      :stroke-dashoffset="getRingOffset(ring)"
                    />
                    <defs>
                      <linearGradient :id="`ring-grad-${i}`" x1="0%" y1="0%" x2="100%" y2="100%">
                        <stop offset="0%" :stop-color="RING_GRADIENTS[i % 4].from"/>
                        <stop offset="100%" :stop-color="RING_GRADIENTS[i % 4].to"/>
                      </linearGradient>
                    </defs>
                  </svg>
                  <div class="absolute inset-0 flex flex-col items-center justify-center">
                    <template v-if="ring.isBalance">
                      <span class="max-w-32 text-center text-xl font-semibold tabular-nums text-highlighted [overflow-wrap:anywhere]">
                        {{ ring.amount }}
                      </span>
                    </template>
                    <template v-else>
                      <span class="text-3xl font-bold tabular-nums text-gray-900 dark:text-white">
                        {{ displayPcts[i] ?? 0 }}%
                      </span>
                      <span class="text-xs text-gray-500 dark:text-dark-400 mt-0.5">{{ t('keyUsage.used') }}</span>
                      <span class="mt-1 max-w-32 text-center text-sm font-semibold tabular-nums text-highlighted [overflow-wrap:anywhere]">{{ ring.amount }}</span>
                      <p v-if="ring.resetAt && formatResetTime(ring.resetAt)" class="mt-0.5 text-xs tabular-nums text-muted">
                        ⟳ {{ formatResetTime(ring.resetAt) }}
                      </p>
                    </template>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- Detail Card -->
          <div
            v-if="detailRows.length > 0"
            class="card fade-up fade-up-delay-3 overflow-hidden"
          >
            <div class="card-header">
              <h2 class="text-base font-semibold text-highlighted">{{ t('keyUsage.detailInfo') }}</h2>
            </div>
            <div class="divide-y divide-default">
              <div
                v-for="(row, i) in detailRows"
                :key="i"
                class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 px-4 py-4 sm:px-6"
              >
                <div class="flex items-center gap-3">
                  <div class="w-8 h-8 rounded-lg flex items-center justify-center" :class="row.iconBg">
                    <Icon :name="row.icon" size="sm" :class="row.iconColor" aria-hidden="true" />
                  </div>
                  <span class="text-sm text-gray-700 dark:text-dark-200">{{ row.label }}</span>
                </div>
                <span class="ml-auto text-right text-sm font-semibold tabular-nums [overflow-wrap:anywhere]" :class="row.valueClass || 'text-gray-900 dark:text-white'">
                  {{ row.value }}
                </span>
              </div>
            </div>
          </div>

          <!-- Usage Stats Card -->
          <div
            v-if="usageStatCells.length > 0"
            class="card fade-up fade-up-delay-3 overflow-hidden"
          >
            <div class="card-header">
              <h2 class="text-base font-semibold text-highlighted">{{ t('keyUsage.tokenStats') }}</h2>
            </div>
            <div class="grid grid-cols-2 gap-px bg-[var(--console-line)] md:grid-cols-4">
              <div
                v-for="(cell, i) in usageStatCells"
                :key="i"
                class="min-w-0 bg-default px-4 py-4 [overflow-wrap:anywhere] sm:px-6"
              >
                <div class="mb-1 text-xs text-muted">{{ cell.label }}</div>
                <div class="text-sm font-semibold tabular-nums text-highlighted">{{ cell.value }}</div>
              </div>
            </div>
          </div>

          <!-- Daily Usage Table -->
          <div
            v-if="showDailyUsage"
            class="card fade-up fade-up-delay-4 overflow-hidden"
          >
            <div class="card-header flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
              <h2 class="text-base font-semibold text-highlighted">{{ t('keyUsage.dailyDetail') }}</h2>
              <div role="group" :aria-label="t('keyUsage.dailyDetail')" class="inline-flex flex-wrap gap-1 rounded-[var(--su-control-radius)] bg-muted p-1">
                <UButton
                  v-for="option in dailyUsageOptions"
                  :key="option.value"
                  type="button"
                  color="neutral"
                  size="sm"
                  :variant="dailyUsageDays === option.value ? 'outline' : 'ghost'"
                  :aria-pressed="dailyUsageDays === option.value"
                  class="min-h-9 grow justify-center sm:grow-0"
                  @click="setDailyUsageDays(option.value)"
                >
                  {{ option.label }}
                </UButton>
              </div>
            </div>
            <div
              v-if="dailyUsageRows.length > 0"
              role="region"
              tabindex="0"
              :aria-label="t('keyUsage.dailyDetail')"
              class="overflow-x-auto focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary"
            >
              <table class="w-full" :aria-label="t('keyUsage.dailyDetail')">
                <thead>
                  <tr class="border-b border-default bg-muted">
                    <th scope="col" class="px-4 py-3 text-left text-xs font-semibold text-muted">{{ t('keyUsage.date') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.requests') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.inputTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.outputTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.cacheReadTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.cacheWriteTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.cost') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="row in dailyUsageRows"
                    :key="row.date"
                    class="border-b border-default last:border-b-0"
                  >
                    <td class="whitespace-nowrap px-4 py-3 text-sm font-medium text-highlighted">{{ row.date }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(row.requests) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(row.input_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(row.output_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(row.cache_read_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(row.cache_write_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm font-medium tabular-nums text-highlighted">{{ usd(row.actual_cost != null ? row.actual_cost : row.cost) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="px-8 py-8 text-center text-sm text-gray-500 dark:text-dark-400">
              {{ t('keyUsage.noDailyUsage') }}
            </div>
          </div>

          <!-- Model Stats Table -->
          <div
            v-if="modelStats.length > 0"
            class="card fade-up fade-up-delay-4 overflow-hidden"
          >
            <div class="card-header">
              <h2 class="text-base font-semibold text-highlighted">{{ t('keyUsage.modelStats') }}</h2>
            </div>
            <div
              role="region"
              tabindex="0"
              :aria-label="t('keyUsage.modelStats')"
              class="overflow-x-auto focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary"
            >
              <table class="w-full" :aria-label="t('keyUsage.modelStats')">
                <thead>
                  <tr class="border-b border-default bg-muted">
                    <th scope="col" class="px-4 py-3 text-left text-xs font-semibold text-muted">{{ t('keyUsage.model') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.requests') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.inputTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.outputTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.cacheCreationTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.cacheReadTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.totalTokens') }}</th>
                    <th scope="col" class="px-4 py-3 text-right text-xs font-semibold text-muted">{{ t('keyUsage.cost') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="(m, i) in modelStats"
                    :key="i"
                    class="border-b border-default last:border-b-0"
                  >
                    <td class="whitespace-nowrap px-4 py-3 text-sm font-medium text-highlighted">{{ m.model || '-' }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(m.requests) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(m.input_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(m.output_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(m.cache_creation_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(m.cache_read_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm tabular-nums">{{ fmtNum(m.total_tokens) }}</td>
                    <td class="px-4 py-3 text-right text-sm font-medium tabular-nums text-highlighted">{{ usd(m.actual_cost != null ? m.actual_cost : m.cost) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>
    </main>

    <!-- Footer (same pattern as HomeView) -->
    <footer class="relative z-10 border-t border-default px-4 py-6 [overflow-wrap:anywhere] sm:px-6 sm:py-8">
      <div class="mx-auto flex max-w-6xl flex-col items-center justify-center gap-4 text-center sm:flex-row sm:text-left">
        <p class="text-sm text-gray-500 dark:text-dark-400">
          &copy; {{ currentYear }} {{ siteName }}. {{ t('home.footer.allRightsReserved') }}
        </p>
        <div class="flex items-center gap-4">
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="rounded-sm text-sm text-muted hover:text-highlighted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >{{ t('home.docs') }}</a>
          <a
            :href="githubUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="rounded-sm text-sm text-muted hover:text-highlighted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >GitHub</a>
        </div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import UBadge from '@nuxt/ui/components/Badge.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import USkeleton from '@nuxt/ui/components/Skeleton.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { useAppearance } from '@/features/sources/useAppearance'
import ModeMenu from '../../../extensions/sources-brand/ModeMenu.vue'
import { ref, computed, onMounted, onUnmounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import { buildGatewayUrl } from '@/api/client'
import { formatDateLocalInput } from '@/utils/format'
import { sanitizeUrl } from '@/utils/url'

const { t, locale } = useI18n()
const modeLocale = computed(() => locale.value)
const appStore = useAppStore()
const subscriptionFeatureEnabled = computed(() => resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.subscription))

// ==================== Site Settings (same as HomeView) ====================

const siteName = computed(() => appStore.cachedPublicSettings?.site_name || appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const docUrl = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.doc_url || appStore.docUrl || ''))
const githubUrl = 'https://github.com/Wei-Shaw/sub2api'

// ==================== Theme (same as HomeView) ====================

const { isDark } = useAppearance()


const currentYear = computed(() => new Date().getFullYear())

// ==================== Key Query State ====================

const apiKey = ref('')
const keyVisible = ref(false)
const isQuerying = ref(false)
const showResults = ref(false)
const showLoading = ref(false)
const showDatePicker = ref(false)
// eslint-disable-next-line @typescript-eslint/no-explicit-any
const resultData = ref<any>(null)
const now = ref(new Date())
let resetTimer: ReturnType<typeof setInterval> | null = null

// ==================== Date Range State ====================

type DateRangeKey = 'today' | '7d' | '30d' | 'custom'
const currentRange = ref<DateRangeKey>('today')
const customStartDate = ref('')
const customEndDate = ref('')
const dailyUsageDays = ref<7 | 30 | 90>(30)

const dateRanges = computed(() => [
  { key: 'today' as const, label: t('keyUsage.dateRangeToday') },
  { key: '7d' as const, label: t('keyUsage.dateRange7d') },
  { key: '30d' as const, label: t('keyUsage.dateRange30d') },
  { key: 'custom' as const, label: t('keyUsage.dateRangeCustom') },
])

const dailyUsageOptions = computed(() => [
  { value: 7 as const, label: t('keyUsage.dateRange7d') },
  { value: 30 as const, label: t('keyUsage.dateRange30d') },
  { value: 90 as const, label: t('keyUsage.dateRange90d') },
])

function setDateRange(key: DateRangeKey) {
  currentRange.value = key
  if (key !== 'custom') {
    queryKey()
  }
}

function getDateParams(): string {
  const now = new Date()
  const params = new URLSearchParams()

  if (currentRange.value === 'custom') {
    if (customStartDate.value && customEndDate.value) {
      params.set('start_date', customStartDate.value)
      params.set('end_date', customEndDate.value)
    }
  } else {
    const end = formatDateLocalInput(now)
    let start: string
    switch (currentRange.value) {
      case 'today': start = end; break
      case '7d': start = formatDateLocalInput(new Date(now.getTime() - 7 * 86400000)); break
      case '30d': start = formatDateLocalInput(new Date(now.getTime() - 30 * 86400000)); break
      default: start = formatDateLocalInput(new Date(now.getTime() - 30 * 86400000))
    }
    params.set('start_date', start)
    params.set('end_date', end)
  }
  params.set('days', String(dailyUsageDays.value))
  params.set('timezone', getBrowserTimezone())
  return params.toString()
}

function setDailyUsageDays(days: 7 | 30 | 90) {
  if (dailyUsageDays.value === days) return
  dailyUsageDays.value = days
  if (resultData.value && apiKey.value.trim()) {
    queryKey()
  }
}

// ==================== Ring Animation ====================

const CIRCUMFERENCE = 2 * Math.PI * 68
const RING_GRADIENTS = [
  { from: 'var(--color-primary-600)', to: 'var(--color-primary-400)' },
  { from: '#6366F1', to: '#A5B4FC' },
  { from: '#10B981', to: '#6EE7B7' },
  { from: '#F59E0B', to: '#FCD34D' },
]

let unmounted = false
const ringAnimated = ref(false)
const displayPcts = ref<number[]>([])

const ringTrackColor = computed(() => isDark.value ? '#222222' : '#F0F0EE')

interface RingItem {
  title: string
  pct: number
  amount: string
  isBalance?: boolean
  iconType: 'clock' | 'calendar' | 'dollar'
  resetAt?: string | null
}

function getRingOffset(ring: RingItem): number {
  if (!ringAnimated.value) return CIRCUMFERENCE
  if (ring.isBalance) return 0
  return CIRCUMFERENCE - (Math.min(ring.pct, 100) / 100) * CIRCUMFERENCE
}

function triggerRingAnimation(items: RingItem[]) {
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    ringAnimated.value = true
    displayPcts.value = items.map(item => Math.round(item.pct))
    return
  }

  ringAnimated.value = false
  displayPcts.value = items.map(() => 0)

  nextTick(() => {
    if (unmounted) return
    requestAnimationFrame(() => {
      if (unmounted) return
      setTimeout(() => {
        if (unmounted) return
        ringAnimated.value = true

        // Animate percentage numbers
        const duration = 1000
        const startTime = performance.now()
        const targets = items.map(item => item.isBalance ? 0 : item.pct)

        function tick() {
          if (unmounted) return
          const elapsed = performance.now() - startTime
          const p = Math.min(elapsed / duration, 1)
          const ease = 1 - Math.pow(1 - p, 3)
          displayPcts.value = targets.map(target => Math.round(ease * target))
          if (p < 1) requestAnimationFrame(tick)
        }
        requestAnimationFrame(tick)
      }, 50)
    })
  })
}

// ==================== Computed Data ====================

const statusInfo = computed(() => {
  const data = resultData.value
  if (!data) return null

  if (data.mode === 'quota_limited') {
    const isValid = data.isValid !== false
    const statusMap: Record<string, string> = {
      active: t('keys.status.active'),
      quota_exhausted: t('keys.status.quota_exhausted'),
      expired: t('keys.status.expired'),
    }
    return {
      label: t('keyUsage.quotaMode'),
      statusText: statusMap[data.status] || data.status || t('common.unknown'),
      isActive: isValid && data.status === 'active',
    }
  }

  return {
    label: data.planName || t('keyUsage.walletBalance'),
    statusText: t('keys.status.active'),
    isActive: true,
  }
})

const ringItems = computed<RingItem[]>(() => {
  const data = resultData.value
  if (!data) return []

  const items: RingItem[] = []

  if (data.mode === 'quota_limited') {
    if (data.quota) {
      const pct = data.quota.limit > 0 ? Math.min(Math.round((data.quota.used / data.quota.limit) * 100), 100) : 0
      items.push({ title: t('keyUsage.totalQuota'), pct, amount: `${usd(data.quota.used)} / ${usd(data.quota.limit)}`, iconType: 'dollar' })
    }
    if (data.rate_limits) {
      const windowLabels: Record<string, string> = { '5h': t('keyUsage.limit5h'), '1d': t('keyUsage.limitDaily'), '7d': t('keyUsage.limit7d') }
      const windowIcons: Record<string, 'clock' | 'calendar'> = { '5h': 'clock', '1d': 'calendar', '7d': 'calendar' }
      for (const rl of data.rate_limits) {
        const pct = rl.limit > 0 ? Math.min(Math.round((rl.used / rl.limit) * 100), 100) : 0
        items.push({
          title: windowLabels[rl.window] || rl.window,
          pct,
          amount: `${usd(rl.used)} / ${usd(rl.limit)}`,
          iconType: windowIcons[rl.window] || 'clock',
          resetAt: rl.reset_at,
        })
      }
    }
  } else {
    if (data.subscription) {
      const sub = data.subscription
      const limits = [
        { label: t('keyUsage.limitDaily'), usage: sub.daily_usage_usd, limit: sub.daily_limit_usd },
        { label: t('keyUsage.limitWeekly'), usage: sub.weekly_usage_usd, limit: sub.weekly_limit_usd },
        { label: t('keyUsage.limitMonthly'), usage: sub.monthly_usage_usd, limit: sub.monthly_limit_usd },
      ]
      for (const l of limits) {
        if (l.limit != null && l.limit > 0) {
          const pct = Math.min(Math.round((l.usage / l.limit) * 100), 100)
          items.push({ title: l.label, pct, amount: `${usd(l.usage)} / ${usd(l.limit)}`, iconType: 'calendar' })
        }
      }
    }
    if (!data.subscription && data.balance != null) {
      items.push({ title: t('keyUsage.walletBalance'), pct: 0, amount: usd(data.balance), isBalance: true, iconType: 'dollar' })
    }
  }

  return items
})

const ringGridClass = computed(() => {
  const len = ringItems.value.length
  if (len === 1) return 'grid grid-cols-1 max-w-md mx-auto gap-6'
  if (len === 2) return 'grid grid-cols-1 md:grid-cols-2 gap-6'
  return 'grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6'
})

interface DetailRow {
  iconBg: string
  iconColor: string
  icon: 'shield' | 'calendar' | 'dollar' | 'check'
  label: string
  value: string
  valueClass: string
}

function getUsageColor(pct: number): string {
  if (pct > 90) return 'text-rose-500'
  if (pct > 70) return 'text-amber-500'
  return 'text-emerald-500'
}

const detailRows = computed<DetailRow[]>(() => {
  const data = resultData.value
  if (!data) return []

  const rows: DetailRow[] = []

  if (data.mode === 'quota_limited') {
    if (data.quota) {
      const remainColor = data.quota.remaining <= 0 ? 'text-rose-500'
        : data.quota.remaining < data.quota.limit * 0.1 ? 'text-amber-500'
        : 'text-emerald-500'
      rows.push({
        iconBg: 'bg-emerald-500/10', iconColor: 'text-emerald-500', icon: 'shield',
        label: t('keyUsage.remainingQuota'), value: usd(data.quota.remaining), valueClass: remainColor,
      })
    }
    if (data.expires_at) {
      const daysLeft = data.days_until_expiry
      let expiryStr = formatDate(data.expires_at)
      if (daysLeft != null) {
        expiryStr += daysLeft > 0 ? ` ${t('keyUsage.daysLeft', { days: daysLeft })}` : daysLeft === 0 ? ` ${t('keyUsage.todayExpires')}` : ''
      }
      rows.push({
        iconBg: 'bg-amber-500/10', iconColor: 'text-amber-500', icon: 'calendar',
        label: t('keyUsage.expiresAt'), value: expiryStr, valueClass: '',
      })
    }
    if (data.rate_limits) {
      const windowMap: Record<string, string> = { '5h': '5H', '1d': locale.value === 'zh' ? '日' : 'D', '7d': '7D' }
      for (const rl of data.rate_limits) {
        const pct = rl.limit > 0 ? (rl.used / rl.limit) * 100 : 0
        let valueStr = `${usd(rl.used)} / ${usd(rl.limit)}`
        const resetStr = formatResetTime(rl.reset_at)
        if (resetStr) {
          valueStr += ` (⟳ ${resetStr})`
        }
        rows.push({
          iconBg: 'bg-primary-500/10', iconColor: 'text-primary-500', icon: 'dollar',
          label: `${t('keyUsage.usedQuota')} (${windowMap[rl.window] || rl.window})`,
          value: valueStr,
          valueClass: getUsageColor(pct),
        })
      }
    }
  } else {
    rows.push({
      iconBg: 'bg-emerald-500/10', iconColor: 'text-emerald-500', icon: 'check',
      // 订阅功能关闭后这一行只会是「钱包余额」，标签改用不带「订阅」字样的「计费方式」。
      label: subscriptionFeatureEnabled.value ? t('keyUsage.subscriptionType') : t('keyUsage.billingType'),
      value: data.planName || t('keyUsage.walletBalance'), valueClass: '',
    })

    if (data.subscription) {
      const sub = data.subscription
      if (sub.daily_limit_usd > 0) {
        const pct = (sub.daily_usage_usd / sub.daily_limit_usd) * 100
        rows.push({
          iconBg: 'bg-primary-500/10', iconColor: 'text-primary-500', icon: 'dollar',
          label: `${t('keyUsage.usedQuota')} (${locale.value === 'zh' ? '日' : 'D'})`, value: `${usd(sub.daily_usage_usd)} / ${usd(sub.daily_limit_usd)}`, valueClass: getUsageColor(pct),
        })
      }
      if (sub.weekly_limit_usd > 0) {
        const pct = (sub.weekly_usage_usd / sub.weekly_limit_usd) * 100
        rows.push({
          iconBg: 'bg-indigo-500/10', iconColor: 'text-indigo-500', icon: 'dollar',
          label: `${t('keyUsage.usedQuota')} (${locale.value === 'zh' ? '周' : 'W'})`, value: `${usd(sub.weekly_usage_usd)} / ${usd(sub.weekly_limit_usd)}`, valueClass: getUsageColor(pct),
        })
      }
      if (sub.monthly_limit_usd > 0) {
        const pct = (sub.monthly_usage_usd / sub.monthly_limit_usd) * 100
        rows.push({
          iconBg: 'bg-emerald-500/10', iconColor: 'text-emerald-500', icon: 'dollar',
          label: `${t('keyUsage.usedQuota')} (${locale.value === 'zh' ? '月' : 'M'})`, value: `${usd(sub.monthly_usage_usd)} / ${usd(sub.monthly_limit_usd)}`, valueClass: getUsageColor(pct),
        })
      }
      if (sub.expires_at) {
        rows.push({
          iconBg: 'bg-amber-500/10', iconColor: 'text-amber-500', icon: 'calendar',
          label: t('keyUsage.subscriptionExpires'), value: formatDate(sub.expires_at), valueClass: '',
        })
      }
    }

    const remainColor = data.remaining != null
      ? (data.remaining <= 0 ? 'text-rose-500' : data.remaining < 10 ? 'text-amber-500' : 'text-emerald-500')
      : ''
    rows.push({
      iconBg: 'bg-emerald-500/10', iconColor: 'text-emerald-500', icon: 'shield',
      label: t('keyUsage.remainingQuota'), value: data.remaining != null ? usd(data.remaining) : '-', valueClass: remainColor,
    })
  }

  return rows
})

interface StatCell {
  label: string
  value: string
}

const usageStatCells = computed<StatCell[]>(() => {
  const usage = resultData.value?.usage
  if (!usage) return []

  const today = usage.today || {}
  const total = usage.total || {}

  return [
    { label: t('keyUsage.todayRequests'), value: fmtNum(today.requests) },
    { label: t('keyUsage.todayInputTokens'), value: fmtNum(today.input_tokens) },
    { label: t('keyUsage.todayOutputTokens'), value: fmtNum(today.output_tokens) },
    { label: t('keyUsage.todayTokens'), value: fmtNum(today.total_tokens) },
    { label: t('keyUsage.todayCacheCreation'), value: fmtNum(today.cache_creation_tokens) },
    { label: t('keyUsage.todayCacheRead'), value: fmtNum(today.cache_read_tokens) },
    { label: t('keyUsage.todayCost'), value: usd(today.actual_cost) },
    { label: t('keyUsage.rpmTpm'), value: `${usage.rpm || 0} / ${usage.tpm || 0}` },
    { label: t('keyUsage.totalRequests'), value: fmtNum(total.requests) },
    { label: t('keyUsage.totalInputTokens'), value: fmtNum(total.input_tokens) },
    { label: t('keyUsage.totalOutputTokens'), value: fmtNum(total.output_tokens) },
    { label: t('keyUsage.totalTokensLabel'), value: fmtNum(total.total_tokens) },
    { label: t('keyUsage.totalCacheCreation'), value: fmtNum(total.cache_creation_tokens) },
    { label: t('keyUsage.totalCacheRead'), value: fmtNum(total.cache_read_tokens) },
    { label: t('keyUsage.totalCost'), value: usd(total.actual_cost) },
    { label: t('keyUsage.avgDuration'), value: usage.average_duration_ms ? `${Math.round(usage.average_duration_ms)} ms` : '-' },
  ]
})

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const modelStats = computed<any[]>(() => resultData.value?.model_stats || [])

interface DailyUsageRow {
  date: string
  requests: number
  input_tokens: number
  output_tokens: number
  cache_read_tokens: number
  cache_write_tokens: number
  cost: number
  actual_cost?: number
}

const dailyUsageRows = computed<DailyUsageRow[]>(() => {
  const rows = resultData.value?.daily_usage
  return Array.isArray(rows) ? rows : []
})

const showDailyUsage = computed(() => Boolean(resultData.value && Array.isArray(resultData.value.daily_usage)))

// ==================== Utility Functions ====================

function usd(value: number | null | undefined): string {
  if (value == null || value < 0) return '-'
  return '$' + Number(value).toFixed(2)
}

function fmtNum(val: number | null | undefined): string {
  if (val == null) return '-'
  return val.toLocaleString()
}

function formatDate(iso: string | null | undefined): string {
  if (!iso) return '-'
  const d = new Date(iso)
  const loc = locale.value === 'zh' ? 'zh-CN' : 'en-US'
  return d.toLocaleDateString(loc, { year: 'numeric', month: 'long', day: 'numeric' })
}

function getBrowserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

// ==================== API Query ====================

async function fetchUsage(key: string) {
  const dateParams = getDateParams()
  const url = buildGatewayUrl('/v1/usage') + (dateParams ? '?' + dateParams : '')
  const res = await fetch(url, {
    headers: { 'Authorization': 'Bearer ' + key },
  })
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    const msg = body?.error?.message || body?.message || `${t('keyUsage.queryFailed')} (${res.status})`
    throw new Error(msg)
  }
  return await res.json()
}

async function queryKey() {
  if (isQuerying.value) return
  const key = apiKey.value.trim()
  if (!key) {
    appStore.showInfo(t('keyUsage.enterApiKey'))
    return
  }

  isQuerying.value = true
  showResults.value = true
  showLoading.value = true
  resultData.value = null

  try {
    const data = await fetchUsage(key)
    resultData.value = data
    showLoading.value = false
    showDatePicker.value = true

    // Trigger ring animations after DOM update
    nextTick(() => {
      if (!unmounted) triggerRingAnimation(ringItems.value)
    })

    appStore.showSuccess(t('keyUsage.querySuccess'))
  } catch (err) {
    showResults.value = false
    showLoading.value = false
    appStore.showError((err as Error).message || t('keyUsage.queryFailedRetry'))
  } finally {
    isQuerying.value = false
  }
}

// ==================== Lifecycle ====================


function formatResetTime(resetAt: string | null | undefined): string {
  if (!resetAt) return ''
  const diff = new Date(resetAt).getTime() - now.value.getTime()
  if (diff <= 0) return t('keyUsage.resetNow')
  const days = Math.floor(diff / 86400000)
  const hours = Math.floor((diff % 86400000) / 3600000)
  const mins = Math.floor((diff % 3600000) / 60000)
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${mins}m`
  return `${mins}m`
}

onMounted(() => {
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }
  resetTimer = setInterval(() => { now.value = new Date() }, 60000)
})

onUnmounted(() => {
  unmounted = true
  if (resetTimer) clearInterval(resetTimer)
})
</script>

<style scoped>
/* Ring animation */
.progress-ring {
  transition: stroke-dashoffset 1.2s cubic-bezier(0.4, 0, 0.2, 1);
  transform: rotate(-90deg);
  transform-origin: 50% 50%;
}

/* Fade up animation */
@keyframes fade-up-kv {
  from { opacity: 0; transform: translateY(16px); }
  to { opacity: 1; transform: translateY(0); }
}
.fade-up {
  animation: fade-up-kv 0.5s cubic-bezier(0.4, 0, 0.2, 1) forwards;
}
.fade-up-delay-1 { animation-delay: 0.1s; opacity: 0; }
.fade-up-delay-2 { animation-delay: 0.2s; opacity: 0; }
.fade-up-delay-3 { animation-delay: 0.3s; opacity: 0; }
.fade-up-delay-4 { animation-delay: 0.4s; opacity: 0; }

@media (prefers-reduced-motion: reduce) {
  .progress-ring { transition: none; }
  .fade-up { animation: none; opacity: 1; }
}

/* Tabular nums */
.tabular-nums {
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.02em;
}
</style>
