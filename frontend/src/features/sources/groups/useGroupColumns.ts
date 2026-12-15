import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Column } from '@/components/common/types'
import { useAuthStore } from '@/stores/auth'

const ALWAYS_VISIBLE_COLUMNS = new Set(['name', 'actions'])
// Default hidden columns (hidden on first load / after schema bumps).
const DEFAULT_HIDDEN_COLUMNS = ['id']
const HIDDEN_COLUMNS_KEY = 'group-hidden-columns'
// Bump when adding new default-hidden columns so existing admins pick them up once.
const COLUMN_SETTINGS_VERSION_KEY = 'group-column-settings-version'
const COLUMN_SETTINGS_VERSION = 2
const VERSION_NEW_HIDDEN_COLUMNS: Record<number, string[]> = {
  2: ['id'],
}

export function useGroupColumns() {
  const { t } = useI18n()
  const authStore = useAuthStore()
  const allColumns = computed<Column[]>(() => {
    const basic: Column[] = [
      { key: 'name', label: t('admin.groups.columns.name'), sortable: true },
      { key: 'id', label: t('admin.groups.columns.id'), sortable: true },
      { key: 'platform', label: t('admin.groups.columns.platform'), sortable: true },
      { key: 'account_count', label: t('admin.groups.columns.accounts'), sortable: true },
      { key: 'status', label: t('admin.groups.columns.status'), sortable: true },
      { key: 'actions', label: t('admin.groups.columns.actions'), sortable: false },
    ]
    if (authStore.isSimpleMode) return basic
    return [
      ...basic.slice(0, 3),
      { key: 'billing_type', label: t('admin.groups.columns.billingType'), sortable: true },
      { key: 'rate_multiplier', label: t('admin.groups.columns.rateMultiplier'), sortable: true },
      { key: 'is_exclusive', label: t('admin.groups.columns.type'), sortable: true },
      basic[3],
      { key: 'capacity', label: t('admin.groups.columns.capacity'), sortable: false },
      { key: 'usage', label: t('admin.groups.columns.usage'), sortable: false },
      ...basic.slice(4),
    ]
  })

  const toggleableColumns = computed(() =>
    allColumns.value.filter((col) => !ALWAYS_VISIBLE_COLUMNS.has(col.key)),
  )
  const hiddenColumns = reactive<Set<string>>(new Set())

  const getValidHiddenColumnKeys = () =>
    new Set(toggleableColumns.value.map((col) => col.key))

  const loadSavedColumns = () => {
    hiddenColumns.clear()
    try {
      const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
      const validKeys = getValidHiddenColumnKeys()

      if (saved) {
        const parsed = JSON.parse(saved)
        if (Array.isArray(parsed)) {
          parsed
            .filter(
              (key): key is string =>
                typeof key === 'string' && validKeys.has(key),
            )
            .forEach((key) => hiddenColumns.add(key))
        }

        // Existing admins: auto-hide columns newly added as default-hidden.
        const storedVersion = Number(
          localStorage.getItem(COLUMN_SETTINGS_VERSION_KEY) ?? '1',
        )
        if (storedVersion < COLUMN_SETTINGS_VERSION) {
          let mutated = false
          for (let v = storedVersion + 1; v <= COLUMN_SETTINGS_VERSION; v++) {
            for (const key of VERSION_NEW_HIDDEN_COLUMNS[v] ?? []) {
              if (validKeys.has(key) && !hiddenColumns.has(key)) {
                hiddenColumns.add(key)
                mutated = true
              }
            }
          }
          if (mutated) {
            saveColumnsToStorage()
          } else {
            localStorage.setItem(
              COLUMN_SETTINGS_VERSION_KEY,
              String(COLUMN_SETTINGS_VERSION),
            )
          }
        }
      } else {
        DEFAULT_HIDDEN_COLUMNS.forEach((key) => {
          if (validKeys.has(key)) hiddenColumns.add(key)
        })
        saveColumnsToStorage()
      }
    } catch (error) {
      console.error('Failed to load group column settings:', error)
      DEFAULT_HIDDEN_COLUMNS.forEach((key) => hiddenColumns.add(key))
    }
  }

  const saveColumnsToStorage = () => {
    try {
      const validKeys = getValidHiddenColumnKeys()
      const keys = [...hiddenColumns].filter((key) => validKeys.has(key))
      localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify(keys))
      localStorage.setItem(
        COLUMN_SETTINGS_VERSION_KEY,
        String(COLUMN_SETTINGS_VERSION),
      )
    } catch (error) {
      console.error('Failed to save group column settings:', error)
    }
  }

  const isColumnVisible = (key: string) => !hiddenColumns.has(key)
  const hasVisibleUsageSummaryConsumer = computed(
    () => !authStore.isSimpleMode && (isColumnVisible('usage') || isColumnVisible('billing_type')),
  )
  const hasVisibleCapacityColumn = computed(() => !authStore.isSimpleMode && isColumnVisible('capacity'))

  const toggleColumn = (key: string) => {
    const validKeys = getValidHiddenColumnKeys()
    if (!validKeys.has(key)) return

    const wasHidden = hiddenColumns.has(key)
    if (wasHidden) {
      hiddenColumns.delete(key)
    } else {
      hiddenColumns.add(key)
    }
    saveColumnsToStorage()
    return wasHidden
  }

  const columns = computed<Column[]>(() =>
    allColumns.value.filter(
      (col) => ALWAYS_VISIBLE_COLUMNS.has(col.key) || !hiddenColumns.has(col.key),
    ),
  )

  if (typeof window !== 'undefined') {
    loadSavedColumns()
  }

  return {
    columns, toggleableColumns, isColumnVisible, toggleColumn,
    hasVisibleUsageSummaryConsumer, hasVisibleCapacityColumn
  }
}
