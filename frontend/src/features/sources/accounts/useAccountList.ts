import { computed, onMounted, onUnmounted, ref, watch, type Ref } from 'vue'
import { useTimeoutFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { adminAPI } from '@/api/admin'
import { setPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useTableLoader } from '@/composables/useTableLoader'
import { useTableSelection } from '@/composables/useTableSelection'
import { useAccountBalances } from '@/features/sources/balances/useAccountBalances'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { Account, AccountListItem, AdminGroup } from '@/types'
import { buildAccountUsageRefreshKey, buildGrokUsageRefreshKey } from '@/utils/accountUsageRefresh'
import { extractApiErrorMessage } from '@/utils/apiError'
import {
  accountMatchesCurrentFilters, initialAccountParams, saveAccountFilterValues,
  type AccountParams, type AccountSortOrder
} from './accountFilters'
import { useAccountAutoRefresh } from './useAccountAutoRefresh'
import { useAccountColumns } from './useAccountColumns'
import { useAccountRates } from './useAccountRates'
import { useAccountUsage } from './useAccountUsage'
import { useQualityBatch } from './quality/useQualityBatch'

const shouldReplaceAutoRefreshRow = (current: Account, next: Account) => {
  return (
    current.updated_at !== next.updated_at ||
    current.current_concurrency !== next.current_concurrency ||
    current.current_window_cost !== next.current_window_cost ||
    current.active_sessions !== next.active_sessions ||
    current.schedulable !== next.schedulable ||
    current.status !== next.status ||
    current.rate_limit_reset_at !== next.rate_limit_reset_at ||
    current.overload_until !== next.overload_until ||
    current.temp_unschedulable_until !== next.temp_unschedulable_until ||
    buildAccountUsageRefreshKey(current) !== buildAccountUsageRefreshKey(next) ||
    buildGrokUsageRefreshKey(current) !== buildGrokUsageRefreshKey(next)
  )
}

const mergeRuntimeFields = (oldAccount: Account, updatedAccount: Account): Account => ({
  ...updatedAccount,
  current_concurrency: updatedAccount.current_concurrency ?? oldAccount.current_concurrency,
  current_window_cost: updatedAccount.current_window_cost ?? oldAccount.current_window_cost,
  active_sessions: updatedAccount.active_sessions ?? oldAccount.active_sessions
})

export function useAccountList(paused: Readonly<Ref<boolean>>) {
  const { t } = useI18n()
  const appStore = useAppStore()
  const route = useRoute()
  const authStore = useAuthStore()
  const groups = ref<AdminGroup[]>([])
  const table = useTableLoader<AccountListItem, AccountParams>({
    // The balance overview links here with /admin/accounts?search=<name>.
    initialParams: initialAccountParams(route?.query?.search),
    async fetchFn(page, size, params, options) {
      const result = await adminAPI.accounts.list(page, size, { ...params }, options)
      options?.signal?.throwIfAborted()
      return result
    }
  })
  const { items: accounts, params, loading, pagination } = table
  const columns = useAccountColumns(() => accounts.value.some(account => account.platform === 'openai'))
  const viewer = computed(() => authStore.isAdmin ? authStore.user?.id : undefined)
  const pageReady = ref(false)
  const selection = useTableSelection<AccountListItem>({ rows: accounts, getId: account => account.id })
  const balances = useAccountBalances(accounts, () => authStore.user?.id)
  const usage = useAccountUsage(accounts, columns.isColumnVisible)
  const hasPendingListSync = ref(false)
  // Until the new filter returns, the page links still describe the old result.
  let awaitingFilteredPage = false
  const { isPending: filterPending, start: deferFilter, stop: cancelFilter } = useTimeoutFn(
    () => load(), 300, { immediate: false }
  )
  const rates = useAccountRates(table, paused, async () => { await load(false) }, patchAccountInList)

  const accessRevoked = ref(false)
  let listRevision = 0
  let revision = 0
  let disposed = false
  let autoRefreshETag: string | null = null
  const isPaused = () => accessRevoked.value || paused.value || loading.value || filterPending.value
  const refresh = useAccountAutoRefresh(isPaused, refreshAccountsIncrementally)

  // A poll may already be in flight when an edit opens or a different page is requested.
  // Invalidate it even if the dialog has closed by the time the reply arrives.
  function invalidatePoll() {
    revision++
    autoRefreshETag = null
  }
  watch(paused, value => { if (value) revision++ }, { flush: 'sync' })
  onUnmounted(() => {
    disposed = true
    invalidatePoll()
  })

  watch(viewer, id => {
    accessRevoked.value = !id
    cancelFilter()
    invalidatePoll()
    listRevision++
    table.cancel()
    pageReady.value = false
    accounts.value = []
    selection.clear()
    pagination.total = pagination.pages = 0
    if (id) void reload()
  }, { flush: 'sync' })

  const quality = useQualityBatch(
    computed(() => pageReady.value ? accounts.value : []), columns.isColumnVisible, () => viewer.value
  )

  async function load(refreshTodayStats = true) {
    if (disposed || accessRevoked.value) return false
    const request = ++listRevision
    pageReady.value = false
    cancelFilter()
    invalidatePoll()
    rates.resetCache()
    hasPendingListSync.value = false
    params.include_scheduler_score = columns.isColumnVisible('scheduler_score') ? '1' : '0'
    try {
      await table.load()
    } catch (error) {
      if (request !== listRevision || disposed) return false
      if (awaitingFilteredPage) {
        accounts.value = []
        pagination.total = pagination.pages = 0
      } else {
        pageReady.value = true
      }
      // The API client already requested the compliance dialog for this exact response.
      const failure = error as { status?: number, code?: string } | null
      if (failure?.status !== 423 || failure.code !== 'ADMIN_COMPLIANCE_ACK_REQUIRED') {
        appStore.showError(extractApiErrorMessage(error, t('admin.accounts.failedToLoad')))
      }
      return false
    }
    if (disposed || request !== listRevision || loading.value || filterPending.value) return false
    pageReady.value = true
    awaitingFilteredPage = false
    rates.upstreamBillingNow.value = Date.now()
    if (refreshTodayStats) await usage.refreshTodayStatsBatch()
    return !disposed && request === listRevision
  }

  function reload() {
    pagination.page = 1
    return load()
  }

  function applyFilters(immediate: boolean) {
    // Invalidate at input time, before the text debounce can admit an old response.
    listRevision++
    table.cancel()
    pageReady.value = false
    pagination.page = 1
    awaitingFilteredPage = true
    saveAccountFilterValues(params)
    invalidatePoll()
    if (immediate) void load()
    else deferFilter()
  }

  // The shared paging callbacks start a load without returning its promise.
  // Use the same bounds and persistence, but settle every read through load().
  function handlePageChange(page: number) {
    if (awaitingFilteredPage) {
      if (!filterPending.value && !loading.value) void reload()
      return
    }
    pagination.page = Math.max(1, Math.min(page, pagination.pages || 1))
    void load()
  }

  function handlePageSizeChange(size: number) {
    pagination.page_size = size
    setPersistedPageSize(size)
    void reload()
  }

  function handleSort(key: string, order: AccountSortOrder) {
    params.sort_by = key
    params.sort_order = order
    void reload()
  }

  function toggleColumn(key: string) {
    columns.toggle(key)
    if ((key === 'today_stats' || key === 'usage') && columns.isColumnVisible(key)) {
      void usage.refreshTodayStatsBatch()
    }
    if (key === 'scheduler_score') {
      void load().catch(error => console.error('Failed to reload accounts after toggling scheduler score column:', error))
    }
  }

  const syncPaginationAfterLocalRemoval = () => {
    const nextTotal = Math.max(0, pagination.total - 1)
    pagination.total = nextTotal
    pagination.pages = nextTotal > 0 ? Math.ceil(nextTotal / pagination.page_size) : 0

    const maxPage = Math.max(1, pagination.pages || 1)

    if (pagination.page > maxPage) {
      pagination.page = maxPage
    }
    // 行被本地移除后不立刻全量补页，改为提示用户手动同步。
    hasPendingListSync.value = nextTotal > 0
  }

  function patchAccountInList(updatedAccount: Account) {
    const index = accounts.value.findIndex(account => account.id === updatedAccount.id)
    if (index === -1) return
    const mergedAccount = mergeRuntimeFields(accounts.value[index], updatedAccount)
    if (!accountMatchesCurrentFilters(mergedAccount, params)) {
      accounts.value = accounts.value.filter(account => account.id !== mergedAccount.id)
      syncPaginationAfterLocalRemoval()
      selection.removeMany([mergedAccount.id])
      return
    }
    const nextAccounts = [...accounts.value]
    nextAccounts[index] = mergedAccount
    accounts.value = nextAccounts
  }

  function handleAccountUpdated(account: Account) {
    invalidatePoll()
    if (loading.value) {
      void load()
      return
    }
    patchAccountInList(account)
    if (accounts.value.some(row => row.id === account.id)) void quality.reload()
    refresh.enterAutoRefreshSilentWindow()
  }

  function handleAccountError({ id, message }: { id: number; message: string }) {
    const account = accounts.value.find(item => item.id === id)
    if (account) {
      handleAccountUpdated({ ...account, status: 'error', schedulable: false, error_message: message })
    }
  }

  const updateSchedulableInList = (accountIds: number[], schedulable: boolean) => {
    if (accountIds.length === 0) return
    invalidatePoll()
    if (loading.value) {
      void load()
      return
    }
    const idSet = new Set(accountIds)
    accounts.value = accounts.value.map((account) => (idSet.has(account.id) ? { ...account, schedulable } : account))
    quality.refreshAfterScheduling(idSet, schedulable)
  }

  async function refreshAccountsIncrementally() {
    const request = revision
    const result = await adminAPI.accounts.listWithEtag(
      pagination.page, pagination.page_size, { ...params }, { etag: autoRefreshETag }
    )
    if (request !== revision || isPaused()) return
    if (result.etag) autoRefreshETag = result.etag
    if (!result.notModified && result.data) {
      awaitingFilteredPage = false
      pagination.total = result.data.total || 0
      pagination.pages = result.data.pages || 0
      const current = accounts.value
      const byId = new Map(current.map(row => [row.id, row]))
      const routingChanges: number[] = []
      const merged = result.data.items.map(row => {
        const old = byId.get(row.id)
        if (old && row.platform === 'openai' && old.schedulable !== row.schedulable) {
          routingChanges.push(row.id)
        }
        return old && !shouldReplaceAutoRefreshRow(old, row) ? old : row
      })
      quality.invalidateRouting(routingChanges)
      if (merged.length !== current.length || merged.some((row, index) => row !== current[index])) {
        accounts.value = merged
      }
      hasPendingListSync.value = false
      pageReady.value = true
    }
    rates.upstreamBillingNow.value = Date.now()
    void quality.refresh()
    await usage.refreshTodayStatsBatch()
  }

  async function handleManualRefresh() {
    const [loaded] = await Promise.all([load(), rates.loadUpstreamBillingProbeGlobalState()])
    if (!loaded || disposed) return
    usage.usageManualRefreshToken.value++
    void balances.load()
  }

  async function syncPendingListChanges() {
    if (await load()) usage.usageManualRefreshToken.value++
  }

  onMounted(() => {
    void load()
    void rates.loadUpstreamBillingProbeGlobalState()
    void adminAPI.groups.getAll().then(result => { groups.value = result })
      .catch(error => console.error('Failed to load groups:', error))
  })

  return {
    accounts, groups, params, pagination, loading, columns, selection, balances, usage, rates, refresh, quality,
    hasPendingListSync, filterPending, load, reload, applyFilters, handlePageChange, handlePageSizeChange,
    handleSort, toggleColumn, handleManualRefresh, syncPendingListChanges, handleAccountUpdated, handleAccountError,
    updateSchedulableInList
  }
}

export type AccountList = ReturnType<typeof useAccountList>
