<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QuotaNotifyDim } from '@/composables/useQuotaNotifyState'
import type { AccountPlatform, AccountType } from '@/types'
import QuotaLimitCard from '../QuotaLimitCard.vue'
import type { AccountQuotaLimits, QuotaNotifications } from './useAccountQuota'

const props = defineProps<{
  platform: AccountPlatform
  type: AccountType
  limits: AccountQuotaLimits
  notifications: QuotaNotifications
  notifyGlobalEnabled: boolean
}>()
const emit = defineEmits<{
  limits: [patch: Partial<AccountQuotaLimits>]
  notification: [dim: QuotaNotifyDim, patch: Partial<QuotaNotifications[QuotaNotifyDim]>]
}>()
const { t } = useI18n()
const hint = computed(() => props.platform === 'anthropic' && (props.type === 'apikey' || props.type === 'bedrock')
  ? 'admin.accounts.quotaControl.hint'
  : 'admin.accounts.quotaLimitHint'
)
</script>

<template>
  <div class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4">
    <div class="mb-3">
      <h3 class="input-label mb-0 text-base font-semibold">{{ t('admin.accounts.quotaControl.title') }}</h3>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t(hint) }}</p>
    </div>
    <QuotaLimitCard
      :key="hint"
      v-bind="limits"
      :quota-notify-global-enabled="notifyGlobalEnabled"
      :quota-notify-daily-enabled="notifications.daily.enabled"
      :quota-notify-daily-threshold="notifications.daily.threshold"
      :quota-notify-daily-threshold-type="notifications.daily.thresholdType"
      :quota-notify-weekly-enabled="notifications.weekly.enabled"
      :quota-notify-weekly-threshold="notifications.weekly.threshold"
      :quota-notify-weekly-threshold-type="notifications.weekly.thresholdType"
      :quota-notify-total-enabled="notifications.total.enabled"
      :quota-notify-total-threshold="notifications.total.threshold"
      :quota-notify-total-threshold-type="notifications.total.thresholdType"
      @update:total-limit="emit('limits', { totalLimit: $event })"
      @update:daily-limit="emit('limits', { dailyLimit: $event })"
      @update:weekly-limit="emit('limits', { weeklyLimit: $event })"
      @update:daily-reset-mode="emit('limits', { dailyResetMode: $event })"
      @update:daily-reset-hour="emit('limits', { dailyResetHour: $event })"
      @update:weekly-reset-mode="emit('limits', { weeklyResetMode: $event })"
      @update:weekly-reset-day="emit('limits', { weeklyResetDay: $event })"
      @update:weekly-reset-hour="emit('limits', { weeklyResetHour: $event })"
      @update:reset-timezone="emit('limits', { resetTimezone: $event })"
      @update:quota-notify-daily-enabled="emit('notification', 'daily', { enabled: $event })"
      @update:quota-notify-daily-threshold="emit('notification', 'daily', { threshold: $event })"
      @update:quota-notify-daily-threshold-type="emit('notification', 'daily', { thresholdType: $event })"
      @update:quota-notify-weekly-enabled="emit('notification', 'weekly', { enabled: $event })"
      @update:quota-notify-weekly-threshold="emit('notification', 'weekly', { threshold: $event })"
      @update:quota-notify-weekly-threshold-type="emit('notification', 'weekly', { thresholdType: $event })"
      @update:quota-notify-total-enabled="emit('notification', 'total', { enabled: $event })"
      @update:quota-notify-total-threshold="emit('notification', 'total', { threshold: $event })"
      @update:quota-notify-total-threshold-type="emit('notification', 'total', { thresholdType: $event })"
    />
  </div>
</template>
