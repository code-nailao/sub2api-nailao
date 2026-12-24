import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type { Account, AccountListItem } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AccountBulkEditTarget } from './useAccountBulkActions'

export type AccountTool = 'create' | 'sync' | 'import' | 'export' | 'rules' | 'tls' | 'probeBanks' | 'probeSettings'
type DetailKind = 'edit' | 'test' | 'stats'
type AccountDialog =
  | { kind: AccountTool }
  | { kind: DetailKind | 'schedule' | 'reauth' | 'delete' | 'shadow' | 'temp' | 'balance', account: Account }
  | { kind: 'probeBatch', ids: number[] }
  | { kind: 'probe', account: Pick<Account, 'id' | 'name' | 'platform' | 'group_ids' | 'type' | 'schedulable'>, schedule?: boolean }
  | { kind: 'bulk', target: AccountBulkEditTarget }

type PendingDialog = { kind: DetailKind, id: number } | { kind: 'filtered', id?: never }

export function useAccountDialogs() {
  const { t } = useI18n()
  const appStore = useAppStore()
  const active = shallowRef<AccountDialog | null>(null)
  const pending = shallowRef<PendingDialog | null>(null)
  const menu = shallowRef<{ id: number, anchorRect: DOMRect } | null>(null)
  const toolbarOpen = ref(false)
  const bulkMenuOpen = ref(false)
  const paused = computed(() => !!(active.value || pending.value || menu.value || toolbarOpen.value || bulkMenuOpen.value))
  const openingEditAccount = computed(() => pending.value?.kind === 'edit' ? pending.value.id : null)

  function cancelPending() {
    pending.value = null
  }
  onScopeDispose(cancelPending)

  function openMenu(account: AccountListItem, event: MouseEvent) {
    cancelPending()
    const trigger = event.currentTarget as HTMLElement
    menu.value = { id: account.id, anchorRect: trigger.getBoundingClientRect() }
  }

  function open(dialog: AccountDialog) {
    cancelPending()
    menu.value = null
    active.value = dialog
  }

  function close(kind: AccountDialog['kind']) {
    if (active.value?.kind === kind) active.value = null
  }

  // Only the latest intent may present a dialog. Keep compact list refreshes
  // separate from the full account snapshot driving the edit form.
  async function openAfter(request: PendingDialog, load: () => Promise<AccountDialog>, prepare?: () => Promise<void>) {
    if (pending.value?.kind === request.kind && pending.value.id === request.id) return
    pending.value = request
    try {
      if (prepare) await prepare()
      if (pending.value !== request) return
      const dialog = await load()
      if (pending.value === request) open(dialog)
    } catch (error) {
      if (pending.value === request) appStore.showError(extractApiErrorMessage(error, t('common.error')))
    } finally {
      if (pending.value === request) cancelPending()
    }
  }

  function openDetail(kind: DetailKind, { id }: AccountListItem, prepare?: () => Promise<void>) {
    return openAfter({ kind, id }, async () => ({
      kind, account: await adminAPI.accounts.getById(id)
    }), prepare)
  }

  function openFiltered(load: () => Promise<AccountBulkEditTarget>) {
    return openAfter({ kind: 'filtered' }, async () => ({ kind: 'bulk', target: await load() }))
  }

  return {
    active, menu, toolbarOpen, bulkMenuOpen, paused, openingEditAccount,
    open, close, openMenu, openDetail, openFiltered, cancelPending
  }
}

export type AccountDialogs = ReturnType<typeof useAccountDialogs>
