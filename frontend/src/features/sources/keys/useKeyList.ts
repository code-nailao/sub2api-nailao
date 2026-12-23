import { computed, onMounted, onScopeDispose, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { authAPI, keysAPI, usageAPI, userGroupsAPI } from '@/api'
import type { BatchApiKeyUsageStats } from '@/api/usage'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useAppStore } from '@/stores/app'
import type { ApiKey, Group, PublicSettings } from '@/types'

export interface KeyFilters {
  search: string
  groupId: string | number
  status: string
}

function isCancelled(error: unknown) {
  if (!error || typeof error !== 'object') return false
  return ('name' in error && error.name === 'AbortError') ||
    ('code' in error && error.code === 'ERR_CANCELED')
}

export function useKeyList() {
  const { t } = useI18n()
  const appStore = useAppStore()
  const apiKeys = ref<ApiKey[]>([])
  const groups = ref<Group[]>([])
  const userGroupRates = ref<Record<number, number>>({})
  // Render the injected endpoints with the toolbar. A fresh read can still
  // update them without collapsing the table while the request is pending.
  const publicSettings = ref<PublicSettings | null>(appStore.cachedPublicSettings ?? null)
  const loading = ref(false)
  const usageStats = ref<Record<string, BatchApiKeyUsageStats>>({})
  const usageLoading = ref(false)
  const pagination = reactive({ page: 1, pageSize: getPersistedPageSize(), total: 0 })
  const sort = { sort_by: 'created_at', sort_order: 'desc' as 'asc' | 'desc' }
  const filters = ref<KeyFilters>({ search: '', groupId: '', status: '' })
  const selectedIds = ref<number[]>([])
  const selectedApiKeys = computed(() => apiKeys.value.filter(key => selectedIds.value.includes(key.id)))
  let controller: AbortController | undefined
  let groupRequest = 0
  let disposed = false

  function select(ids: Array<string | number>) {
    const visible = new Set(apiKeys.value.map(key => key.id))
    selectedIds.value = [...new Set(ids.map(Number))].filter(id => visible.has(id))
  }

  async function loadUsage(ids: number[], signal: AbortSignal) {
    try {
      const { stats } = await usageAPI.getDashboardApiKeysUsage(ids, { signal })
      if (!signal.aborted) usageStats.value = stats
    } catch (error) {
      if (!signal.aborted && !isCancelled(error)) console.error('Failed to load usage stats:', error)
    } finally {
      if (!signal.aborted) usageLoading.value = false
    }
  }

  async function loadApiKeys() {
    if (disposed) return
    controller?.abort()
    controller = new AbortController()
    const { signal } = controller
    loading.value = true
    usageLoading.value = false
    try {
      const { search, groupId, status } = filters.value
      const result = await keysAPI.list(pagination.page, pagination.pageSize, {
        ...sort,
        ...(search && { search }),
        ...(status && { status }),
        ...(groupId !== '' && { group_id: groupId })
      }, { signal })
      if (signal.aborted) return
      apiKeys.value = result.items
      pagination.total = result.total
      select(selectedIds.value)

      // Usage aggregation can outlive the list request. Only this page may publish its results.
      usageStats.value = {}
      usageLoading.value = result.items.length > 0
      if (usageLoading.value) void loadUsage(result.items.map(key => key.id), signal)
    } catch (error) {
      if (!signal.aborted && !isCancelled(error)) appStore.showError(t('keys.failedToLoad'))
    } finally {
      if (!signal.aborted) loading.value = false
    }
  }

  async function loadGroups() {
    const request = ++groupRequest
    // Refresh overrides alongside the available groups, not just on mount.
    // Neither request should block the other or overwrite a newer refresh.
    void userGroupsAPI.getUserGroupRates()
      .then(rates => {
        if (!disposed && request === groupRequest) userGroupRates.value = rates
      })
      .catch(error => {
        if (!disposed && request === groupRequest) console.error('Failed to load user group rates:', error)
      })
    try {
      const available = await userGroupsAPI.getAvailable()
      if (!disposed && request === groupRequest) groups.value = available
    } catch (error) {
      if (!disposed && request === groupRequest) console.error('Failed to load groups:', error)
    }
  }

  function refresh() {
    void loadApiKeys()
    void loadGroups()
  }

  function changePage(page: number) {
    selectedIds.value = []
    pagination.page = page
    void loadApiKeys()
  }

  function changePageSize(pageSize: number) {
    pagination.pageSize = pageSize
    changePage(1)
  }

  function changeSort(key: string, order: 'asc' | 'desc') {
    sort.sort_by = key
    sort.sort_order = order
    changePage(1)
  }

  function bulkUpdated(succeededIds: number[]) {
    const succeeded = new Set(succeededIds)
    selectedIds.value = selectedIds.value.filter(id => !succeeded.has(id))
    void loadApiKeys()
  }

  onMounted(() => {
    refresh()
    authAPI.getPublicSettings()
      .then(settings => { if (!disposed) publicSettings.value = settings })
      .catch(error => console.error('Failed to load public settings:', error))
  })

  onScopeDispose(() => {
    disposed = true
    controller?.abort()
  })

  return {
    apiKeys, groups, userGroupRates, publicSettings, loading, usageStats, usageLoading,
    filters, pagination, selectedIds, selectedApiKeys, select, refresh, loadApiKeys,
    changePage, changePageSize, changeSort, bulkUpdated
  }
}
