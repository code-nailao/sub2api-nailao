<template>
  <section class="card relative">
    <h2>
      <button
        type="button"
        class="flex w-full items-center gap-2 rounded-xl p-4 text-left text-sm font-semibold text-gray-900 dark:text-white"
        :disabled="!stats"
        :aria-expanded="expanded"
        aria-controls="dashboard-platforms"
        @click="expanded = !expanded"
      >
        <Icon name="grid" size="sm" class="text-primary-700 dark:text-primary-400" aria-hidden="true" />
        {{ t('dashboard.platformsAndQuotas') }}
        <span class="ml-auto flex shrink-0 items-center gap-2 text-xs font-normal text-gray-500 dark:text-dark-400">
          <LoadingSpinner v-if="expanded && loading && !platformQuotas" size="sm" />
          <span v-if="expanded && platformQuotas && platformCount">{{ t('dashboard.platformCount', { count: platformCount }) }}</span>
          <span v-else>{{ t(expanded ? 'common.collapse' : 'common.expand') }}</span>
        </span>
        <Icon name="chevronDown" size="sm" :class="{ 'rotate-180': expanded }" aria-hidden="true" />
      </button>
    </h2>
    <div id="dashboard-platforms" :hidden="!expanded" :aria-busy="loading">
      <DashboardLoadError
        v-if="expanded && failed"
        class="absolute inset-x-2 top-0 z-10 -translate-y-1/2"
        compact
        :message="t('dashboard.quotasFailed')"
        :retained="!!platformQuotas"
        @retry="$emit('retry')"
      />
      <div v-if="expanded" class="space-y-3 px-4 pb-4">
        <div v-if="platformCards.length" class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div
            v-for="item in platformCards"
            :key="item.platform"
            data-testid="platform-card"
            :data-platform="item.platform"
            :class="[
              'rounded-lg border p-3',
              item.isOther
                ? 'border-dashed border-gray-300 bg-gray-50 dark:border-dark-500 dark:bg-dark-700/30'
                : 'border-gray-200 dark:border-dark-600'
            ]"
          >
            <div class="flex items-center justify-between">
              <span class="text-sm font-semibold text-gray-900 dark:text-white">
                {{ item.isOther ? t('dashboard.platformOther') : platformLabel(item.platform) }}
              </span>
              <span class="font-mono text-sm text-primary-700 dark:text-primary-400" :title="t('dashboard.actual')">
                ${{ formatCost(item.total_actual_cost) }}
              </span>
            </div>
            <div class="mt-2 space-y-1 text-xs">
              <div class="flex items-center justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('dashboard.todayCost') }}</span>
                <span class="font-mono text-gray-900 dark:text-white">${{ formatCost(item.today_actual_cost) }}</span>
              </div>
              <div class="flex items-center justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('dashboard.requests') }}</span>
                <span class="font-mono text-gray-700 dark:text-gray-300">
                  {{ item.total_requests > 0 ? formatNumber(item.total_requests) : '-' }}
                </span>
              </div>
              <div class="flex items-center justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('dashboard.tokens') }}</span>
                <span class="font-mono text-gray-700 dark:text-gray-300">
                  {{ item.total_tokens > 0 ? formatTokens(item.total_tokens) : '-' }}
                </span>
              </div>
            </div>

            <!-- Quota 区：仅当 quota 配置存在、非 __other__ 且至少有一个窗口配了 limit 时显示 -->
            <div v-if="hasAnyLimit(item.quota) && !item.isOther" class="mt-3 space-y-1.5 border-t border-gray-200 pt-2 dark:border-dark-700">
              <p class="text-[10px] uppercase tracking-wide text-gray-400">
                {{ t('dashboard.platformQuota.title') }}
              </p>
              <template v-for="w in (['daily', 'weekly', 'monthly'] as const)" :key="w">
                <div v-if="quotaVal(item.quota, `${w}_limit_usd`) != null" class="space-y-0.5">
                  <!-- limit=0：完全禁用 -->
                  <template v-if="(quotaVal(item.quota, `${w}_limit_usd`) as number) === 0">
                    <div class="flex items-center justify-between text-xs">
                      <span class="text-gray-600 dark:text-gray-300">{{ t(`dashboard.platformQuota.${w}`) }}</span>
                      <span class="font-mono text-red-500">{{ t('dashboard.platformQuota.disabled') }}</span>
                    </div>
                    <div class="h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
                      <div class="h-full w-full rounded-full bg-red-500" />
                    </div>
                  </template>
                  <!-- limit>0：正常用量进度条 -->
                  <template v-else>
                    <div class="flex items-center justify-between text-xs">
                      <span class="text-gray-600 dark:text-gray-300">{{ t(`dashboard.platformQuota.${w}`) }}</span>
                      <span class="font-mono text-gray-700 dark:text-gray-200">
                        ${{ formatUsd((quotaVal(item.quota, `${w}_usage_usd`) as number) ?? 0) }} / ${{ formatUsd(quotaVal(item.quota, `${w}_limit_usd`) as number) }}
                      </span>
                    </div>
                    <div class="h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
                      <div
                        class="h-full rounded-full transition-all"
                        :class="quotaBarClass(calcPercent((quotaVal(item.quota, `${w}_usage_usd`) as number) ?? 0, quotaVal(item.quota, `${w}_limit_usd`) as number))"
                        :style="{ width: calcPercent((quotaVal(item.quota, `${w}_usage_usd`) as number) ?? 0, quotaVal(item.quota, `${w}_limit_usd`) as number) + '%' }"
                      />
                    </div>
                    <p v-if="quotaVal(item.quota, `${w}_window_resets_at`)" class="text-[10px] text-gray-400">
                      {{ t('dashboard.platformQuota.resetsAt', { time: formatResetTime(quotaVal(item.quota, `${w}_window_resets_at`) as string) }) }}
                    </p>
                  </template>
                </div>
              </template>
            </div>
          </div>
        </div>
        <p v-else-if="platformQuotas" class="py-4 text-center text-sm text-gray-500 dark:text-dark-400">
          {{ t('dashboard.platformBreakdownEmpty') }}
        </p>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PlatformDashboardStats, UserDashboardStats } from '@/api/usage'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { platformDisplayName } from '@/constants/platformCatalog'
import type { PlatformQuotaItem } from '@/types'
import { formatCostFixed as formatCost, formatNumberLocaleString as formatNumber, formatTokensK as formatTokens } from '@/utils/format'
import DashboardLoadError from './DashboardLoadError.vue'

interface FusedPlatformCard {
  platform: string
  total_actual_cost: number
  today_actual_cost: number
  total_requests: number
  total_tokens: number
  isOther?: boolean
  quota?: PlatformQuotaItem
}

const props = defineProps<{
  stats?: UserDashboardStats
  platformQuotas?: PlatformQuotaItem[]
  loading: boolean
  failed: boolean
}>()
const expanded = defineModel<boolean>('expanded', { required: true })
defineEmits<{ retry: [] }>()
const { t } = useI18n()
const platformLabel = (p: string) => p === 'anthropic' ? t('home.providers.claude') : platformDisplayName(p)

// 处理"各平台之和 < 总值"的差值：后端按平台聚合时过滤了无法归属平台的行
// （group 与 account 都缺 platform）。这里把差值作为"其他"卡片显式展示，
// 让平台拆分与概览的实际扣费对齐。
const OTHER_THRESHOLD = 0.0001
const platformCards = computed<FusedPlatformCard[]>(() => {
  // 建立 by_platform Map
  const byPlat = new Map<string, PlatformDashboardStats>()
  for (const item of props.stats?.by_platform ?? []) byPlat.set(item.platform, item)

  // 建立 quota Map。三档全空的记录不产生卡片，挂到卡片上也不渲染配额区。
  const byQuota = new Map<string, PlatformQuotaItem>()
  for (const q of props.platformQuotas ?? []) byQuota.set(q.platform, q)

  // 卡片集合 = 有用量的平台 ∪ 至少配置了一档限额的平台。
  // 三档全空的限额记录等价于不限额，不单独产生卡片。
  // 后端 by_platform / quota 接口均不会返回 platform='__other__'，
  // 无需显式排除；__other__ 由下方差值补差逻辑单独追加。
  const platforms = new Set<string>(byPlat.keys())
  for (const [platform, q] of byQuota) {
    if (hasAnyLimit(q)) platforms.add(platform)
  }

  const PLATFORM_ORDER = ['anthropic', 'openai', 'gemini', 'antigravity', 'grok', 'typesafe']
  const cards: FusedPlatformCard[] = []

  for (const p of platforms) {
    const stat = byPlat.get(p)
    cards.push({
      platform: p,
      total_actual_cost: stat?.total_actual_cost ?? 0,
      today_actual_cost: stat?.today_actual_cost ?? 0,
      total_requests: stat?.total_requests ?? 0,
      total_tokens: stat?.total_tokens ?? 0,
      quota: byQuota.get(p),
    })
  }

  // 排序：按 PLATFORM_ORDER，未知平台按名称排序
  cards.sort((a, b) => {
    const ai = PLATFORM_ORDER.indexOf(a.platform)
    const bi = PLATFORM_ORDER.indexOf(b.platform)
    if (ai === -1 && bi === -1) return a.platform.localeCompare(b.platform)
    if (ai === -1) return 1
    if (bi === -1) return -1
    return ai - bi
  })

  // __other__ 补差逻辑：只对 by_platform 有 usage 数据的总和计算
  const total = props.stats?.total_actual_cost ?? 0
  const today = props.stats?.today_actual_cost ?? 0
  const sumTotal = cards.reduce((s, c) => s + c.total_actual_cost, 0)
  const sumToday = cards.reduce((s, c) => s + c.today_actual_cost, 0)
  const diffTotal = Math.max(0, total - sumTotal)
  const diffToday = Math.max(0, today - sumToday)

  if (diffTotal > OTHER_THRESHOLD || diffToday > OTHER_THRESHOLD) {
    cards.push({
      platform: '__other__',
      total_actual_cost: diffTotal,
      today_actual_cost: diffToday,
      total_requests: 0,
      total_tokens: 0,
      isOther: true,
    })
  }

  return cards
})

// 标题右侧的平台计数 = 实际渲染的平台卡片数，不含"其他"差额卡。
const platformCount = computed(() => platformCards.value.filter((c) => !c.isOther).length)

// Quota helpers

type QuotaWindow = 'daily' | 'weekly' | 'monthly'
type QuotaField = `${QuotaWindow}_limit_usd` | `${QuotaWindow}_usage_usd` | `${QuotaWindow}_window_resets_at`

function quotaVal(q: PlatformQuotaItem | undefined, key: QuotaField): PlatformQuotaItem[QuotaField] {
  return q?.[key]
}

function hasAnyLimit(q: PlatformQuotaItem | undefined): boolean {
  if (!q) return false
  return q.daily_limit_usd != null || q.weekly_limit_usd != null || q.monthly_limit_usd != null
}

function calcPercent(usage: number, limit: number): number {
  if (!limit || limit <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((usage / limit) * 100)))
}

function quotaBarClass(p: number): string {
  if (p >= 95) return 'bg-red-500'
  if (p >= 75) return 'bg-amber-500'
  return 'bg-green-500'
}

// 与 formatBalance 一致使用 Intl.NumberFormat 做半偶舍入，避免 toFixed 在不同 JS 引擎
// 下偶发截断而非四舍五入（与后端展示精度不一致）。
const usdFormatter = new Intl.NumberFormat('en-US', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})
function formatUsd(n: number): string {
  if (!Number.isFinite(n)) return '0.00'
  return usdFormatter.format(n)
}

function formatResetTime(iso: string | null | undefined): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(undefined, {
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}
</script>
