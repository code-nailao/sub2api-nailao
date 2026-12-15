<template>
  <DataTable
    :columns="columns"
    :data="groups"
    :loading="loading"
    :server-side-sort="true"
    default-sort-key="sort_order"
    default-sort-order="asc"
    @sort="(key, order) => emit('sort', key, order)"
  >
    <template #cell-name="{ value }">
      <span class="font-medium text-gray-900 dark:text-white">{{
        value
      }}</span>
    </template>

    <template #cell-id="{ value }">
      <span class="font-mono text-xs text-gray-500 dark:text-gray-400"
        >#{{ value }}</span
      >
    </template>

    <template #cell-platform="{ value }">
      <GroupPlatformBadge :platform="value" icon />
    </template>

    <template #cell-billing_type="{ row }">
      <div class="space-y-1">
        <!-- Type Badge -->
        <span
          :class="[
            'inline-block rounded-full px-2 py-0.5 text-xs font-medium',
            row.subscription_type === 'subscription'
              ? 'bg-violet-100 text-violet-700 dark:bg-violet-900/30 dark:text-violet-400'
              : 'bg-gray-100 text-gray-600 dark:bg-gray-700 dark:text-gray-300',
          ]"
        >
          {{
            row.subscription_type === "subscription"
              ? t("admin.groups.subscription.subscription")
              : t("admin.groups.subscription.standard")
          }}
        </span>
        <!-- Subscription Limits - compact single line -->
        <div
          v-if="row.subscription_type === 'subscription'"
          class="space-y-0.5 text-xs text-gray-500 dark:text-gray-400"
        >
          <div
            v-if="
              row.daily_limit_usd ||
              row.weekly_limit_usd ||
              row.monthly_limit_usd
            "
            class="flex flex-wrap items-center gap-x-1 gap-y-0.5"
          >
            <span v-if="row.daily_limit_usd" class="whitespace-nowrap">
              <span
                v-if="usageLoading"
                class="font-medium text-gray-400 dark:text-gray-500"
                >—</span
              >
              <span
                v-else
                :class="
                  getQuotaUsageClass(
                    usageMap.get(row.id)?.today_cost ?? 0,
                    row.daily_limit_usd
                  )
                "
                >{{
                  formatUsd(usageMap.get(row.id)?.today_cost ?? 0)
                }}</span
              >
              <span class="text-gray-400 dark:text-gray-500">
                / {{ formatUsd(row.daily_limit_usd) }}/{{
                  t("admin.groups.limitDay")
                }}</span
              >
            </span>
            <span
              v-if="
                row.daily_limit_usd &&
                (row.weekly_limit_usd || row.monthly_limit_usd)
              "
              class="mx-1 text-gray-300 dark:text-gray-600"
              >·</span
            >
            <span v-if="row.weekly_limit_usd" class="whitespace-nowrap"
              >{{ formatUsd(row.weekly_limit_usd) }}/{{
                t("admin.groups.limitWeek")
              }}</span
            >
            <span
              v-if="row.weekly_limit_usd && row.monthly_limit_usd"
              class="mx-1 text-gray-300 dark:text-gray-600"
              >·</span
            >
            <span v-if="row.monthly_limit_usd" class="whitespace-nowrap"
              >{{ formatUsd(row.monthly_limit_usd) }}/{{
                t("admin.groups.limitMonth")
              }}</span
            >
          </div>
          <span v-else class="text-gray-400 dark:text-gray-500">{{
            t("admin.groups.subscription.noLimit")
          }}</span>
          <div class="text-gray-400 dark:text-gray-500">
            {{ t("admin.groups.usageTotal") }}
            <span class="ml-1 font-medium text-gray-600 dark:text-gray-300"
              >{{
                usageLoading
                  ? "—"
                  : formatUsd(usageMap.get(row.id)?.total_cost ?? 0)
              }}</span
            >
          </div>
        </div>
      </div>
    </template>

    <template #cell-rate_multiplier="{ value }">
      <span class="text-sm text-gray-700 dark:text-gray-300"
        >{{ value }}x</span
      >
    </template>

    <template #cell-is_exclusive="{ value }">
      <span :class="['badge', value ? 'badge-primary' : 'badge-gray']">
        {{
          value ? t("admin.groups.exclusive") : t("admin.groups.public")
        }}
      </span>
    </template>

    <template #cell-account_count="{ row }">
      <div class="space-y-0.5 text-xs">
        <div>
          <span class="text-gray-500 dark:text-gray-400">{{
            t("admin.groups.accountsAvailable")
          }}</span>
          <span
            class="ml-1 font-medium text-emerald-600 dark:text-emerald-400"
            >{{ row.active_account_count || 0 }}</span
          >
          <span
            class="ml-1 inline-flex items-center rounded bg-gray-100 px-1.5 py-0.5 font-medium text-gray-800 dark:bg-dark-600 dark:text-gray-300"
            >{{ t("admin.groups.accountsUnit") }}</span
          >
        </div>
        <div v-if="row.rate_limited_account_count">
          <span class="text-gray-500 dark:text-gray-400">{{
            t("admin.groups.accountsRateLimited")
          }}</span>
          <span
            class="ml-1 font-medium text-amber-600 dark:text-amber-400"
            >{{ row.rate_limited_account_count }}</span
          >
          <span
            class="ml-1 inline-flex items-center rounded bg-gray-100 px-1.5 py-0.5 font-medium text-gray-800 dark:bg-dark-600 dark:text-gray-300"
            >{{ t("admin.groups.accountsUnit") }}</span
          >
        </div>
        <div>
          <span class="text-gray-500 dark:text-gray-400">{{
            t("admin.groups.accountsTotal")
          }}</span>
          <span
            class="ml-1 font-medium text-gray-700 dark:text-gray-300"
            >{{ row.account_count || 0 }}</span
          >
          <span
            class="ml-1 inline-flex items-center rounded bg-gray-100 px-1.5 py-0.5 font-medium text-gray-800 dark:bg-dark-600 dark:text-gray-300"
            >{{ t("admin.groups.accountsUnit") }}</span
          >
        </div>
      </div>
    </template>

    <template #cell-capacity="{ row }">
      <GroupCapacityBadge
        v-if="capacityMap.get(row.id)"
        :concurrency-used="capacityMap.get(row.id)!.concurrency_used"
        :concurrency-max="capacityMap.get(row.id)!.concurrency_max"
        :sessions-used="capacityMap.get(row.id)!.sessions_used"
        :sessions-max="capacityMap.get(row.id)!.sessions_max"
        :rpm-used="capacityMap.get(row.id)!.rpm_used"
        :rpm-max="capacityMap.get(row.id)!.rpm_max"
      />
      <span v-else class="text-xs text-gray-400">—</span>
    </template>

    <template #cell-usage="{ row }">
      <div v-if="usageLoading" class="text-xs text-gray-400">—</div>
      <div v-else class="space-y-0.5 text-xs">
        <div class="text-gray-500 dark:text-gray-400">
          <span class="text-gray-400 dark:text-gray-500">{{
            t("admin.groups.usageToday")
          }}</span>
          <span class="ml-1 font-medium text-gray-700 dark:text-gray-300"
            >${{
              formatCost(usageMap.get(row.id)?.today_cost ?? 0)
            }}</span
          >
        </div>
        <div class="text-gray-500 dark:text-gray-400">
          <span class="text-gray-400 dark:text-gray-500">{{
            t("admin.groups.usageYesterday")
          }}</span>
          <span class="ml-1 font-medium text-gray-700 dark:text-gray-300"
            >${{
              formatCost(usageMap.get(row.id)?.yesterday_cost ?? 0)
            }}</span
          >
        </div>
        <div class="text-gray-500 dark:text-gray-400">
          <span class="text-gray-400 dark:text-gray-500">{{
            t("admin.groups.usageTotal")
          }}</span>
          <span class="ml-1 font-medium text-gray-700 dark:text-gray-300"
            >${{
              formatCost(usageMap.get(row.id)?.total_cost ?? 0)
            }}</span
          >
        </div>
      </div>
    </template>

    <template #cell-status="{ value }">
      <span
        :class="[
          'badge',
          value === 'active' ? 'badge-success' : 'badge-danger',
        ]"
      >
        {{ t("admin.accounts.status." + value) }}
      </span>
    </template>

    <template #cell-actions="{ row }">
      <div class="flex items-center gap-1 max-md:flex-wrap">
        <button
          @click="emit('edit', row)"
          class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-muted transition-colors hover:bg-gray-100 hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-400"
        >
          <Icon name="edit" size="sm" />
          <span class="text-xs">{{ t("common.edit") }}</span>
        </button>
        <button
          v-if="!authStore.isSimpleMode"
          data-testid="group-duplicate"
          :title="
            duplicatingGroupIds.has(row.id)
              ? t('admin.groups.duplicating')
              : t('admin.groups.duplicate')
          "
          :disabled="duplicatingGroupIds.has(row.id)"
          @click="emit('duplicate', row)"
          class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-muted transition-colors hover:bg-gray-100 hover:text-primary-600 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-dark-700 dark:hover:text-primary-400"
        >
          <Icon name="copy" size="sm" />
          <span class="text-xs">
            {{
              duplicatingGroupIds.has(row.id)
                ? t("admin.groups.duplicating")
                : t("admin.groups.duplicate")
            }}
          </span>
        </button>
        <button
          v-if="!authStore.isSimpleMode && row.platform === 'composite'"
          data-testid="group-composite-routes"
          @click="emit('compositeRoutes', row)"
          class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-muted transition-colors hover:bg-gray-100 hover:text-cyan-600 dark:hover:bg-dark-700 dark:hover:text-cyan-400"
        >
          <Icon name="swap" size="sm" />
          <span class="text-xs">{{
            t("admin.groups.compositeRoutes.action")
          }}</span>
        </button>
        <button
          v-if="!authStore.isSimpleMode"
          data-testid="group-rate-multipliers"
          @click="emit('rateMultipliers', row)"
          class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-muted transition-colors hover:bg-gray-100 hover:text-purple-600 dark:hover:bg-dark-700 dark:hover:text-purple-400"
        >
          <Icon name="dollar" size="sm" />
          <span class="text-xs">{{
            t("admin.groups.rateMultipliers")
          }}</span>
        </button>
        <button
          v-if="!authStore.isSimpleMode"
          data-testid="group-rpm-overrides"
          @click="emit('rpmOverrides', row)"
          class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-muted transition-colors hover:bg-gray-100 hover:text-orange-600 dark:hover:bg-dark-700 dark:hover:text-orange-400"
        >
          <Icon name="bolt" size="sm" />
          <span class="text-xs">{{
            t("admin.groups.rpmOverrides")
          }}</span>
        </button>
        <button
          @click="emit('delete', row)"
          class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-muted transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
        >
          <Icon name="trash" size="sm" />
          <span class="text-xs">{{ t("common.delete") }}</span>
        </button>
      </div>
    </template>

    <template #empty>
      <EmptyState
        :title="t('admin.groups.noGroupsYet')"
        :description="t('admin.groups.createFirstGroup')"
        :action-text="t('admin.groups.createGroup')"
        @action="emit('create')"
      />
    </template>
  </DataTable>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import DataTable from '@/components/common/DataTable.vue'
import GroupCapacityBadge from '@/components/common/GroupCapacityBadge.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'
import type { AdminGroup } from '@/types'
import type { Column } from '@/components/common/types'
import type { GroupCapacity, GroupUsage } from './useGroupList'
import GroupPlatformBadge from './GroupPlatformBadge.vue'

defineProps<{
  groups: AdminGroup[]
  loading: boolean
  columns: Column[]
  usageLoading: boolean
  usageMap: Map<number, GroupUsage>
  capacityMap: Map<number, GroupCapacity>
  duplicatingGroupIds: Set<number>
}>()
const emit = defineEmits<{
  create: []
  edit: [group: AdminGroup]
  delete: [group: AdminGroup]
  duplicate: [group: AdminGroup]
  rateMultipliers: [group: AdminGroup]
  rpmOverrides: [group: AdminGroup]
  compositeRoutes: [group: AdminGroup]
  sort: [key: string, order: 'asc' | 'desc']
}>()
const { t } = useI18n()
const authStore = useAuthStore()

const formatCost = (cost: number): string => {
  if (cost >= 1000) return cost.toFixed(0)
  if (cost >= 100) return cost.toFixed(1)
  return cost.toFixed(2)
}

const formatUsd = (cost: number | null | undefined): string =>
  `$${formatCost(cost ?? 0)}`

const getQuotaUsageClass = (
  used: number,
  limit: number | null | undefined,
): string => {
  if (!limit || limit <= 0) {
    return 'font-medium text-gray-700 dark:text-gray-300'
  }
  const ratio = used / limit
  if (ratio >= 1) {
    return 'font-semibold text-red-600 dark:text-red-400'
  }
  if (ratio >= 0.8) {
    return 'font-semibold text-amber-600 dark:text-amber-400'
  }
  return 'font-medium text-gray-700 dark:text-gray-300'
}
</script>
