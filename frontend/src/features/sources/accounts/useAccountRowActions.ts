import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type { Account, AccountListItem } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import { drainAccountUpdates } from './accountUpdateQueue'
import type { AccountDialogs } from './useAccountDialogs'
import type { AccountList } from './useAccountList'

type QuickEditField = 'priority' | 'load_factor'
type QuickEditCell = { prepareForEdit: () => void }

export function useAccountRowActions(list: AccountList, dialogs: AccountDialogs) {
  const { t } = useI18n()
  const appStore = useAppStore()
  const { handleAccountUpdated, updateSchedulableInList, reload } = list
  const { active, openingEditAccount } = dialogs
  const togglingSchedulable = ref<number | null>(null)
  const syncingUpstreamGroup = reactive(new Set<number>())

  const quickEditCells: Record<QuickEditField, Map<number, QuickEditCell>> = {
    priority: new Map(),
    load_factor: new Map()
  }
  const registerQuickEditCell = (field: QuickEditField, id: number, instance: unknown) => {
    const cell = instance as QuickEditCell | null
    if (typeof cell?.prepareForEdit === 'function') quickEditCells[field].set(id, cell)
    else quickEditCells[field].delete(id)
  }
  const editingId = computed(() => active.value?.kind === 'edit' ? active.value.account.id : null)
  const isQuickEditLocked = (id: number) => openingEditAccount.value === id || editingId.value === id

  function handleEdit(row: AccountListItem) {
    if (openingEditAccount.value !== null || active.value?.kind === 'edit') return
    const { id } = row
    return dialogs.openDetail('edit', row, async () => {
      // Flush confirmed clicks before taking the edit form's account snapshot.
      // A failed quick save already shows its error and must not block editing.
      quickEditCells.priority.get(id)?.prepareForEdit()
      quickEditCells.load_factor.get(id)?.prepareForEdit()
      await Promise.allSettled([accountQuickSaves.priority.get(id), accountQuickSaves.load_factor.get(id)])
      // An update queued before this page mounted can still be in flight.
      await drainAccountUpdates(id)
    })
  }

  // Keep writes owned by the page when a virtual row or hidden column unmounts.
  const accountQuickSaves: Record<QuickEditField, Map<number, Promise<Account>>> = {
    priority: reactive(new Map()),
    load_factor: reactive(new Map())
  }
  const persistQuickEdit = (field: QuickEditField, id: number, value: number): Promise<Account> => {
    const saves = accountQuickSaves[field]
    const pending = saves.get(id)
    if (pending) return pending
    const request = adminAPI.accounts.update(id, { [field]: value })
      .then(updated => {
        handleAccountUpdated(updated)
        return updated
      })
      .catch((error: unknown) => {
        const fallback = field === 'priority' ? 'admin.accounts.priorityQuick.failed' : 'admin.accounts.loadFactorQuick.failed'
        appStore.showError(extractApiErrorMessage(error, t(fallback)))
        throw error
      })
      .finally(() => { saves.delete(id) })
    saves.set(id, request)
    return request
  }
  const persistPriority = (id: number, value: number) => persistQuickEdit('priority', id, value)
  const persistLoadFactor = (id: number, value: number | null) => persistQuickEdit('load_factor', id, value ?? 0)

  const syncUpstreamGroup = async (account: AccountListItem) => {
    if (syncingUpstreamGroup.has(account.id)) return
    syncingUpstreamGroup.add(account.id)
    try {
      const fields = await adminAPI.accounts.previewUpstreamGroup({ account_id: account.id })
      if (!fields.name && !fields.notes) {
        appStore.showInfo(t('admin.accounts.upstreamBilling.groupUnavailable'))
        return
      }
      if (fields.name === account.name) delete fields.name
      if (fields.notes === account.notes) delete fields.notes
      if (fields.name || fields.notes) {
        handleAccountUpdated(await adminAPI.accounts.update(account.id, fields))
      }
      appStore.showSuccess(t('admin.accounts.upstreamBilling.groupSynced'))
    } catch (error) {
      appStore.showError(extractApiErrorMessage(error, t('admin.accounts.upstreamBilling.groupFailed')))
    } finally {
      syncingUpstreamGroup.delete(account.id)
    }
  }

  const duplicatingAccountIDs = new Set<number>()
  const handleDuplicateAccount = async (a: Account) => {
    if (duplicatingAccountIDs.has(a.id)) return
    duplicatingAccountIDs.add(a.id)
    try {
      const duplicate = await adminAPI.accounts.duplicate(a.id)
      appStore.showSuccess(t('admin.accounts.duplicateSuccess', { name: duplicate.name }))
      reload()
    } catch (error: any) {
      console.error('Failed to duplicate account:', error)
      appStore.showError(error?.message || t('admin.accounts.duplicateFailed'))
    } finally {
      duplicatingAccountIDs.delete(a.id)
    }
  }
  const lastManualRefreshAt = new Map<number, number>()
  const MANUAL_REFRESH_WARN_INTERVAL_MS = 60_000

  const handleRefresh = async (a: Account) => {
    // 只提醒不阻拦：短时间内反复手动刷新可能与后台自动刷新竞争同一份轮换令牌
    const lastAt = lastManualRefreshAt.get(a.id) ?? 0
    if (Date.now() - lastAt < MANUAL_REFRESH_WARN_INTERVAL_MS) {
      appStore.showWarning(t('admin.accounts.refreshTokenFrequentWarning'))
    }
    lastManualRefreshAt.set(a.id, Date.now())
    try {
      const result = await adminAPI.accounts.refreshCredentials(a.id)
      handleAccountUpdated(result.account)
      if (result.warning) appStore.showWarning(result.message)
    } catch (error) {
      console.error('Failed to refresh credentials:', error)
    }
  }
  const handleRecoverState = async (a: Account) => {
    try {
      const updated = await adminAPI.accounts.recoverState(a.id)
      handleAccountUpdated(updated)
      appStore.showSuccess(t('admin.accounts.recoverStateSuccess'))
    } catch (error: any) {
      console.error('Failed to recover account state:', error)
      appStore.showError(error?.message || t('admin.accounts.recoverStateFailed'))
    }
  }
  const handleResetQuota = async (a: Account) => {
    try {
      const updated = await adminAPI.accounts.resetAccountQuota(a.id)
      handleAccountUpdated(updated)
      appStore.showSuccess(t('common.success'))
    } catch (error) {
      console.error('Failed to reset quota:', error)
    }
  }

  const privacyResultMessageKey = (account: Account): { type: 'success' | 'error'; key: string } => {
    const mode = typeof account.extra?.privacy_mode === 'string' ? account.extra.privacy_mode : ''
    if (account.platform === 'openai') {
      switch (mode) {
        case 'training_off':
          return { type: 'success', key: 'admin.accounts.privacyTrainingOff' }
        case 'training_set_cf_blocked':
          return { type: 'error', key: 'admin.accounts.privacyCfBlocked' }
        default:
          return { type: 'error', key: 'admin.accounts.privacyFailed' }
      }
    }
    if (account.platform === 'antigravity') {
      if (mode === 'privacy_set') {
        return { type: 'success', key: 'admin.accounts.privacyAntigravitySet' }
      }
      return { type: 'error', key: 'admin.accounts.privacyAntigravityFailed' }
    }
    return { type: 'error', key: 'admin.accounts.privacyFailed' }
  }

  const handleSetPrivacy = async (a: Account) => {
    try {
      const updated = await adminAPI.accounts.setPrivacy(a.id)
      handleAccountUpdated(updated)
      const result = privacyResultMessageKey(updated)
      if (result.type === 'success') {
        appStore.showSuccess(t(result.key))
      } else {
        appStore.showError(t(result.key))
      }
    } catch (error: any) {
      console.error('Failed to set privacy:', error)
      appStore.showError(error?.response?.data?.message || t('admin.accounts.privacyFailed'))
    }
  }
  const onRevertFallback = async (a: Account) => {
    try {
      await adminAPI.accounts.revertProxyFallback(a.id)
      appStore.showSuccess(t('admin.accounts.revertProxySuccess'))
      reload()
    } catch (error: any) {
      console.error('Failed to revert proxy fallback:', error)
      appStore.showError(error?.response?.data?.message || t('admin.accounts.revertProxyFailed'))
    }
  }

  const handleToggleSchedulable = async (a: Account) => {
    const nextSchedulable = !a.schedulable
    togglingSchedulable.value = a.id
    try {
      const updated = await adminAPI.accounts.setSchedulable(a.id, nextSchedulable)
      updateSchedulableInList([a.id], updated?.schedulable ?? nextSchedulable)
      list.refresh.enterAutoRefreshSilentWindow()
    } catch (error) {
      console.error('Failed to toggle schedulable:', error)
      appStore.showError(t('admin.accounts.failedToToggleSchedulable'))
    } finally {
      togglingSchedulable.value = null
    }
  }

  return {
    togglingSchedulable, handleToggleSchedulable, syncingUpstreamGroup, syncUpstreamGroup, onRevertFallback,
    handleEdit, registerQuickEditCell, isQuickEditLocked, accountQuickSaves, persistPriority, persistLoadFactor,
    handleDuplicateAccount, handleRefresh, handleRecoverState, handleResetQuota, handleSetPrivacy
  }
}

export type AccountRowActions = ReturnType<typeof useAccountRowActions>
