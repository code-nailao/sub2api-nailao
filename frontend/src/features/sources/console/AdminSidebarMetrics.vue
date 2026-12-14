<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import SidebarSummary from './SidebarSummary.vue'
import { formatDashboardCount, useAdminMetrics } from './adminMetrics'

const props = defineProps<{ userId: number }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const { t } = useI18n()
const stats = useAdminMetrics(() => props.userId)
</script>

<template>
  <SidebarSummary class="admin-sidebar-metrics" data-testid="admin-sidebar-metrics" to="/admin/dashboard" :title="t('nav.dashboard')" @navigate="emit('navigate', $event)">
    <dt><Icon name="cube" size="sm" aria-hidden="true" />{{ t('admin.dashboard.todayTokens') }}</dt>
    <dd :title="stats?.today_tokens?.toLocaleString()">{{ formatDashboardCount(stats?.today_tokens) }}</dd>
    <dt><Icon name="bolt" size="sm" aria-hidden="true" />RPM</dt>
    <dd :title="stats?.rpm?.toLocaleString()">{{ formatDashboardCount(stats?.rpm) }}</dd>
  </SidebarSummary>
</template>

<style scoped>
.admin-sidebar-metrics dt { display: flex; align-items: center; gap: 6px; }
.admin-sidebar-metrics dt svg { width: 14px; height: 14px; flex: none; }
.admin-sidebar-metrics dd { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
