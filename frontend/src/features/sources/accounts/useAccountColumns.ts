import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'

const DEFAULT_HIDDEN_COLUMNS = ['today_stats', 'proxy', 'notes', 'scheduler_score', 'rate_multiplier']
const HIDDEN_COLUMNS_KEY = 'account-hidden-columns'
// One-time migration: hide scheduler score for existing admins too, because showing it opt-ins to heavy backend scoring.
const HIDDEN_COLUMNS_VERSION_KEY = 'account-hidden-columns-version'
const HIDDEN_COLUMNS_CURRENT_VERSION = 'scheduler-score-hidden-by-default'

export function useAccountColumns(hasOpenAI: () => boolean = () => false) {
  const { t } = useI18n()
  const authStore = useAuthStore()
  const hiddenColumns = reactive(new Set<string>())

  const loadSavedColumns = () => {
    try {
      const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
      if (saved) {
        const parsed = JSON.parse(saved) as string[]
        parsed.forEach(key => {
          hiddenColumns.add(key)
        })
        // Older saved column layouts may have scheduler_score visible; migrate them to the new safe default once.
        if (localStorage.getItem(HIDDEN_COLUMNS_VERSION_KEY) !== HIDDEN_COLUMNS_CURRENT_VERSION) {
          hiddenColumns.add('scheduler_score')
          localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
          localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
        }
      } else {
        DEFAULT_HIDDEN_COLUMNS.forEach(key => {
          hiddenColumns.add(key)
        })
        localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
      }
    } catch (e) {
      console.error('Failed to load saved columns:', e)
      DEFAULT_HIDDEN_COLUMNS.forEach(key => {
        hiddenColumns.add(key)
      })
    }
  }

  const saveColumnsToStorage = () => {
    try {
      localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
      localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
    } catch (e) {
      console.error('Failed to save columns:', e)
    }
  }

  if (typeof window !== 'undefined') loadSavedColumns()

  const isColumnVisible = (key: string) => !hiddenColumns.has(key)
  const toggle = (key: string) => {
    if (hiddenColumns.has(key)) hiddenColumns.delete(key)
    else hiddenColumns.add(key)
    saveColumnsToStorage()
  }

  // All available columns
  const allColumns = computed(() => {
    const c = [
      { key: 'select', label: '', sortable: false },
      { key: 'name', label: t('admin.accounts.columns.name'), sortable: true },
      { key: 'id', label: t('admin.accounts.columns.id'), sortable: true },
      { key: 'platform_type', label: t('admin.accounts.columns.platformType'), sortable: false },
      { key: 'capacity', label: t('admin.accounts.columns.capacity'), sortable: false },
      { key: 'status', label: t('admin.accounts.columns.status'), sortable: true },
      { key: 'schedulable', label: t('admin.accounts.columns.schedulable'), sortable: true },
      ...(hasOpenAI() ? [{ key: 'quality_metrics', label: t('admin.accounts.quality.metrics'), sortable: false }] : []),
      { key: 'today_stats', label: t('admin.accounts.columns.todayStats'), sortable: false }
    ]
    if (!authStore.isSimpleMode) {
      c.push({ key: 'groups', label: t('admin.accounts.columns.groups'), sortable: false })
    }
    c.push({ key: 'usage', label: t('admin.accounts.columns.usageWindows'), sortable: false })
    c.push({ key: 'upstream_balance', label: t('sourcesBalance.column'), sortable: false })
    c.push(
      { key: 'proxy', label: t('admin.accounts.columns.proxy'), sortable: false },
      { key: 'load_factor', label: t('admin.accounts.loadFactor'), sortable: false },
      { key: 'priority', label: t('admin.accounts.columns.priority'), sortable: true },
      { key: 'scheduler_score', label: t('admin.accounts.columns.schedulerScore'), sortable: false },
      { key: 'rate_multiplier', label: t('admin.accounts.columns.billingRateMultiplier'), sortable: true },
      { key: 'upstream_billing_rate', label: t('admin.accounts.columns.upstreamBillingRate'), sortable: true },
      { key: 'last_used_at', label: t('admin.accounts.columns.lastUsed'), sortable: true },
      { key: 'created_at', label: t('admin.accounts.columns.createdAt'), sortable: true },
      { key: 'expires_at', label: t('admin.accounts.columns.expiresAt'), sortable: true },
      { key: 'notes', label: t('admin.accounts.columns.notes'), sortable: false },
      { key: 'actions', label: t('admin.accounts.columns.actions'), sortable: false }
    )
    return c
  })

  // Columns that can be toggled (exclude select, name, and actions)
  const toggleableColumns = computed(() => {
    const choices = allColumns.value.filter(col => col.key !== 'select' && col.key !== 'name' && col.key !== 'actions')
    // The probe is a name-cell detail, not another horizontal column.
    if (hasOpenAI()) choices.unshift({ key: 'quality_probe', label: t('admin.accounts.quality.probe'), sortable: false })
    return choices
  })

  // Filtered columns based on visibility
  const cols = computed(() =>
    allColumns.value.filter(col =>
      col.key === 'select' || col.key === 'name' || col.key === 'actions' || !hiddenColumns.has(col.key)
    )
  )

  return { cols, toggleableColumns, isColumnVisible, toggle }
}
