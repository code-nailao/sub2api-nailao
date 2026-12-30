import type { AdminUsageLog, ApiKey, Group, UsageLog, User } from '@/types'

// The table consumes the same metering and billing fields as a full record.
// Display labels do not carry a user profile, key material or subscription.
export type UsageListRow = Omit<UsageLog, 'user' | 'api_key' | 'group' | 'subscription'> & {
  api_key?: Pick<ApiKey, 'id' | 'name'>
  group?: Pick<Group, 'id' | 'name'>
}

export type AdminUsageListRow = UsageListRow & Omit<AdminUsageLog, keyof UsageLog> & {
  user?: Pick<User, 'id' | 'email' | 'username' | 'deleted_at'>
}
