<template>
  <BalanceDrawer
    :account="balanceAccount"
    :summary="balanceAccount ? balances.summaries.value[balanceAccount.id] : undefined"
    @close="close('balance')"
    @changed="balances.apply"
    @reload="balances.load"
  />
  <BaseDialog
    v-if="loadingEditor && (editorDelayed || editorFailed)"
    :show="true"
    :title="t(editorTitles[loadingEditor])"
    width="wide"
    @close="close(loadingEditor)"
  >
    <div v-if="editorFailed" role="alert" class="flex items-center justify-between gap-3">
      <span>{{ t('common.unknownError') }}</span>
      <UButton type="button" @click="retryEditor++">{{ t('common.tryAgain') }}</UButton>
    </div>
    <div v-else role="status" class="flex items-center gap-3">
      <LoadingSpinner size="sm" />{{ t('common.loading') }}
    </div>
  </BaseDialog>
  <CreateAccountModal
    v-if="CreateAccountModal"
    :show="active?.kind === 'create'"
    :proxies="proxies"
    :groups="groups"
    @close="close('create')"
    @created="handleAccountsCreated"
  />
  <EditAccountModal
    v-if="EditAccountModal"
    :show="active?.kind === 'edit'"
    :account="active?.kind === 'edit' ? active.account : null"
    :proxies="proxies"
    :groups="groups"
    @close="close('edit')"
    @updated="handleAccountUpdated"
  />
  <ReAuthAccountModal
    :show="active?.kind === 'reauth'"
    :account="active?.kind === 'reauth' ? active.account : null"
    @close="close('reauth')"
    @reauthorized="handleAccountUpdated"
  />
  <AccountTestModal
    :show="active?.kind === 'test'"
    :account="active?.kind === 'test' ? active.account : null"
    @close="close('test')"
  />
  <AccountStatsModal
    :show="active?.kind === 'stats'"
    :account="active?.kind === 'stats' ? active.account : null"
    @close="close('stats')"
  />
  <ScheduledTestsPanel
    :show="active?.kind === 'schedule'"
    :account-id="scheduleAccountId"
    :model-options="scheduleModelOptions"
    @close="close('schedule')"
  />
  <AccountActionMenu
    :show="!!menu"
    :account="menuAccount"
    :anchor-rect="menu?.anchorRect ?? null"
    @close="menu = null"
    @test="dialogs.openDetail('test', $event)"
    @stats="dialogs.openDetail('stats', $event)"
    @schedule="dialogs.open({ kind: 'schedule', account: $event })"
    @duplicate="actions.handleDuplicateAccount"
    @reauth="dialogs.open({ kind: 'reauth', account: $event })"
    @refresh-token="actions.handleRefresh"
    @recover-state="actions.handleRecoverState"
    @reset-quota="actions.handleResetQuota"
    @set-privacy="actions.handleSetPrivacy"
    @create-spark-shadow="dialogs.open({ kind: 'shadow', account: $event })"
  />
  <SyncFromCrsModal :show="active?.kind === 'sync'" @close="close('sync')" @synced="reload" />
  <ImportDataModal :show="active?.kind === 'import'" @close="close('import')" @imported="handleDataImported" />
  <BulkEditAccountModal
    v-if="BulkEditAccountModal"
    :show="!!bulkTarget"
    :account-ids="bulkTarget?.mode === 'selected' ? bulkTarget.accountIds : []"
    :selected-platforms="bulkTarget?.selectedPlatforms ?? []"
    :selected-types="bulkTarget?.selectedTypes ?? []"
    :target="bulkTarget"
    :proxies="proxies"
    :groups="groups"
    @close="close('bulk')"
    @updated="emit('bulkUpdated')"
  />
  <TempUnschedStatusModal
    :show="active?.kind === 'temp'"
    :account="active?.kind === 'temp' ? active.account : null"
    @close="close('temp')"
    @reset="handleTempUnschedReset"
  />
  <ConfirmDialog
    :show="active?.kind === 'delete'"
    :title="t('admin.accounts.deleteAccount')"
    :message="t('admin.accounts.deleteConfirm', { name: active?.kind === 'delete' ? active.account.name : '' })"
    :confirm-text="t('common.delete')"
    :cancel-text="t('common.cancel')"
    :danger="true"
    @confirm="confirmDelete"
    @cancel="close('delete')"
  />
  <ConfirmDialog
    :show="active?.kind === 'shadow'"
    :title="t('admin.accounts.createSparkShadow')"
    :message="t('admin.accounts.createSparkShadowConfirm', { name: active?.kind === 'shadow' ? active.account.name : '' })"
    @confirm="confirmCreateSparkShadow"
    @cancel="close('shadow')"
  />
  <ConfirmDialog
    :show="active?.kind === 'export'"
    :title="t('admin.accounts.dataExport')"
    :message="t('admin.accounts.dataExportConfirmMessage')"
    :confirm-text="t('admin.accounts.dataExportConfirm')"
    :cancel-text="t('common.cancel')"
    @confirm="handleExportData"
    @cancel="close('export')"
  >
    <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
      <input v-model="includeProxyOnExport" type="checkbox" class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500" />
      <span>{{ t('admin.accounts.dataExportIncludeProxies') }}</span>
    </label>
  </ConfirmDialog>
  <ProbePolicyDialog
    v-if="policyVisited"
    :open="active?.kind === 'probeSettings' || active?.kind === 'probeBatch'"
    :account-ids="active?.kind === 'probeBatch' ? active.ids : undefined"
    @close="close('probeSettings'); close('probeBatch')"
    @changed="list.quality.reload()"
  />
  <AccountProbeDialog
    v-if="probeVisited"
    :open="active?.kind === 'probe' || active?.kind === 'probeBanks'"
    :account="probeAccount"
    :groups="groups"
    :show-schedule="active?.kind === 'probe' && active.schedule"
    @close="close('probe'); close('probeBanks')"
    @changed="list.quality.reload()"
  />
  <ErrorPassthroughRulesModal :show="active?.kind === 'rules'" @close="close('rules')" />
  <TLSFingerprintProfilesModal :show="active?.kind === 'tls'" @close="close('tls')" />
  <TotpStepUpDialog :controller="accountExportStepUp" />
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref, shallowRef, watch } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import SyncFromCrsModal from '@/components/account/SyncFromCrsModal.vue'
import TempUnschedStatusModal from '@/components/account/TempUnschedStatusModal.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
import ImportDataModal from '@/components/admin/account/ImportDataModal.vue'
import ReAuthAccountModal from '@/components/admin/account/ReAuthAccountModal.vue'
import AccountTestModal from '@/components/admin/account/AccountTestModal.vue'
import AccountStatsModal from '@/components/admin/account/AccountStatsModal.vue'
import ScheduledTestsPanel from '@/components/admin/account/ScheduledTestsPanel.vue'
import type { SelectOption } from '@/components/common/Select.vue'
import ErrorPassthroughRulesModal from '@/components/admin/ErrorPassthroughRulesModal.vue'
import TLSFingerprintProfilesModal from '@/components/admin/TLSFingerprintProfilesModal.vue'
import BalanceDrawer from '@/features/sources/balances/WalletManagementDrawer.vue'
import type { Account, Proxy as AccountProxy } from '@/types'
import { accountQuery } from './accountFilters'
import type { AccountDialogs } from './useAccountDialogs'
import type { AccountList } from './useAccountList'
import type { AccountRowActions } from './useAccountRowActions'

const { list, dialogs, actions } = defineProps<{
  list: AccountList
  dialogs: AccountDialogs
  actions: AccountRowActions
}>()
const emit = defineEmits<{ bulkUpdated: [] }>()
const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const { active, menu, close } = dialogs
const { accounts, groups, balances, handleAccountUpdated, reload } = list
const { selectedIds: selIds } = list.selection
const bulkTarget = computed(() => active.value?.kind === 'bulk' ? active.value.target : undefined)
const balanceAccount = computed(() => active.value?.kind === 'balance' ? active.value.account : null)
const probeAccount = computed(() => {
  const dialog = active.value
  if (dialog?.kind !== 'probe') return null
  return accounts.value.find(account => account.id === dialog.account.id) ?? dialog.account
})
const AccountProbeDialog = defineAsyncComponent(() => import('./quality/AccountProbeDialog.vue'))
const ProbePolicyDialog = defineAsyncComponent(() => import('./quality/ProbePolicyDialog.vue'))
const policyVisited = ref(false)
const probeVisited = ref(false)
watch(active, dialog => {
  if (dialog?.kind === 'probeSettings' || dialog?.kind === 'probeBatch') policyVisited.value = true
  if (dialog?.kind === 'probe' || dialog?.kind === 'probeBanks') probeVisited.value = true
}, { immediate: true })
watch(() => authStore.user?.id, () => {
  close('balance')
  close('probe')
  close('probeBanks')
  close('probeSettings')
  close('probeBatch')
  policyVisited.value = false
  probeVisited.value = false
})

// Editors own setup-time configuration reads. Do not mount them with a closed
// dialog on the list route. After first open, normal show/close transitions,
// draft resets and focus restoration remain owned by the existing dialogs.
const CreateAccountModal = shallowRef<typeof import('@/components/account/CreateAccountModal.vue')['default']>()
const EditAccountModal = shallowRef<typeof import('@/components/account/EditAccountModal.vue')['default']>()
const BulkEditAccountModal = shallowRef<typeof import('@/components/account/BulkEditAccountModal.vue')['default']>()
const editorTitles = {
  create: 'admin.accounts.createAccount',
  edit: 'admin.accounts.editAccount',
  bulk: 'admin.accounts.bulkEdit.title',
} as const
const editorDelayed = ref(false)
const editorFailed = ref(false)
const retryEditor = ref(0)
const loadingEditor = computed(() => {
  const kind = active.value?.kind
  if (kind === 'create' && !CreateAccountModal.value) return kind
  if (kind === 'edit' && !EditAccountModal.value) return kind
  if (kind === 'bulk' && !BulkEditAccountModal.value) return kind
  return null
})
watch([loadingEditor, retryEditor], async ([kind], _, onCleanup) => {
  editorDelayed.value = editorFailed.value = false
  if (!kind) return
  let current = true
  const timer = window.setTimeout(() => { editorDelayed.value = true }, 180)
  onCleanup(() => { current = false; window.clearTimeout(timer) })
  try {
    if (kind === 'create') {
      const editor = await import('@/components/account/CreateAccountModal.vue')
      if (current) CreateAccountModal.value = editor.default
    } else if (kind === 'edit') {
      const editor = await import('@/components/account/EditAccountModal.vue')
      if (current) EditAccountModal.value = editor.default
    } else {
      const editor = await import('@/components/account/BulkEditAccountModal.vue')
      if (current) BulkEditAccountModal.value = editor.default
    }
  } catch {
    if (current) editorFailed.value = true
  } finally {
    window.clearTimeout(timer)
  }
}, { immediate: true })

const menuAccount = computed(() => {
  const id = menu.value?.id
  return id == null ? null : accounts.value.find(account => account.id === id) ?? null
})
watch(menuAccount, row => { if (!row) menu.value = null })

watch(menu, (anchor, _, onCleanup) => {
  if (!anchor) return
  const handleScroll = (event: Event) => {
    if (event.target instanceof Element && event.target.closest('.action-menu-content')) return
    menu.value = null
  }
  window.addEventListener('scroll', handleScroll, true)
  onCleanup(() => window.removeEventListener('scroll', handleScroll, true))
})

const proxies = ref<AccountProxy[]>([])
// Proxy account counts change whenever accounts are created, deleted, imported
// or rebound, so reload them each time a proxy-picking dialog opens. Only a
// response newer than the last applied one is used, so a slow older response
// never overwrites fresher counts, while a failed newer request does not
// discard an older success; a failed refresh keeps the previous list.
let proxiesLoadSeq = 0
let proxiesAppliedSeq = 0
const loadProxies = async (): Promise<void> => {
  const seq = ++proxiesLoadSeq
  try {
    const list: AccountProxy[] = await adminAPI.proxies.getAllWithCount()
    if (seq > proxiesAppliedSeq) {
      proxiesAppliedSeq = seq
      proxies.value = list
    }
  } catch (error: unknown) {
    console.error('Failed to load proxies:', error)
  }
}
onMounted(loadProxies)
watch(active, dialog => {
  if (dialog?.kind === 'create' || dialog?.kind === 'edit' || dialog?.kind === 'bulk') void loadProxies()
  if (dialog?.kind === 'export') includeProxyOnExport.value = true
})

// Batch creation can partially succeed and keep the dialog open for the
// remaining items, so refresh counts on every successful creation too.
const handleAccountsCreated = (): void => {
  void reload()
  void loadProxies()
}

const scheduleAccountId = computed(() => active.value?.kind === 'schedule' ? active.value.account.id : null)
const scheduleModelOptions = ref<SelectOption[]>([])
watch(scheduleAccountId, async (id, _, onCleanup) => {
  scheduleModelOptions.value = []
  if (id == null) return
  let current = true
  onCleanup(() => { current = false })
  try {
    const models = await adminAPI.accounts.getAvailableModels(id)
    if (current) scheduleModelOptions.value = models.map(model => ({ value: model.id, label: model.display_name || model.id }))
  } catch {
    if (current) scheduleModelOptions.value = []
  }
})

function handleTempUnschedReset(updated: Account) {
  close('temp')
  handleAccountUpdated(updated)
}

async function confirmCreateSparkShadow() {
  const dialog = active.value
  if (dialog?.kind !== 'shadow') return
  const { account } = dialog
  try {
    await adminAPI.accounts.createSparkShadow(account.id, { name: account.name + ' (Spark)' })
    if (active.value === dialog) close('shadow')
    appStore.showSuccess(t('admin.accounts.createSparkShadowSuccess'))
    void reload()
  } catch (error: any) {
    console.error('Failed to create spark shadow:', error)
    appStore.showError(error?.response?.data?.message || t('admin.accounts.createSparkShadowFailed'))
  }
}

async function confirmDelete() {
  const dialog = active.value
  if (dialog?.kind !== 'delete') return
  try {
    await adminAPI.accounts.delete(dialog.account.id)
    if (active.value === dialog) close('delete')
    void reload()
  } catch (error) {
    console.error('Failed to delete account:', error)
  }
}

function handleDataImported() {
  close('import')
  void reload()
}

const includeProxyOnExport = ref(true)
const exportingData = ref(false)
const accountExportStepUp = useStepUp()
const formatExportTimestamp = () => {
  const now = new Date()
  const pad2 = (value: number) => String(value).padStart(2, '0')
  return `${now.getFullYear()}${pad2(now.getMonth() + 1)}${pad2(now.getDate())}${pad2(now.getHours())}${pad2(now.getMinutes())}${pad2(now.getSeconds())}`
}
const handleExportData = async () => {
  const dialog = active.value
  if (exportingData.value || dialog?.kind !== 'export') return
  exportingData.value = true
  try {
    const dataPayload = await accountExportStepUp.run(() => adminAPI.accounts.exportData(
      selIds.value.length > 0
        ? { ids: selIds.value, includeProxies: includeProxyOnExport.value }
        : {
            includeProxies: includeProxyOnExport.value,
            filters: accountQuery(list.params)
          }
    ))
    const timestamp = formatExportTimestamp()
    const filename = `sub2api-account-${timestamp}.json`
    const blob = new Blob([JSON.stringify(dataPayload, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    link.click()
    URL.revokeObjectURL(url)
    // spark 影子账号被后端排除出备份(其凭据透传母账号、调度配置不可经凭据型导入重建);
    // 跳过非零时明确提示用户,避免「下载成功但少了账号」的静默丢失。
    if (dataPayload.skipped_shadows && dataPayload.skipped_shadows > 0) {
      appStore.showWarning(t('admin.accounts.dataExportedSkippedShadows', { count: dataPayload.skipped_shadows }))
    } else {
      appStore.showSuccess(t('admin.accounts.dataExported'))
    }
  } catch (error: any) {
    if (isStepUpCancelled(error)) {
      // 用户主动取消 step-up 验证，静默返回，不弹错误提示。
    } else if (isStepUpBlocked(error)) {
      appStore.showError(
        stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
          ? t('stepUp.adminApiKeyForbidden')
          : t('stepUp.notEnabled')
      )
    } else {
      appStore.showError(error?.message || t('admin.accounts.dataExportFailed'))
    }
  } finally {
    exportingData.value = false
    if (active.value === dialog) close('export')
  }
}
</script>
