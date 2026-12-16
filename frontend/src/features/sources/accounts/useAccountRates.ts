import { onUnmounted, reactive, ref, type Ref } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { useTableLoader } from '@/composables/useTableLoader'
import { useAppStore } from '@/stores/app'
import type { Account, AccountListItem, UpstreamBillingProbeSnapshot } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import { accountQuery, type AccountParams } from './accountFilters'

type AccountTable = ReturnType<typeof useTableLoader<AccountListItem, AccountParams>>

const sameAccountIDOrder = (left: number[], right: number[]) =>
  left.length === right.length && left.every((id, index) => id === right[index])

export function useAccountRates(
  { items: accounts, params, loading, pagination }: AccountTable,
  paused: Readonly<Ref<boolean>>,
  reloadPage: () => Promise<void>,
  patchAccountInList: (account: Account) => void
) {
  const appStore = useAppStore()
  const { t } = useI18n()
  const probingUpstreamBilling = reactive(new Set<number>())
  const upstreamBillingProbeGloballyEnabled = ref<boolean | undefined>(undefined)
  const upstreamBillingNow = ref(Date.now())
  const upstreamBillingRateETag = ref<string | null>(null)
  const upstreamBillingRateRefreshing = ref(false)
  let upstreamBillingRateAbortController: AbortController | null = null
  useIntervalFn(() => { upstreamBillingNow.value = Date.now() }, 60_000)

  function resetCache() {
    upstreamBillingRateETag.value = null
    upstreamBillingRateAbortController?.abort()
  }
  onUnmounted(resetCache)

  const loadUpstreamBillingProbeGlobalState = async () => {
    try {
      const settings = await adminAPI.accounts.getUpstreamBillingProbeSettings()
      upstreamBillingProbeGloballyEnabled.value = settings.enabled
    } catch (error) {
      console.error('Failed to load upstream billing probe settings:', error)
    }
  }

  const upstreamBillingRateContextKey = () => JSON.stringify({
    page: pagination.page,
    pageSize: pagination.page_size,
    filters: accountQuery(params)
  })

  const applyUpstreamBillingRateSnapshots = async (
    result: NonNullable<Awaited<ReturnType<typeof adminAPI.accounts.getUpstreamBillingRatesWithEtag>>['data']>
  ) => {
    const nextIDs = result.items.map(item => item.account_id)
    const currentIDs = accounts.value.map(account => account.id)

    // The compact response cannot fill a row that crossed a page boundary.
    // Only that case needs the expensive, full account-list request.
    if (result.total !== pagination.total || !sameAccountIDOrder(nextIDs, currentIDs)) {
      try {
        await reloadPage()
      } catch (error) {
        console.error('Failed to reconcile upstream billing sort:', error)
      }
      return
    }

    const itemsByID = new Map(result.items.map(item => [item.account_id, item]))
    let changed = false
    const nextAccounts = accounts.value.map(account => {
      const item = itemsByID.get(account.id)
      if (!item) return account
      const nextSnapshot = item.snapshot ?? null
      const previousSnapshot = account.extra?.upstream_billing_probe ?? null
      if (JSON.stringify(previousSnapshot) === JSON.stringify(nextSnapshot)) return account

      const nextExtra = { ...(account.extra ?? {}) }
      if (nextSnapshot) nextExtra.upstream_billing_probe = nextSnapshot
      else delete nextExtra.upstream_billing_probe
      const nextAccount = {
        ...account,
        ...(typeof nextSnapshot?.synced_rate_multiplier === 'number'
          ? { rate_multiplier: nextSnapshot.synced_rate_multiplier }
          : {}),
        extra: nextExtra
      }
      changed = true
      return nextAccount
    })

    if (changed) {
      accounts.value = nextAccounts
      upstreamBillingNow.value = Date.now()
    }
  }

  const refreshUpstreamBillingRates = async (force = false) => {
    if (upstreamBillingRateRefreshing.value || loading.value || accounts.value.length === 0) return
    if (!force && (probingUpstreamBilling.size > 0 || paused.value || document.hidden)) return
    const controller = new AbortController()
    upstreamBillingRateAbortController = controller
    upstreamBillingRateRefreshing.value = true
    try {
      const requestContextKey = upstreamBillingRateContextKey()
      const result = await adminAPI.accounts.getUpstreamBillingRatesWithEtag(
        pagination.page,
        pagination.page_size,
        accountQuery(params),
        { etag: force ? null : upstreamBillingRateETag.value, signal: controller.signal }
      )
      if (controller.signal.aborted || loading.value || paused.value || requestContextKey !== upstreamBillingRateContextKey()) return
      if (result.etag) upstreamBillingRateETag.value = result.etag
      if (!result.notModified && result.data) await applyUpstreamBillingRateSnapshots(result.data)
    } catch (error) {
      const refreshError = error as { name?: string; code?: string }
      if (refreshError.name !== 'AbortError' && refreshError.name !== 'CanceledError' && refreshError.code !== 'ERR_CANCELED') {
        console.error('Failed to refresh upstream billing rates:', error)
      }
    } finally {
      if (upstreamBillingRateAbortController === controller) upstreamBillingRateAbortController = null
      upstreamBillingRateRefreshing.value = false
    }
  }

  useIntervalFn(() => { void refreshUpstreamBillingRates() }, 5 * 60_000, { immediate: false })

  const patchUpstreamBillingSnapshot = (accountID: number, snapshot: UpstreamBillingProbeSnapshot) => {
    const account = accounts.value.find(item => item.id === accountID)
    if (!account) return
    upstreamBillingNow.value = Date.now()
    patchAccountInList({
      ...account,
      ...(typeof snapshot.synced_rate_multiplier === 'number'
        ? { rate_multiplier: snapshot.synced_rate_multiplier }
        : {}),
      extra: { ...account.extra, upstream_billing_probe: snapshot }
    })
  }

  const handleProbeUpstreamBilling = async (account: Account) => {
    if (probingUpstreamBilling.has(account.id)) return
    probingUpstreamBilling.add(account.id)
    try {
      const result = await adminAPI.accounts.probeUpstreamBilling(account.id)
      if (result.snapshot) {
        patchUpstreamBillingSnapshot(account.id, result.snapshot)
        await refreshUpstreamBillingRates(true)
      }
    } catch (error) {
      console.error('Failed to probe upstream billing:', error)
      appStore.showError(extractApiErrorMessage(error, t('admin.accounts.upstreamBilling.probeFailed')))
    } finally {
      probingUpstreamBilling.delete(account.id)
    }
  }

  const handleBulkProbeUpstreamBilling = async (accountIDs: number[]) => {
    if (accountIDs.length === 0) {
      appStore.showError(t('admin.accounts.upstreamBilling.noEligibleAccounts'))
      return
    }
    if (accountIDs.length > 20) {
      appStore.showError(t('admin.accounts.upstreamBilling.batchLimit'))
      return
    }
    accountIDs.forEach(id => probingUpstreamBilling.add(id))
    try {
      const results = await adminAPI.accounts.probeUpstreamBillingBatch(accountIDs)
      let patched = false
      results.forEach(result => {
        if (result.snapshot) {
          patchUpstreamBillingSnapshot(result.account_id, result.snapshot)
          patched = true
        }
      })
      if (patched) await refreshUpstreamBillingRates(true)
      const failed = results.filter(result => result.error).length
      if (failed > 0) {
        appStore.showError(t('admin.accounts.upstreamBilling.batchPartial', { success: results.length - failed, failed }))
      } else {
        appStore.showSuccess(t('admin.accounts.upstreamBilling.batchCompleted', { count: results.length }))
      }
    } catch (error) {
      console.error('Failed to probe upstream billing in batch:', error)
      appStore.showError(extractApiErrorMessage(error, t('admin.accounts.upstreamBilling.probeFailed')))
    } finally {
      accountIDs.forEach(id => probingUpstreamBilling.delete(id))
    }
  }

  return {
    upstreamBillingProbeGloballyEnabled, upstreamBillingNow, probingUpstreamBilling,
    handleProbeUpstreamBilling, handleBulkProbeUpstreamBilling, loadUpstreamBillingProbeGlobalState, resetCache
  }
}
