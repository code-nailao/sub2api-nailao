<template>
  <AppLayout>
    <div class="space-y-6">
      <div
        class="relative"
        :class="{ 'rounded-[var(--console-radius-card)] bg-[var(--console-surface)] ring-1 ring-inset ring-[var(--console-line)]': summary.failed && !summary.data }"
      >
        <DashboardLoadError
          v-if="summary.failed"
          class="absolute inset-x-0 z-10"
          :class="summary.data ? 'top-full' : 'inset-y-0 m-auto h-fit w-fit max-w-full justify-center'"
          :compact="!!summary.data"
          :message="t('dashboard.summaryFailed')"
          :retained="!!summary.data"
          @retry="summary.load"
        />
        <UserDashboardStats
          :stats="summary.data"
          :balance="authStore.user?.balance || 0"
          :is-simple="authStore.isSimpleMode"
          :failed="summary.failed"
        />
      </div>

      <TeamSummary v-if="!authStore.isSimpleMode" />
      <UserDashboardCharts
        v-model:start-date="startDate"
        v-model:end-date="endDate"
        v-model:granularity="granularity"
        :snapshot="charts.data"
        :loading="charts.loading"
        :failed="charts.failed"
        :refreshing="summary.loading || charts.loading || recent.loading || quotas.loading"
        @refresh="refreshAll"
        @retry="charts.load"
      >
        <template #activity="{ metric }">
          <DashboardActivity v-if="authStore.user?.id" :key="authStore.user.id" :metric="metric" :refresh="refreshVersion" />
        </template>
      </UserDashboardCharts>
      <div class="grid gap-4 lg:grid-cols-[minmax(0,1.75fr)_minmax(17rem,1fr)]">
        <UserDashboardRecentUsage
          :data="recent.data"
          :loading="recent.loading"
          :failed="recent.failed"
          :start-date="startDate"
          :end-date="endDate"
          :is-simple="authStore.isSimpleMode"
          @retry="recent.load"
        />
        <UserDashboardQuickActions :is-simple="authStore.isSimpleMode" />
      </div>

      <PlatformBreakdown
        v-if="!authStore.isSimpleMode"
        v-model:expanded="platformsOpen"
        :stats="summary.data"
        :platform-quotas="quotas.data"
        :loading="quotas.loading"
        :failed="quotas.failed"
        @retry="quotas.load"
      />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { usageAPI } from '@/api/usage'
import { getMyPlatformQuotas } from '@/api/user'
import AppLayout from '@/components/layout/AppLayout.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import DashboardActivity from '@/features/sources/console/dashboard/DashboardActivity.vue'
import TeamSummary from '@/features/sources/teams/TeamSummary.vue'
import DashboardLoadError from '@/features/sources/console/dashboard/DashboardLoadError.vue'
import PlatformBreakdown from '@/features/sources/console/dashboard/PlatformBreakdown.vue'
import { overviewSnapshots, useDashboardSection } from '@/features/sources/console/dashboard/useDashboardSection'
import { useAuthStore } from '@/stores/auth'
import { formatDateLocalInput } from '@/utils/format'

const { t } = useI18n()
const authStore = useAuthStore()
const today = new Date()
const endDate = ref(formatDateLocalInput(today))
const startDate = ref(formatDateLocalInput(new Date(today.getFullYear(), today.getMonth(), today.getDate() - 6)))
const granularity = ref<'day' | 'hour'>('day')
const platformsOpen = ref(false)
const refreshVersion = ref(0)
const range = () => ({ start_date: startDate.value, end_date: endDate.value })

const summary = useDashboardSection(async signal => {
  const userId = authStore.user?.id
  const [, stats] = await Promise.all([authStore.refreshUser(signal), usageAPI.getDashboardStats(signal)])
  if (authStore.user?.id !== userId) throw new Error('Dashboard account changed')
  return stats
}, [], overviewSnapshots)
const charts = useDashboardSection(() => usageAPI.getDashboardSnapshotV2({
  ...range(),
  granularity: granularity.value,
  include_trend: true,
  include_model_stats: true,
  include_group_stats: false,
}), [startDate, endDate, granularity])
const recent = useDashboardSection(async signal => {
  const result = await usageAPI.query({
    ...range(), page: 1, page_size: 5, sort_by: 'created_at', sort_order: 'desc',
  }, { signal })
  return result.items
}, [startDate, endDate])
const quotas = useDashboardSection(async () => (await getMyPlatformQuotas()).platform_quotas ?? [])

watch(platformsOpen, open => {
  if (open && !authStore.isSimpleMode && !quotas.data && !quotas.loading) void quotas.load()
})
watch(() => authStore.isSimpleMode, simple => {
  if (simple) {
    platformsOpen.value = false
    quotas.clear()
  }
})

function refreshAll() {
  refreshVersion.value++
  void summary.load()
  void charts.load()
  void recent.load()
  if (platformsOpen.value && !authStore.isSimpleMode) void quotas.load()
  else quotas.clear()
}

onMounted(refreshAll)
</script>
