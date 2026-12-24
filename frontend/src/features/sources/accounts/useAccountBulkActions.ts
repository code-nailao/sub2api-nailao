import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { BatchOperationResult } from '@/api/admin/accounts'
import { useAppStore } from '@/stores/app'
import type { AccountListItem, AccountPlatform, AccountType } from '@/types'
import { fetchAllAccountIds } from '@/utils/accountSelection'
import { accountQuery } from './accountFilters'
import type { AccountDialogs } from './useAccountDialogs'
import type { AccountList } from './useAccountList'

type AccountKind = Pick<AccountListItem, 'platform' | 'type'>
export type AccountBulkEditTarget = {
  selectedPlatforms: AccountPlatform[]
  selectedTypes: AccountType[]
} & (
  | { mode: 'selected', accountIds: number[] }
  | { mode: 'filtered', filters: ReturnType<typeof accountQuery>, previewCount: number }
)

const collectSelectionMetadata = (rows: AccountKind[]) => {
  const selectedPlatforms = Array.from(new Set(rows.map(account => account.platform)))
  const selectedTypes = Array.from(new Set(rows.map(account => account.type)))
  return { selectedPlatforms, selectedTypes }
}

type BatchResult = Partial<BatchOperationResult> & {
  results?: Array<{ account_id: number, success: boolean }>
}

// Some responses only identify failures. Their complement is reliable only
// when the counts and all failure IDs account for the entire submitted batch.
function resolveBatchResult(accountIds: number[], result: BatchResult) {
  const succeeded = new Set(result.success_ids)
  const failed = new Set(result.failed_ids)
  for (const item of result.errors ?? []) failed.add(item.account_id)
  for (const item of result.results ?? []) {
    if (item.success === true) succeeded.add(item.account_id)
    if (item.success === false) failed.add(item.account_id)
  }

  const failedCount = result.failed ?? failed.size
  const remaining = accountIds.filter(id => !failed.has(id))
  const failuresAccountedFor = (result.total === undefined || result.total === accountIds.length) &&
    failedCount === failed.size && remaining.length + failedCount === accountIds.length
  const successIds = succeeded.size === 0 && failuresAccountedFor && result.success === remaining.length
    ? remaining
    : remaining.filter(id => succeeded.has(id))
  return { successIds, successCount: result.success ?? successIds.length, failedCount }
}

export function useAccountBulkActions(list: AccountList, dialogs: AccountDialogs) {
  const { t } = useI18n()
  const appStore = useAppStore()
  const { accounts, selection, pagination, params, updateSchedulableInList, load, reload } = list
  const { selectedSet, setSelectedIds } = selection
  const selectingAllResults = ref(false)
  const selectedAllResultIDs = shallowRef<Set<number> | null>(null)
  let selectionRequest = 0

  const allResultsSelected = computed(() => {
    const snapshot = selectedAllResultIDs.value
    if (!snapshot?.size || snapshot.size !== selectedSet.value.size) return false
    if (snapshot === selectedSet.value) return true
    for (const id of snapshot) if (!selectedSet.value.has(id)) return false
    return true
  })

  function cancelSelectAll() {
    selectionRequest++
    selectingAllResults.value = false
  }
  onScopeDispose(cancelSelectAll)

  // Keep only platform/type for selected rows across pages. The full account
  // and the table's current page must never determine a cross-page edit.
  let kinds = new Map<number, AccountKind>()
  const probeEligible = ref(false)
  watch([selectedSet, accounts], ([selected, rows], [previous]) => {
    if (selected !== previous) cancelSelectAll()
    if (!selected.size) {
      kinds.clear()
      selectedAllResultIDs.value = null
    } else {
      for (const { id, platform, type } of rows) {
        if (selected.has(id)) kinds.set(id, { platform, type })
        else kinds.delete(id)
      }
    }
    // Check the complete selection, including off-page rows. Missing
    // metadata must never turn a mixed selection into an OpenAI-only one.
    probeEligible.value = selected.size > 0
    for (const id of selected) {
      if (kinds.get(id)?.platform !== 'openai') {
        probeEligible.value = false
        break
      }
    }
  }, { flush: 'sync' })

  function openProbeBatch() {
    if (probeEligible.value && !selectingAllResults.value) {
      dialogs.open({ kind: 'probeBatch', ids: [...selectedSet.value] })
    }
  }

  function clearSelection() {
    cancelSelectAll()
    selectedAllResultIDs.value = null
    selection.clear()
  }

  async function handleSelectAllResults() {
    if (selectingAllResults.value || !pagination.total) return
    const request = ++selectionRequest
    const nextKinds = new Map<number, AccountKind>()
    selectingAllResults.value = true
    try {
      const ids = await fetchAllAccountIds(async (page, size, filters) => {
        const result = await adminAPI.accounts.list(page, size, filters)
        for (const { id, platform, type } of result.items) nextKinds.set(id, { platform, type })
        return result
      }, accountQuery(params))
      if (request !== selectionRequest) return
      kinds = nextKinds
      setSelectedIds(ids)
      selectedAllResultIDs.value = selectedSet.value
    } catch (error) {
      if (request !== selectionRequest) return
      console.error('Failed to select all account results:', error)
      appStore.showError(t('admin.accounts.bulkActions.selectAllFailed'))
    } finally {
      if (request === selectionRequest) selectingAllResults.value = false
    }
  }

  function openBulkEditSelected() {
    const accountIds = [...selectedSet.value]
    if (!accountIds.length) return
    cancelSelectAll()
    const rows = accountIds.map(id => kinds.get(id)).filter((row): row is AccountKind => !!row)
    dialogs.open({ kind: 'bulk', target: { mode: 'selected', accountIds, ...collectSelectionMetadata(rows) } })
  }

  function openBulkEditFiltered() {
    const filters = accountQuery(params)
    return dialogs.openFiltered(async () => {
      const preview = await adminAPI.accounts.list(1, 100, filters)
      return {
        mode: 'filtered', filters, previewCount: preview.total, ...collectSelectionMetadata(preview.items)
      }
    })
  }

  function handleBulkUpdated() {
    dialogs.close('bulk')
    clearSelection()
    void reload()
  }

  function handleBulkProbeUpstreamBilling() {
    return list.rates.handleBulkProbeUpstreamBilling([...selectedSet.value])
  }

  // Apply only the confirmed successes to the live selection, before any
  // follow-up read. Never restore failed rows that the user has deselected.
  function finishBatch(accountIds: number[], result: BatchOperationResult, successKey: string) {
    const { successIds, successCount, failedCount } = resolveBatchResult(accountIds, result)
    selection.removeMany(successIds)
    if (failedCount > 0) {
      appStore.showError(t('admin.accounts.bulkActions.partialSuccess', { success: successCount, failed: failedCount }))
    } else if (successIds.length === accountIds.length) {
      appStore.showSuccess(t(successKey, { count: successCount }))
    } else {
      appStore.showError(t('common.error'))
    }
  }

  const handleBulkDelete = async () => {
    const accountIds = [...selectedSet.value]
    if (!confirm(t('admin.accounts.bulkActions.confirmDelete', { count: accountIds.length }))) return
    try {
      const result = await adminAPI.accounts.batchDelete(accountIds)
      finishBatch(accountIds, result, 'admin.accounts.bulkActions.deleteSuccess')
      await reload()
    } catch (error) {
      console.error('Failed to bulk delete accounts:', error)
      appStore.showError(String(error))
    }
  }

  const handleBulkResetStatus = async () => {
    if (!confirm(t('common.confirm'))) return
    const accountIds = [...selectedSet.value]
    try {
      const result = await adminAPI.accounts.batchClearError(accountIds)
      finishBatch(accountIds, result, 'admin.accounts.bulkActions.resetStatusSuccess')
      void reload()
    } catch (error) {
      console.error('Failed to bulk reset status:', error)
      appStore.showError(String(error))
    }
  }

  const handleBulkRefreshToken = async () => {
    if (!confirm(t('common.confirm'))) return
    const accountIds = [...selectedSet.value]
    try {
      const result = await adminAPI.accounts.batchRefresh(accountIds)
      finishBatch(accountIds, result, 'admin.accounts.bulkActions.refreshTokenSuccess')
      void reload()
    } catch (error) {
      console.error('Failed to bulk refresh token:', error)
      appStore.showError(String(error))
    }
  }

  const handleBulkToggleSchedulable = async (schedulable: boolean) => {
    const accountIds = [...selectedSet.value]
    try {
      const result = await adminAPI.accounts.bulkUpdate(accountIds, { schedulable })
      const { successIds, successCount, failedCount } = resolveBatchResult(accountIds, result)
      updateSchedulableInList(successIds, schedulable)
      selection.removeMany(successIds)
      if (failedCount > 0) {
        appStore.showError(t('admin.accounts.bulkSchedulablePartial', { success: successCount, failed: failedCount }))
      } else if (successIds.length === accountIds.length) {
        const message = schedulable
          ? t('admin.accounts.bulkSchedulableEnabled', { count: successCount })
          : t('admin.accounts.bulkSchedulableDisabled', { count: successCount })
        appStore.showSuccess(message)
      } else {
        appStore.showError(t('admin.accounts.bulkSchedulableResultUnknown'))
        void load()
      }
    } catch (error) {
      console.error('Failed to bulk toggle schedulable:', error)
      appStore.showError(t('common.error'))
    }
  }

  return {
    selectingAllResults, allResultsSelected, probeEligible, openProbeBatch, clearSelection, handleSelectAllResults,
    openBulkEditSelected, openBulkEditFiltered, handleBulkUpdated, handleBulkDelete, handleBulkResetStatus,
    handleBulkRefreshToken, handleBulkProbeUpstreamBilling, handleBulkToggleSchedulable
  }
}
