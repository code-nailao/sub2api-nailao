<template>
  <div class="flex flex-wrap-reverse items-start justify-between gap-3">
    <AccountTableFilters
      :search-query="params.search"
      :filters="params"
      :groups="groups"
      @update:filters="updateFilters"
      @change="applyFilters"
      @update:search-query="updateSearch"
    >
      <template #after-group>
        <Select
          v-if="showMetricsWindow"
          :model-value="windowHours"
          :options="metricWindowOptions"
          :searchable="false"
          :aria-label="selectedMetricWindowLabel"
          class="col-span-2 min-w-0 sm:shrink-0"
          @update:model-value="setMetricWindow"
        >
          <template #selected>{{ selectedMetricWindowLabel }}</template>
        </Select>
      </template>
    </AccountTableFilters>
    <AccountTableActions
      :loading="loading"
      @refresh="handleManualRefresh"
      @create="openTool('create')"
    >
      <template #after>
        <button
          type="button"
          class="btn btn-secondary px-2 md:px-3"
          :title="t('sourcesBalance.refreshPage')"
          :aria-label="t('sourcesBalance.refreshPage')"
          :disabled="balances.refreshing.value || !balances.supportsRefresh.value"
          @click="balances.refreshPage"
        >
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': balances.refreshing.value }" />
          <span class="hidden md:inline">{{ t(balances.refreshing.value ? 'sourcesBalance.refreshing' : 'sourcesBalance.refreshPage') }}</span>
        </button>
        <!-- Auto Refresh Dropdown -->
        <div class="relative" ref="autoRefreshDropdownRef">
          <button
            @click="
              showAutoRefreshDropdown = !showAutoRefreshDropdown;
              showAccountToolsDropdown = false
            "
            class="btn btn-secondary px-2 md:px-3"
            :aria-label="t('admin.accounts.autoRefresh')"
            :title="t('admin.accounts.autoRefresh')"
            :aria-expanded="showAutoRefreshDropdown"
          >
            <Icon name="refresh" size="sm" :class="[autoRefreshEnabled ? 'animate-spin' : '']" />
            <span v-if="autoRefreshEnabled" class="hidden tabular-nums md:inline-grid">
              <span aria-hidden="true" class="invisible col-start-1 row-start-1">
                {{ t('admin.accounts.autoRefreshCountdown', { seconds: autoRefreshIntervalSeconds }) }}
              </span>
              <span class="col-start-1 row-start-1">
                {{ t('admin.accounts.autoRefreshCountdown', { seconds: autoRefreshCountdown }) }}
              </span>
            </span>
            <span v-else class="hidden md:inline">{{ t('admin.accounts.autoRefresh') }}</span>
          </button>
          <div
            v-if="showAutoRefreshDropdown"
            :style="autoRefreshMenuStyle"
            class="absolute z-50 overflow-y-auto overscroll-contain rounded-lg border border-gray-200 bg-white shadow-lg dark:border-dark-700 dark:bg-dark-800"
          >
            <div class="p-2">
              <button
                :aria-pressed="autoRefreshEnabled"
                @click="setAutoRefreshEnabled(!autoRefreshEnabled)"
                class="flex w-full items-center justify-between rounded-md px-3 py-2 text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700"
              >
                <span>{{ t('admin.accounts.enableAutoRefresh') }}</span>
                <Icon v-if="autoRefreshEnabled" name="check" size="sm" class="text-primary-600 dark:text-primary-300" />
              </button>
              <div class="my-1 border-t border-gray-100 dark:border-dark-700"></div>
              <button
                v-for="sec in autoRefreshIntervals"
                :key="sec"
                :aria-pressed="autoRefreshIntervalSeconds === sec"
                @click="setAutoRefreshInterval(sec)"
                class="flex w-full items-center justify-between rounded-md px-3 py-2 text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700"
              >
                <span>{{ autoRefreshIntervalLabel(sec) }}</span>
                <Icon v-if="autoRefreshIntervalSeconds === sec" name="check" size="sm" class="text-primary-600 dark:text-primary-300" />
              </button>
            </div>
          </div>
        </div>

        <!-- More Tools Dropdown -->
        <div class="relative" ref="accountToolsDropdownRef">
          <button
            ref="accountToolsTriggerRef"
            @click="toggleAccountToolsDropdown"
            class="btn btn-secondary px-2 md:px-3"
            :aria-label="t('admin.accounts.moreActions')"
            :title="t('admin.accounts.moreActions')"
            :aria-expanded="showAccountToolsDropdown"
          >
            <Icon name="more" size="sm" class="md:mr-1.5" />
            <span class="hidden md:inline">{{ t('admin.accounts.moreActions') }}</span>
            <Icon name="chevronDown" size="xs" class="ml-1 hidden md:inline" />
          </button>
          <Teleport to="body">
            <div
              v-if="showAccountToolsDropdown"
              class="fixed z-[9999] origin-top-right overflow-hidden rounded-lg border border-gray-200 bg-white shadow-xl dark:border-dark-700 dark:bg-dark-800"
              :style="accountToolsDropdownStyle"
              @click.stop
            >
              <div class="overflow-y-auto p-2" :style="{ maxHeight: `${accountToolsDropdownPosition.maxHeight}px` }">
                <div class="px-2 py-2">
                  <div class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500">
                    {{ t('admin.accounts.dataActions') }}
                  </div>
                </div>
                <button class="account-tools-menu-item" @click="openTool('sync')">
                  <span class="account-tools-menu-icon bg-blue-50 text-blue-600 dark:bg-blue-900/30 dark:text-blue-300">
                    <Icon name="sync" size="sm" />
                  </span>
                  <span class="flex-1 text-left">{{ t('admin.accounts.syncFromCrs') }}</span>
                </button>
                <button class="account-tools-menu-item" @click="openTool('import')">
                  <span class="account-tools-menu-icon bg-emerald-50 text-emerald-600 dark:bg-emerald-900/30 dark:text-emerald-300">
                    <Icon name="upload" size="sm" />
                  </span>
                  <span class="flex-1 text-left">{{ t('admin.accounts.dataImport') }}</span>
                </button>
                <button class="account-tools-menu-item" @click="openTool('export')">
                  <span class="account-tools-menu-icon bg-violet-50 text-violet-600 dark:bg-violet-900/30 dark:text-violet-300">
                    <Icon name="download" size="sm" />
                  </span>
                  <span class="flex-1 text-left">
                    {{ selectedCount ? t('admin.accounts.dataExportSelected') : t('admin.accounts.dataExport') }}
                  </span>
                  <span
                    v-if="selectedCount"
                    class="rounded-full bg-primary-100 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/40 dark:text-primary-300"
                  >
                    {{ t('admin.accounts.selectedCount', { count: selectedCount }) }}
                  </span>
                </button>

                <div class="my-2 border-t border-gray-100 dark:border-dark-700"></div>
                <div class="px-2 py-2">
                  <div class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500">
                    {{ t('admin.accounts.toolActions') }}
                  </div>
                </div>
                <button class="account-tools-menu-item" @click="openTool('probeSettings')">
                  <span class="account-tools-menu-icon bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-300">
                    <Icon name="beaker" size="sm" />
                  </span>
                  <span class="flex-1 text-left">{{ t('admin.accounts.quality.settings') }}</span>
                </button>
                <button v-if="canEditVisibility" type="button" class="account-tools-menu-item" aria-haspopup="dialog" @click="openTool('qualityVisibility')">
                  <span class="account-tools-menu-icon bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-300">
                    <Icon name="eyeOff" size="sm" aria-hidden="true" />
                  </span>
                  <span class="flex-1 text-left">{{ visibilityLabel }}</span>
                </button>
                <button class="account-tools-menu-item" @click="openTool('probeBanks')">
                  <span class="account-tools-menu-icon bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-300">
                    <Icon name="book" size="sm" />
                  </span>
                  <span class="flex-1 text-left">{{ t('admin.accounts.quality.banks') }}</span>
                </button>
                <button class="account-tools-menu-item" @click="openTool('rules')">
                  <span class="account-tools-menu-icon bg-amber-50 text-amber-600 dark:bg-amber-900/30 dark:text-amber-300">
                    <Icon name="shield" size="sm" />
                  </span>
                  <span class="flex-1 text-left">{{ t('admin.errorPassthrough.title') }}</span>
                </button>
                <button class="account-tools-menu-item" @click="openTool('tls')">
                  <span class="account-tools-menu-icon bg-slate-100 text-slate-600 dark:bg-slate-700 dark:text-slate-200">
                    <Icon name="lock" size="sm" />
                  </span>
                  <span class="flex-1 text-left">{{ t('admin.tlsFingerprintProfiles.title') }}</span>
                </button>

                <div class="my-2 border-t border-gray-100 dark:border-dark-700"></div>
                <div class="px-2 py-2">
                  <div class="flex items-center justify-between gap-3">
                    <span class="text-xs font-semibold uppercase tracking-wide text-gray-400 dark:text-gray-500">
                      {{ t('admin.accounts.viewColumns') }}
                    </span>
                    <Icon name="grid" size="sm" class="text-gray-400" />
                  </div>
                </div>
                <div class="grid grid-cols-1 gap-1">
                  <button
                    v-for="col in toggleableColumns"
                    :key="col.key"
                    :aria-pressed="isColumnVisible(col.key)"
                    @click="toggleColumn(col.key)"
                    class="flex w-full items-center justify-between rounded-md px-3 py-2 text-sm text-gray-700 transition-colors hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700"
                  >
                    <span class="truncate">{{ col.label }}</span>
                    <Icon v-if="isColumnVisible(col.key)" name="check" size="sm" class="text-primary-600 dark:text-primary-300" />
                  </button>
                </div>
              </div>
            </div>
          </Teleport>
        </div>
      </template>
    </AccountTableActions>
  </div>
  <QualityVisibilityDialog
    v-if="canEditVisibility && visibilityOpen !== undefined" :open="visibilityOpen"
    @close="visibilityOpen = false" @changed="list.quality.reload"
  />
  <div
    v-if="hasPendingListSync"
    class="mt-2 flex items-center justify-between rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:border-amber-700/40 dark:bg-amber-900/20 dark:text-amber-200"
  >
    <span>{{ t('admin.accounts.listPendingSyncHint') }}</span>
    <button
      class="btn btn-secondary px-2 py-1 text-xs"
      @click="syncPendingListChanges"
    >
      {{ t('admin.accounts.listPendingSyncAction') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AccountTableActions from '@/components/admin/account/AccountTableActions.vue'
import AccountTableFilters from '@/components/admin/account/AccountTableFilters.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { useToolbarMenu } from '@/features/sources/console/useToolbarMenu'
import { getFloatingPanelPosition } from '@/utils/floatingPanel'
import { autoRefreshIntervals } from './useAccountAutoRefresh'
import { metricWindowHours } from './quality/api'
import { QualityVisibilityDialog, useVisibilityDialog } from './quality/useVisibilityDialog'
import type { AccountTool } from './useAccountDialogs'
import type { AccountList } from './useAccountList'

const { list } = defineProps<{ list: AccountList }>()
const emit = defineEmits<{
  change: [immediate: boolean]
  tool: [kind: AccountTool]
  menuChange: [open: boolean]
}>()
const { t } = useI18n()
const { visibilityLabel, canEditVisibility, visibilityOpen } = useVisibilityDialog()
const { params, groups, balances, loading, toggleColumn, handleManualRefresh, hasPendingListSync, syncPendingListChanges } = list
const { selectedCount } = list.selection
const { cols, isColumnVisible, toggleableColumns } = list.columns
const { windowHours } = list.quality.metrics
const showMetricsWindow = computed(() => cols.value.some(column => column.key === 'quality_metrics'))
const metricWindowOptions = computed(() => metricWindowHours.map(hours => ({ value: hours, label: metricWindowLabel(hours) })))
const selectedMetricWindowLabel = computed(() =>
  t('admin.accounts.quality.windowControl', { period: metricWindowLabel(windowHours.value) })
)
const {
  autoRefreshEnabled, autoRefreshIntervalSeconds, autoRefreshCountdown, setAutoRefreshEnabled, setAutoRefreshInterval
} = list.refresh

function metricWindowLabel(hours: number) {
  return t('admin.accounts.quality.windowOption', { duration: t('admin.accounts.quality.windowDuration', hours) })
}

function setMetricWindow(value: string | number | boolean | null) {
  if (typeof value === 'number') windowHours.value = value
}

// SearchInput emits both the immediate model update and a delayed search.
// Invalidate selection immediately and debounce the list request only once.
let lastFilters: string | undefined
function updateSearch(search: string) {
  params.search = search
  applyFilters()
}

function updateFilters(filters: Record<string, unknown>) {
  const previousGroup = params.group
  for (const key of ['platform', 'type', 'status', 'group', 'privacy_mode'] as const) {
    if (key in filters) params[key] = String(filters[key] ?? '')
  }
  if (params.group !== previousGroup) applyFilters(true)
}

function applyFilters(immediate = false) {
  const { search, platform, type, status, group, privacy_mode } = params
  const next = JSON.stringify([search, platform, type, status, group, privacy_mode])
  if (lastFilters === next) return
  lastFilters = next
  emit('change', immediate)
}

const { open: showAutoRefreshDropdown, root: autoRefreshDropdownRef, style: autoRefreshMenuStyle } = useToolbarMenu(224)
// Account tools dropdown
const { open: showAccountToolsDropdown, root: accountToolsDropdownRef } = useToolbarMenu()
const accountToolsTriggerRef = ref<HTMLElement | null>(null)
const accountToolsDropdownPosition = reactive({
  top: null as number | null,
  bottom: null as number | null,
  left: 16,
  width: 320,
  maxHeight: 0
})
const accountToolsDropdownStyle = computed(() => ({
  top: accountToolsDropdownPosition.top == null ? 'auto' : `${accountToolsDropdownPosition.top}px`,
  bottom: accountToolsDropdownPosition.bottom == null ? 'auto' : `${accountToolsDropdownPosition.bottom}px`,
  left: `${accountToolsDropdownPosition.left}px`,
  width: `${accountToolsDropdownPosition.width}px`
}))

const autoRefreshIntervalLabel = (sec: number) => {
  if (sec === 5) return t('admin.accounts.refreshInterval5s')
  if (sec === 10) return t('admin.accounts.refreshInterval10s')
  if (sec === 15) return t('admin.accounts.refreshInterval15s')
  if (sec === 30) return t('admin.accounts.refreshInterval30s')
  return `${sec}s`
}

const updateAccountToolsDropdownPosition = () => {
  const trigger = accountToolsTriggerRef.value
  if (!trigger) return

  const position = getFloatingPanelPosition(
    trigger.getBoundingClientRect(),
    document.documentElement.clientWidth || window.innerWidth,
    window.innerHeight
  )
  Object.assign(accountToolsDropdownPosition, position)
}

const toggleAccountToolsDropdown = () => {
  const nextVisible = !showAccountToolsDropdown.value
  showAutoRefreshDropdown.value = false
  if (nextVisible) updateAccountToolsDropdownPosition()
  showAccountToolsDropdown.value = nextVisible
}

function openTool(kind: AccountTool | 'qualityVisibility') {
  if (showAccountToolsDropdown.value) accountToolsTriggerRef.value?.focus({ preventScroll: true })
  showAccountToolsDropdown.value = false
  showAutoRefreshDropdown.value = false
  if (kind === 'qualityVisibility') visibilityOpen.value = true
  else emit('tool', kind)
}

watch([showAccountToolsDropdown, showAutoRefreshDropdown, visibilityOpen], ([tools, refresh, editing]) => {
  emit('menuChange', tools || refresh || !!editing)
})

watch(showAccountToolsDropdown, (visible, _, onCleanup) => {
  if (!visible) return
  window.addEventListener('scroll', updateAccountToolsDropdownPosition, true)
  window.addEventListener('resize', updateAccountToolsDropdownPosition)
  onCleanup(() => {
    window.removeEventListener('scroll', updateAccountToolsDropdownPosition, true)
    window.removeEventListener('resize', updateAccountToolsDropdownPosition)
  })
})
</script>

<style scoped>
.account-tools-menu-item {
  @apply flex w-full items-center gap-3 rounded-md px-3 py-2 text-sm text-gray-700 transition-colors hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700;
}

.account-tools-menu-icon {
  @apply inline-flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-md;
}
</style>
