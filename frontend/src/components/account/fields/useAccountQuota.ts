import { reactive } from 'vue'
import { QUOTA_NOTIFY_DIMS, useQuotaNotifyState, type QuotaNotifyDim } from '@/composables/useQuotaNotifyState'
import type { QuotaResetMode } from '@/constants/account'
import type { Account } from '@/types'
import { supportsAccountQuota } from '@/utils/accountQuota'

export interface AccountQuotaLimits {
  totalLimit: number | null
  dailyLimit: number | null
  weeklyLimit: number | null
  dailyResetMode: QuotaResetMode | null
  dailyResetHour: number | null
  weeklyResetMode: QuotaResetMode | null
  weeklyResetDay: number | null
  weeklyResetHour: number | null
  resetTimezone: string | null
}

export type QuotaNotifications = ReturnType<typeof useQuotaNotifyState>['state']

function readLimits(account?: Account): AccountQuotaLimits {
  const extra = account?.extra
  function limit(value: unknown) {
    // Bedrock credentials historically populate the draft with the stored number, including zero.
    if (account?.type === 'bedrock' && account.credentials) return typeof value === 'number' ? value : null
    const stored = value as number | undefined
    return stored != null && stored > 0 ? stored : null
  }
  return {
    totalLimit: limit(extra?.quota_limit),
    dailyLimit: limit(extra?.quota_daily_limit),
    weeklyLimit: limit(extra?.quota_weekly_limit),
    dailyResetMode: (extra?.quota_daily_reset_mode as QuotaResetMode) || null,
    dailyResetHour: (extra?.quota_daily_reset_hour as number) ?? null,
    weeklyResetMode: (extra?.quota_weekly_reset_mode as QuotaResetMode) || null,
    weeklyResetDay: (extra?.quota_weekly_reset_day as number) ?? null,
    weeklyResetHour: (extra?.quota_weekly_reset_hour as number) ?? null,
    resetTimezone: (extra?.quota_reset_timezone as string) || null
  }
}

export function useAccountQuota({ clearHiddenFields = false } = {}) {
  const notify = useQuotaNotifyState()
  const limits = reactive(readLimits())

  function load(account: Account) {
    const supported = supportsAccountQuota(account.type)
    Object.assign(limits, readLimits(supported ? account : undefined))
    if (supported) notify.loadFromExtra(account.extra)
    else notify.reset()
  }

  function resetLimits() {
    Object.assign(limits, readLimits())
    notify.reset()
  }

  // QuotaLimitCard may emit several changes synchronously when a dimension is disabled.
  function updateLimits(patch: Partial<AccountQuotaLimits>) {
    Object.assign(limits, patch)
    if (!clearHiddenFields) return

    // Clearing a limit hides its notification controls without emitting a notification change.
    for (const dim of QUOTA_NOTIFY_DIMS) {
      const key = `${dim}Limit` as const
      if (key in patch && (patch[key] ?? 0) <= 0) {
        updateNotification(dim, { enabled: null })
      }
    }
    if (limits.dailyResetMode !== 'fixed') limits.dailyResetHour = null
    if (limits.weeklyResetMode !== 'fixed') {
      limits.weeklyResetDay = null
      limits.weeklyResetHour = null
    }
    if (limits.dailyResetMode !== 'fixed' && limits.weeklyResetMode !== 'fixed') limits.resetTimezone = null
  }

  function updateNotification(dim: QuotaNotifyDim, patch: Partial<QuotaNotifications[QuotaNotifyDim]>) {
    const notification = notify.state[dim]
    Object.assign(notification, patch)
    if (clearHiddenFields && !notification.enabled) {
      notification.threshold = null
      notification.thresholdType = null
    }
  }

  function writeToExtra(extra: Record<string, unknown>, mode: 'create' | 'update') {
    const { totalLimit, dailyLimit, weeklyLimit, dailyResetMode, weeklyResetMode } = limits
    if (totalLimit != null && totalLimit > 0) extra.quota_limit = totalLimit
    else if (mode === 'update') delete extra.quota_limit

    if (dailyLimit != null && dailyLimit > 0) {
      extra.quota_daily_limit = dailyLimit
    } else if (mode === 'update') {
      delete extra.quota_daily_limit
      delete extra.quota_daily_used
      delete extra.quota_daily_start
    }
    if (weeklyLimit != null && weeklyLimit > 0) {
      extra.quota_weekly_limit = weeklyLimit
    } else if (mode === 'update') {
      delete extra.quota_weekly_limit
      delete extra.quota_weekly_used
      delete extra.quota_weekly_start
    }

    const dailyFixed = dailyResetMode === 'fixed' && (mode === 'update' || (dailyLimit ?? 0) > 0)
    const weeklyFixed = weeklyResetMode === 'fixed' && (mode === 'update' || (weeklyLimit ?? 0) > 0)
    if (dailyFixed) {
      extra.quota_daily_reset_mode = 'fixed'
      extra.quota_daily_reset_hour = limits.dailyResetHour ?? 0
    } else if (mode === 'update') {
      delete extra.quota_daily_reset_mode
      delete extra.quota_daily_reset_hour
    }
    if (weeklyFixed) {
      extra.quota_weekly_reset_mode = 'fixed'
      extra.quota_weekly_reset_day = limits.weeklyResetDay ?? 1
      extra.quota_weekly_reset_hour = limits.weeklyResetHour ?? 0
    } else if (mode === 'update') {
      delete extra.quota_weekly_reset_mode
      delete extra.quota_weekly_reset_day
      delete extra.quota_weekly_reset_hour
    }
    if (dailyFixed || weeklyFixed) {
      extra.quota_reset_timezone = limits.resetTimezone || 'UTC'
    } else if (mode === 'update') {
      delete extra.quota_reset_timezone
    }
    if (mode === 'update' || notify.globalEnabled.value) notify.writeToExtra(extra, mode)
  }

  return {
    fields: reactive({ limits, notifications: notify.state, notifyGlobalEnabled: notify.globalEnabled }),
    loadGlobalState: notify.loadGlobalState,
    resetLimits,
    load,
    updateLimits,
    updateNotification,
    writeToExtra
  }
}
