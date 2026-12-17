<template>
  <BaseDialog
    :show="pendingCcsRow !== null"
    :title="t(selectingCodexTransport ? 'keys.ccsClientSelect.transportTitle' : 'keys.ccsClientSelect.title')"
    :width="ccsClientOptions.length === 3 ? 'normal' : 'narrow'"
    @close="closeCcsClientSelect"
  >
    <div class="space-y-4">
      <p v-if="!selectingCodexTransport" class="text-sm text-gray-600 dark:text-gray-400">
        {{ t('keys.ccsClientSelect.description') }}
      </p>
      <div class="grid grid-cols-1 gap-3" :class="ccsClientOptions.length === 3 ? 'sm:grid-cols-3' : 'sm:grid-cols-2'">
        <button
          v-for="option in ccsClientOptions"
          :key="option.clientType"
          type="button"
          @click="handleCcsClientSelect(option.clientType)"
          class="flex min-w-0 flex-col items-center gap-2 p-4 [overflow-wrap:anywhere] rounded-xl border-2 border-gray-200 dark:border-dark-600 hover:border-primary-500 dark:hover:border-primary-500 hover:bg-primary-50 dark:hover:bg-primary-900/20 transition-all"
        >
          <Icon :name="option.icon" size="xl" class="text-gray-600 dark:text-gray-400" />
          <span class="font-medium text-gray-900 dark:text-white">{{
            t(`keys.ccsClientSelect.${option.label}`)
          }}</span>
          <span class="text-xs text-gray-500 dark:text-gray-400">{{
            t(`keys.ccsClientSelect.${option.label}Desc`)
          }}</span>
        </button>
      </div>
    </div>
    <template #footer>
      <div class="flex justify-end">
        <button type="button" @click="closeCcsClientSelect" class="btn btn-secondary">
          {{ t('common.cancel') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onScopeDispose, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import type { ApiKey, PublicSettings } from '@/types'
import { CC_SWITCH_USAGE_SCRIPT, buildCcSwitchImportDeeplink, type CcSwitchClientType } from '@/utils/ccswitchImport'

const props = defineProps<{ publicSettings: PublicSettings | null }>()
const { t } = useI18n()
const appStore = useAppStore()
let timer: ReturnType<typeof setTimeout> | undefined
const pendingCcsRow = ref<ApiKey | null>(null)
const selectingCodexTransport = computed(() => pendingCcsRow.value?.group?.platform === 'openai')
const ccsClientOptions = computed(() => {
  if (selectingCodexTransport.value) {
    return [
      { clientType: 'codex-http', icon: 'terminal', label: 'codexHttp' },
      { clientType: 'codex-websocket', icon: 'terminal', label: 'codexWebSocket' }
    ] as const
  }
  if (pendingCcsRow.value?.group?.platform === 'composite') {
    // Composite Responses WebSocket only reaches OpenAI/Grok targets, so Codex
    // is imported over HTTP (same as the composite Codex config in UseKeyModal).
    return [
      { clientType: 'claude', icon: 'terminal', label: 'claudeCode' },
      { clientType: 'codex-http', icon: 'terminal', label: 'codexHttp' },
      { clientType: 'gemini', icon: 'sparkles', label: 'geminiCli' }
    ] as const
  }
  return [
    { clientType: 'claude', icon: 'terminal', label: 'claudeCode' },
    { clientType: 'gemini', icon: 'sparkles', label: 'geminiCli' }
  ] as const
})

function open(row: ApiKey) {
  if (props.publicSettings?.hide_ccs_import_button) return
  const platform = row.group?.platform || 'anthropic'

  if (platform === 'antigravity' || platform === 'openai' || platform === 'composite') {
    pendingCcsRow.value = row
    return
  }

  executeCcsImport(row, platform === 'gemini' ? 'gemini' : 'claude')
}

const executeCcsImport = (row: ApiKey, clientType: CcSwitchClientType) => {
  const baseUrl = props.publicSettings?.api_base_url || window.location.origin
  const platform = row.group?.platform || 'anthropic'

  const providerName = (props.publicSettings?.site_name || 'sub2api').trim() || 'sub2api'
  const deeplink = buildCcSwitchImportDeeplink({
    baseUrl,
    platform,
    clientType,
    providerName,
    apiKey: row.key,
    usageScript: CC_SWITCH_USAGE_SCRIPT
  })

  try {
    window.open(deeplink, '_self')

    // Check if the protocol handler worked by detecting if we're still focused
    clearTimeout(timer)
    timer = setTimeout(() => {
      if (document.hasFocus()) {
        // Still focused means the protocol handler likely failed
        appStore.showError(t('keys.ccSwitchNotInstalled'))
      }
    }, 100)
  } catch (error) {
    appStore.showError(t('keys.ccSwitchNotInstalled'))
  }
}

const handleCcsClientSelect = (clientType: CcSwitchClientType) => {
  const row = pendingCcsRow.value
  closeCcsClientSelect()
  if (row) executeCcsImport(row, clientType)
}

const closeCcsClientSelect = () => {
  pendingCcsRow.value = null
}

onScopeDispose(() => clearTimeout(timer))
defineExpose({ open })
</script>
