import { onMounted, onUnmounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { AdminGroup, GroupPlatform } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import { useGroupColumns } from './useGroupColumns'

export type GroupUsage = Awaited<ReturnType<typeof adminAPI.groups.getUsageSummary>>[number]
export type GroupCapacity = Awaited<ReturnType<typeof adminAPI.groups.getCapacitySummary>>[number]

export function useGroupList() {
  const { t } = useI18n()
  const authStore = useAuthStore()
  const appStore = useAppStore()
  const {
    columns, toggleableColumns, isColumnVisible, toggleColumn: changeVisibility,
    hasVisibleUsageSummaryConsumer, hasVisibleCapacityColumn
  } = useGroupColumns()
  const groups = ref<AdminGroup[]>([])
  const loading = ref(false)
  const usageLoading = ref(false)
  const usageMap = ref(new Map<number, GroupUsage>())
  const capacityMap = ref(new Map<number, GroupCapacity>())
  const duplicatingGroupIds = reactive(new Set<number>())
  const searchQuery = ref('')
  const filters = reactive({
    platform: '',
    status: '',
    is_exclusive: '',
  })
  const pagination = reactive({
    page: 1,
    page_size: getPersistedPageSize(),
    total: 0,
    pages: 0,
  })
  const sortState = reactive({
    sort_by: 'sort_order',
    sort_order: 'asc' as 'asc' | 'desc',
  })

  let abortController: AbortController | undefined
  let disposed = false

  // The summaries are independent requests. A slower refresh must not replace newer data.
  let usageVersion = 0
  let capacityVersion = 0
  async function loadUsageSummary() {
    if (!hasVisibleUsageSummaryConsumer.value) return
    const version = ++usageVersion
    usageLoading.value = true
    try {
      const data = await adminAPI.groups.getUsageSummary()
      if (version === usageVersion) usageMap.value = new Map(data.map(item => [item.group_id, item]))
    } catch (error) {
      console.error('Error loading group usage summary:', error)
    } finally {
      if (version === usageVersion) usageLoading.value = false
    }
  }

  async function loadCapacitySummary() {
    if (!hasVisibleCapacityColumn.value) return
    const version = ++capacityVersion
    try {
      const data = await adminAPI.groups.getCapacitySummary()
      if (version === capacityVersion) capacityMap.value = new Map(data.map(item => [item.group_id, item]))
    } catch (error) {
      console.error('Error loading group capacity summary:', error)
    }
  }

  function toggleColumn(key: string) {
    if (!changeVisibility(key)) return
    if (key === 'usage' || key === 'billing_type') void loadUsageSummary()
    if (key === 'capacity') void loadCapacitySummary()
  }

  const loadGroups = async () => {
    if (disposed) return
    abortController?.abort()
    const currentController = new AbortController()
    abortController = currentController
    const { signal } = currentController
    loading.value = true
    try {
      const response = await adminAPI.groups.list(
        pagination.page,
        pagination.page_size,
        {
          platform: (filters.platform as GroupPlatform) || undefined,
          // The list endpoint also accepts the empty string used by the all-status filter.
          status: filters.status as AdminGroup['status'],
          is_exclusive: !authStore.isSimpleMode && filters.is_exclusive
            ? filters.is_exclusive === 'true'
            : undefined,
          search: searchQuery.value.trim() || undefined,
          sort_by: sortState.sort_by,
          sort_order: sortState.sort_order,
        },
        { signal },
      )
      if (signal.aborted) return
      groups.value = response.items
      pagination.total = response.total
      pagination.pages = response.pages
      void loadUsageSummary()
      void loadCapacitySummary()
    } catch (error) {
      const failure = error as { name?: string; code?: string }
      if (signal.aborted || failure?.name === 'AbortError' || failure?.code === 'ERR_CANCELED') return
      appStore.showError(t('admin.groups.failedToLoad'))
      console.error('Error loading groups:', error)
    } finally {
      if (abortController === currentController && !signal.aborted) {
        loading.value = false
      }
    }
  }

  let searchTimeout: ReturnType<typeof setTimeout>
  const handleSearch = () => {
    clearTimeout(searchTimeout)
    searchTimeout = setTimeout(() => {
      pagination.page = 1
      loadGroups()
    }, 300)
  }

  const handlePageChange = (page: number) => {
    pagination.page = page
    loadGroups()
  }

  const handlePageSizeChange = (pageSize: number) => {
    pagination.page_size = pageSize
    pagination.page = 1
    loadGroups()
  }

  const handleSort = (key: string, order: 'asc' | 'desc') => {
    sortState.sort_by = key
    sortState.sort_order = order
    pagination.page = 1
    loadGroups()
  }

  const handleDuplicate = async (group: AdminGroup) => {
    if (duplicatingGroupIds.has(group.id)) return

    duplicatingGroupIds.add(group.id)
    try {
      const duplicate = await adminAPI.groups.duplicate(group.id)
      appStore.showSuccess(
        t('admin.groups.duplicateSuccess', { name: duplicate.name }),
      )
      await loadGroups()
    } catch (error: unknown) {
      appStore.showError(
        extractApiErrorMessage(error, t('admin.groups.duplicateFailed')),
      )
    } finally {
      duplicatingGroupIds.delete(group.id)
    }
  }

  onMounted(loadGroups)
  onUnmounted(() => {
    disposed = true
    clearTimeout(searchTimeout)
    abortController?.abort()
    usageVersion++
    capacityVersion++
  })

  return {
    groups, loading, usageMap, usageLoading, capacityMap, duplicatingGroupIds,
    columns, toggleableColumns, isColumnVisible, toggleColumn,
    searchQuery, filters, pagination, loadGroups, handleSearch,
    handlePageChange, handlePageSizeChange, handleSort, handleDuplicate
  }
}
