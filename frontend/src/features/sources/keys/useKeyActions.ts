import { computed, reactive, ref, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { keysAPI } from '@/api'
import { useAppStore } from '@/stores/app'
import type { ApiKey, Group } from '@/types'
import type { KeyEditor } from './keyForm'
import { keyRequestSpeed } from './keyGroups'
import { isSmartRouting } from './keyRouting'

type Confirmation = { action: 'delete' | 'resetQuota' | 'resetRate'; key: ApiKey }

export function useKeyActions(
  apiKeys: Ref<ApiKey[]>,
  groups: Ref<Group[]>,
  reload: () => Promise<void>
) {
  const { t } = useI18n()
  const appStore = useAppStore()
  const editor = ref<KeyEditor | null>(null)
  const confirmation = ref<Confirmation | null>(null)
  const busyIds = reactive(new Set<number>())

  function create() {
    editor.value = { key: null, groupId: null }
  }

  function edit(key: ApiKey, groupId = key.group_id) {
    editor.value = { key, groupId }
  }

  function saved() {
    editor.value = null
    void reload()
  }

  async function toggleStatus(key: ApiKey) {
    if (busyIds.has(key.id)) return
    const status = key.status === 'active' ? 'inactive' : 'active'
    busyIds.add(key.id)
    try {
      await keysAPI.toggleStatus(key.id, status)
      appStore.showSuccess(t(status === 'active' ? 'keys.keyEnabledSuccess' : 'keys.keyDisabledSuccess'))
      await reload()
    } catch {
      appStore.showError(t('keys.failedToUpdateStatus'))
    } finally {
      busyIds.delete(key.id)
    }
  }

  async function changeGroup(key: ApiKey, group: Group) {
    if (key.group_id === group.id || busyIds.has(key.id)) return
    if (isSmartRouting(key)) return edit(key)
    if (keyRequestSpeed(key, groups.value) || group.request_speed_selection_enabled) {
      edit(key, group.id)
      return
    }
    busyIds.add(key.id)
    try {
      await keysAPI.update(key.id, { group_id: group.id })
      appStore.showSuccess(t('keys.groupChangedSuccess'))
      await reload()
    } catch {
      appStore.showError(t('keys.failedToChangeGroup'))
    } finally {
      busyIds.delete(key.id)
    }
  }

  const prompt = computed(() => {
    if (!confirmation.value) return null
    const { action, key } = confirmation.value
    const { name } = key
    switch (action) {
      case 'delete':
        return {
          title: t('keys.deleteKey'), confirmText: t('common.delete'),
          message: t('keys.deleteConfirmMessage', { name })
        }
      case 'resetQuota':
        return {
          title: t('keys.resetQuotaTitle'), confirmText: t('keys.reset'),
          message: t('keys.resetQuotaConfirmMessage', { name, used: key.quota_used?.toFixed(4) })
        }
      default:
        return {
          title: t('keys.resetRateLimitTitle'), confirmText: t('keys.reset'),
          message: t('keys.resetRateLimitConfirmMessage', { name })
        }
    }
  })

  async function confirm() {
    const target = confirmation.value
    if (!target || busyIds.has(target.key.id)) return
    const { action, key } = target
    busyIds.add(key.id)
    if (action !== 'delete') confirmation.value = null
    try {
      if (action === 'delete') {
        await keysAPI.delete(key.id)
        appStore.showSuccess(t('keys.keyDeletedSuccess'))
        if (confirmation.value === target) confirmation.value = null
        await reload()
      } else if (action === 'resetQuota') {
        const { quota_used, status } = await keysAPI.update(key.id, { reset_quota: true })
        appStore.showSuccess(t('keys.quotaResetSuccess'))
        // A list refresh can replace the row while the original is being edited.
        const row = apiKeys.value.find(item => item.id === key.id)
        Object.assign(key, { quota_used, status })
        if (row && row !== key) Object.assign(row, { quota_used, status })
      } else {
        await keysAPI.update(key.id, { reset_rate_limit_usage: true })
        appStore.showSuccess(t('keys.rateLimitResetSuccess'))
        await reload()
        const row = apiKeys.value.find(item => item.id === key.id)
        if (row && editor.value?.key === key) editor.value.key = row
      }
    } catch (error) {
      const failure = error as { message?: string; response?: { data?: { detail?: string } } } | null
      if (action === 'delete') {
        appStore.showError(failure?.message || t('keys.failedToDelete'))
      } else {
        appStore.showError(failure?.response?.data?.detail ||
          t(action === 'resetQuota' ? 'keys.failedToResetQuota' : 'keys.failedToResetRateLimit'))
      }
    } finally {
      busyIds.delete(key.id)
    }
  }

  return { editor, busyIds, confirmation, prompt, create, edit, saved, toggleStatus, changeGroup, confirm }
}
