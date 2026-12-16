import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Column } from '@/components/common/types'

const alwaysVisible = new Set(['name', 'actions'])
const defaultHidden = ['id', 'rate_limit', 'last_used_at', 'last_used_ip']
const storageKey = 'api-key-hidden-columns'
const versionKey = 'api-key-column-settings-version'
const version = 3

function saveColumns(hidden: Set<string>) {
  try {
    localStorage.setItem(storageKey, JSON.stringify([...hidden]))
    localStorage.setItem(versionKey, String(version))
  } catch {
    // Keep the selection for this page when browser storage is unavailable.
  }
}

function loadColumns(available: Column[]): Set<string> {
  try {
    const saved = localStorage.getItem(storageKey)
    if (!saved) {
      localStorage.setItem(versionKey, String(version))
      return new Set(defaultHidden)
    }
    const parsed: unknown = JSON.parse(saved)
    if (!Array.isArray(parsed)) return new Set(defaultHidden)
    const valid = new Set(available.map(col => col.key))
    const hidden = new Set<string>(parsed.filter(key => valid.has(key)))
    const storedVersion = Number(localStorage.getItem(versionKey)) || 1
    if (storedVersion < 2) hidden.add('last_used_ip')
    if (storedVersion < 3) hidden.add('id')
    if (storedVersion < version) saveColumns(hidden)
    return hidden
  } catch {
    return new Set(defaultHidden)
  }
}

export function useKeyColumns() {
  const { t } = useI18n()
  const allColumns = computed<Column[]>(() => [
    { key: 'name', label: t('common.name'), sortable: true },
    { key: 'id', label: t('keys.id'), sortable: true },
    { key: 'key', label: t('keys.apiKey'), sortable: false },
    { key: 'group', label: t('keys.group'), sortable: true },
    { key: 'current_concurrency', label: t('keys.currentConcurrency'), sortable: true },
    { key: 'usage', label: t('keys.usage'), sortable: false },
    { key: 'rate_limit', label: t('keys.rateLimitColumn'), sortable: false },
    { key: 'expires_at', label: t('keys.expiresAt'), sortable: true },
    { key: 'status', label: t('common.status'), sortable: true },
    { key: 'last_used_at', label: t('keys.lastUsedAt'), sortable: true },
    { key: 'last_used_ip', label: t('keys.lastUsedIP'), sortable: false },
    { key: 'created_at', label: t('keys.created'), sortable: true },
    { key: 'actions', label: t('common.actions'), sortable: false }
  ])

  const toggleable = computed(() => allColumns.value.filter(col => !alwaysVisible.has(col.key)))
  const hidden = reactive(loadColumns(toggleable.value))
  const columns = computed(() => allColumns.value.filter(col => !hidden.has(col.key)))
  const options = computed(() => toggleable.value.map(({ key, label }) => ({
    key, label, visible: !hidden.has(key)
  })))

  function toggleColumn(key: string) {
    if (!toggleable.value.some(col => col.key === key)) return
    if (hidden.has(key)) hidden.delete(key)
    else hidden.add(key)
    saveColumns(hidden)
  }

  return { columns, options, toggleColumn }
}
