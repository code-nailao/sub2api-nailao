<template>
  <AppLayout :style="{ maxWidth: pageMaxWidth }">
    <TablePageLayout>
      <template #filters>
        <AccountListToolbar
          :list="list"
          @change="applyFilters"
          @tool="kind => dialogs.open({ kind })"
          @menu-change="dialogs.toolbarOpen.value = $event"
        />
      </template>
      <template #table>
        <AccountBulkActionsBar
          :selected-ids="selectedIds"
          :probe-eligible="bulk.probeEligible.value"
          :total-results="pagination.total"
          :selecting-all="bulk.selectingAllResults.value"
          :all-results-selected="bulk.allResultsSelected.value"
          @delete="bulk.handleBulkDelete"
          @reset-status="bulk.handleBulkResetStatus"
          @refresh-token="bulk.handleBulkRefreshToken"
          @probe-upstream-billing="bulk.handleBulkProbeUpstreamBilling"
          @probe-plans="bulk.openProbeBatch"
          @edit-selected="bulk.openBulkEditSelected"
          @edit-filtered="bulk.openBulkEditFiltered"
          @clear="bulk.clearSelection"
          @select-page="selection.selectVisible"
          @select-all-results="bulk.handleSelectAllResults"
          @toggle-schedulable="bulk.handleBulkToggleSchedulable"
          @menu-change="dialogs.bulkMenuOpen.value = $event"
        />
        <AccountListTable :list="list" :actions="actions" :dialogs="dialogs" />
      </template>
      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="list.handlePageChange"
          @update:page-size="list.handlePageSizeChange"
        />
      </template>
    </TablePageLayout>
    <p v-if="balances.unavailable.value || balances.refreshFailed.value" role="status" class="mt-3 text-sm text-amber-700 dark:text-amber-300">
      {{ t(balances.unavailable.value ? 'sourcesBalance.loadingFailure' : 'sourcesBalance.pageRefreshFailure') }}
      <button type="button" class="ml-2 underline" @click="balances.load">{{ t('sourcesBalance.loadRetry') }}</button>
    </p>
    <AccountDialogHost
      :list="list"
      :actions="actions"
      :dialogs="dialogs"
      @bulk-updated="bulk.handleBulkUpdated"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import AccountBulkActionsBar from '@/components/admin/account/AccountBulkActionsBar.vue'
import AccountDialogHost from '@/features/sources/accounts/AccountDialogHost.vue'
import AccountListTable from '@/features/sources/accounts/AccountListTable.vue'
import AccountListToolbar from '@/features/sources/accounts/AccountListToolbar.vue'
import { useAccountBulkActions } from '@/features/sources/accounts/useAccountBulkActions'
import { useAccountDialogs } from '@/features/sources/accounts/useAccountDialogs'
import { useAccountList } from '@/features/sources/accounts/useAccountList'
import { useAccountRowActions } from '@/features/sources/accounts/useAccountRowActions'

const { t } = useI18n()
const dialogs = useAccountDialogs()
const list = useAccountList(dialogs.paused)
const actions = useAccountRowActions(list, dialogs)
const bulk = useAccountBulkActions(list, dialogs)
const { pagination, selection, balances } = list
const { selectedIds } = selection

// Measure before BaseDialog locks body scrolling. Custom scrollbars can lose
// their gutter even with scrollbar-gutter: stable. Cap only this page so an
// overlay scrollbar or an already compensated document needs no extra padding.
const pageMaxWidth = ref<string>()
watch(dialogs.active, (dialog, previous) => {
  if (!dialog) {
    pageMaxWidth.value = undefined
  } else if (!previous) {
    const width = document.documentElement.clientWidth
    const gutter = width ? window.innerWidth - width : 0
    if (gutter > 0) pageMaxWidth.value = `calc(100vw - ${gutter}px)`
  }
}, { flush: 'sync' })

function applyFilters(immediate: boolean) {
  dialogs.cancelPending()
  bulk.clearSelection()
  list.applyFilters(immediate)
}

watch(() => [pagination.page, pagination.page_size, list.params.sort_by, list.params.sort_order],
  dialogs.cancelPending, { flush: 'sync' })
</script>
