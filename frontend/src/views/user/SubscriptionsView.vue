<template>
  <AppLayout>
    <div class="space-y-6">
      <!-- Loading State -->
      <div v-if="loading" class="flex justify-center py-12">
        <LoadingSpinner />
      </div>
      <div v-else-if="failed" role="alert" class="card flex flex-wrap items-center justify-between gap-3 p-5 text-sm">
        {{ t('userSubscriptions.failedToLoad') }}
        <UButton color="neutral" variant="outline" @click="loadSubscriptions">
          <Icon name="refresh" size="sm" aria-hidden="true" />
          {{ t('common.refresh') }}
        </UButton>
      </div>
      <EmptyState
        v-else-if="subscriptions.length === 0"
        class="card"
        :title="t('userSubscriptions.noActiveSubscriptions')"
        :description="t('userSubscriptions.noActiveSubscriptionsDesc')"
      >
        <template #icon><Icon name="creditCard" size="xl" class="text-muted" aria-hidden="true" /></template>
      </EmptyState>

      <!-- Subscriptions Grid -->
      <div v-else class="grid gap-6 lg:grid-cols-2">
        <div
          v-for="subscription in subscriptions"
          :key="subscription.id"
          class="card min-w-0"
        >
          <!-- Header -->
          <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 p-4 dark:border-dark-700">
            <div class="flex min-w-0 flex-[1_1_14rem] items-center gap-3">
              <div class="h-1.5 w-1.5 shrink-0 rounded-full" :style="{ backgroundColor: platformAccentColor(subscription.group?.platform || '') }" />
              <div class="min-w-0 [overflow-wrap:anywhere]">
                <div class="flex flex-wrap items-center gap-2">
                  <h3 class="font-semibold text-gray-900 dark:text-white">
                    {{ subscription.group?.name || `Group #${subscription.group_id}` }}
                  </h3>
                  <span :class="['rounded-md border px-2 py-0.5 text-[11px] font-medium', platformBadgeClass(subscription.group?.platform || '')]">
                    {{ platformLabel(subscription.group?.platform || '') }}
                  </span>
                </div>
                <p v-if="subscription.group?.description" class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
                  {{ subscription.group.description }}
                </p>
                <div class="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs tabular-nums text-muted">
                  <span>{{ t('payment.planCard.rate') }}: ×{{ subscription.group?.rate_multiplier ?? 1 }}</span>
                  <span v-if="subscriptionHasPeakRate(subscription)" class="text-amber-700 dark:text-amber-300">
                    {{ t('payment.planCard.peakRate') }}: {{ subscriptionPeakRateLabel(subscription) }}
                  </span>
                </div>
              </div>
            </div>
            <div class="ml-auto flex flex-wrap items-center gap-2">
              <UBadge
                variant="subtle"
                :color="subscription.status === 'active' ? 'success' : subscription.status === 'expired' ? 'neutral' : 'error'"
                :class="{ 'text-emerald-800 dark:text-emerald-300': subscription.status === 'active' }"
              >
                {{ t(`userSubscriptions.status.${subscription.status}`) }}
              </UBadge>
              <UButton
                v-if="subscription.status === 'active'"
                size="sm"
                @click="router.push({ path: '/purchase', query: { tab: 'subscription', group: String(subscription.group_id) } })"
              >
                {{ t('payment.renewNow') }}
              </UButton>
            </div>
          </div>

          <!-- Usage Progress -->
          <div class="space-y-4 p-4 tabular-nums">
            <!-- Expiration Info -->
            <div v-if="subscription.expires_at" class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-sm">
              <span class="text-gray-500 dark:text-dark-400">{{
                t('userSubscriptions.expires')
              }}</span>
              <span :class="getExpirationClass(subscription.expires_at)">
                {{ formatExpirationDate(subscription.expires_at) }}
              </span>
            </div>
            <div v-else class="flex items-center justify-between text-sm">
              <span class="text-gray-500 dark:text-dark-400">{{
                t('userSubscriptions.expires')
              }}</span>
              <span class="text-gray-700 dark:text-gray-300">{{
                t('userSubscriptions.noExpiration')
              }}</span>
            </div>

            <div v-for="quota in quotaRows(subscription)" :key="quota.period" class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-x-3 text-sm">
                <span class="font-medium text-default">{{ t(`userSubscriptions.${quota.period}`) }}</span>
                <span class="text-muted">${{ quota.used.toFixed(2) }} / ${{ quota.limit.toFixed(2) }}</span>
              </div>
              <div
                class="progress"
                role="progressbar"
                :aria-label="t(`userSubscriptions.${quota.period}`)"
                :aria-valuenow="quota.percent"
                :aria-valuetext="t('userSubscriptions.usageOf', { used: '$' + quota.used.toFixed(2), limit: '$' + quota.limit.toFixed(2) })"
              >
                <div
                  class="h-full rounded-full motion-safe:transition-[width]"
                  :class="quota.percent >= 90 ? 'bg-red-500' : quota.percent >= 70 ? 'bg-orange-500' : 'bg-green-500'"
                  :style="{ width: `${quota.percent}%` }"
                />
              </div>
              <p v-if="quota.windowStart" class="text-xs text-muted">
                {{ quota.period === 'daily'
                  ? formatDailyUsageWindow(subscription)
                  : t('userSubscriptions.resetIn', { time: formatResetTime(quota.windowStart, quota.period === 'weekly' ? 168 : 720) }) }}
              </p>
            </div>

            <!-- No limits configured - Unlimited badge -->
            <div
              v-if="
                !subscription.group?.daily_limit_usd &&
                !subscription.group?.weekly_limit_usd &&
                !subscription.group?.monthly_limit_usd
              "
              class="flex items-center justify-center rounded-[var(--su-control-radius)] bg-elevated px-4 py-6"
            >
              <div class="flex items-center gap-3">
                <span class="text-4xl text-emerald-600 dark:text-emerald-400">∞</span>
                <div>
                  <p class="text-sm font-medium text-emerald-700 dark:text-emerald-300">
                    {{ t('userSubscriptions.unlimited') }}
                  </p>
                  <p class="text-xs text-muted">
                    {{ t('userSubscriptions.unlimitedDesc') }}
                  </p>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import UBadge from '@nuxt/ui/components/Badge.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { useAppStore } from '@/stores/app'
import subscriptionsAPI from '@/api/subscriptions'
import type { UserSubscription } from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTimeToMinute } from '@/utils/format'
import { hasPeakRate, formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'
import { platformAccentColor, platformBadgeClass, platformLabel } from '@/utils/platformColors'
import {
  getExpirationDateRelation,
  getRemainingDurationParts,
  isOneTimeDailyQuota,
  type RemainingDurationParts
} from '@/utils/subscriptionQuota'

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()

const subscriptions = ref<UserSubscription[]>([])
const loading = ref(true)
const failed = ref(false)

function subscriptionHasPeakRate(subscription: UserSubscription): boolean {
  return hasPeakRate(subscription.group)
}

function subscriptionPeakRateLabel(subscription: UserSubscription): string {
  return formatPeakRateWindow(subscription.group, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset))
}

async function loadSubscriptions() {
  try {
    loading.value = true
    failed.value = false
    subscriptions.value = await subscriptionsAPI.getMySubscriptions()
  } catch (error) {
    failed.value = true
    console.error('Failed to load subscriptions:', error)
    appStore.showError(t('userSubscriptions.failedToLoad'))
  } finally {
    loading.value = false
  }
}

function quotaRows(subscription: UserSubscription) {
  return (['daily', 'weekly', 'monthly'] as const).flatMap(period => {
    const limit = subscription.group?.[`${period}_limit_usd`]
    if (!limit) return []
    const used = subscription[`${period}_usage_usd`] || 0
    const percent = Math.min(100, Math.max(0, used / limit * 100))
    return [{ period, used, limit, percent, windowStart: subscription[`${period}_window_start`] }]
  })
}

function formatExpirationDate(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))
  const relation = getExpirationDateRelation(expires, now)

  if (relation === null) return ''

  if (relation === 'expired') {
    return t('userSubscriptions.status.expired')
  }

  const dateStr = formatDateTimeToMinute(expires)

  if (relation === 'today') {
    return `${dateStr} (${t('common.today')})`
  }
  if (relation === 'tomorrow') {
    return `${dateStr} (${t('common.tomorrow')})`
  }

  return t('userSubscriptions.daysRemaining', { days }) + ` (${dateStr})`
}

function getExpirationClass(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))

  if (diff <= 0) return 'text-red-600 dark:text-red-400 font-medium'
  if (days <= 3) return 'text-red-600 dark:text-red-400'
  if (days <= 7) return 'text-orange-600 dark:text-orange-400'
  return 'text-gray-700 dark:text-gray-300'
}

function formatDurationParts(parts: RemainingDurationParts): string {
  if (parts.days > 0) {
    return `${parts.days}d ${parts.hours}h`
  }

  if (parts.hours > 0) {
    return `${parts.hours}h ${parts.minutes}m`
  }

  return `${parts.minutes}m`
}

function formatDailyUsageWindow(subscription: UserSubscription): string {
  if (isOneTimeDailyQuota(subscription) && subscription.expires_at) {
    const parts = getRemainingDurationParts(subscription.expires_at)
    if (!parts) return t('userSubscriptions.windowNotActive')
    return t('userSubscriptions.quotaEndsIn', { time: formatDurationParts(parts) })
  }

  return t('userSubscriptions.resetIn', {
    time: formatResetTime(subscription.daily_window_start, 24)
  })
}

function formatResetTime(windowStart: string | null, windowHours: number): string {
  if (!windowStart) return t('userSubscriptions.windowNotActive')

  const start = new Date(windowStart)
  const end = new Date(start.getTime() + windowHours * 60 * 60 * 1000)
  const parts = getRemainingDurationParts(end)

  return parts ? formatDurationParts(parts) : t('userSubscriptions.windowNotActive')
}

onMounted(() => {
  loadSubscriptions()
})
</script>
