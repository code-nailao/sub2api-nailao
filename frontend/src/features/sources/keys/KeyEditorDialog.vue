<template>
  <BaseDialog
    :show="!!editor"
    :title="selectedKey ? t('keys.editKey') : t('keys.createKey')"
    width="normal"
    body-class="[scrollbar-gutter:stable]"
    :close-on-escape="!submitting"
    :show-close-button="!submitting"
    @close="close"
  >
    <form id="key-form" @submit.prevent="handleSubmit" class="space-y-5">
      <div>
        <label class="input-label" for="key-form-name">{{ t('keys.nameLabel') }}</label>
        <input
          id="key-form-name"
          v-model="draft.name"
          type="text"
          required
          class="input"
          :placeholder="t('keys.namePlaceholder')"
          data-tour="key-form-name"
        />
      </div>

      <KeyGroupFields
        v-model="draft.routing"
        :editing="!!selectedKey"
        :route-error="routeError"
        :groups="groups"
        :rates="rates"
        :public-settings="publicSettings"
      />

      <RequestSpeedSelector
        v-if="speedGroup?.request_speed_selection_enabled"
        v-model="requestSpeedTier"
        :default-tier="speedGroup.default_request_speed_tier || 'ultrafast'"
        :available-tiers="speedGroup.available_request_speed_tiers || []"
      />
      <p v-if="requestSpeedError" role="alert" class="rounded-lg bg-red-50 p-3 text-xs leading-5 text-red-700 dark:bg-red-950/30 dark:text-red-300">{{ requestSpeedError }}</p>

      <div v-if="selectedKey">
        <label class="input-label" for="key-form-status">{{ t('keys.statusLabel') }}</label>
        <Select
          id="key-form-status"
          :aria-label="t('keys.statusLabel')"
          v-model="draft.status"
          :options="statusOptions"
          :placeholder="t('keys.selectStatus')"
        />
      </div>

      <KeyMoreSettings ref="moreSettings" v-model="moreSettingsOpen">
        <div v-if="deepSeekGroup">
          <div class="flex items-center justify-between gap-4">
            <span id="key-form-deepseek-tool-injection-label" class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t('deepseekTools.keyInjection') }}
            </span>
            <Toggle
              v-model="deepSeekToolInjection"
              :disabled="!deepSeekGroup.deepseek_tools?.enabled"
              class="disabled:cursor-not-allowed disabled:opacity-50"
              aria-labelledby="key-form-deepseek-tool-injection-label"
              aria-describedby="key-form-deepseek-tool-injection-hint"
            />
          </div>
          <p id="key-form-deepseek-tool-injection-hint" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t(deepSeekGroup.deepseek_tools?.enabled ? 'deepseekTools.keyHint' : 'deepseekTools.keyGroupDisabled') }}
          </p>
        </div>

        <AnthropicCacheTtlSelector v-if="selectedGroup?.platform === 'anthropic'" v-model="draft.anthropic_cache_ttl_mode" />

        <!-- Custom Key Section (only for create) -->
        <div v-if="!selectedKey" class="space-y-3">
          <div class="flex items-center justify-between">
            <span id="key-form-custom-key-label" class="input-label mb-0">{{ t('keys.customKeyLabel') }}</span>
            <Toggle v-model="draft.use_custom_key" aria-labelledby="key-form-custom-key-label" />
          </div>
          <div v-if="draft.use_custom_key">
            <input
              ref="customKeyInput"
              v-model="draft.custom_key"
              aria-labelledby="key-form-custom-key-label"
              aria-describedby="key-form-custom-key-description"
              :aria-invalid="Boolean(customKeyValidationError)"
              type="text"
              class="input font-mono"
              :placeholder="t('keys.customKeyPlaceholder')"
              :class="{ 'border-red-500 dark:border-red-500': customKeyValidationError }"
            />
            <p v-if="customKeyValidationError" id="key-form-custom-key-description" class="mt-1 text-sm text-red-500">{{ customKeyValidationError }}</p>
            <p v-else id="key-form-custom-key-description" class="input-hint">{{ t('keys.customKeyHint') }}</p>
          </div>
        </div>

        <KeyLimitFields
          v-model="draft"
          :selected-key="selectedKey"
          :busy="busy || submitting"
          @reset-quota="selectedKey && emit('resetQuota', selectedKey)"
          @reset-rate="selectedKey && emit('resetRate', selectedKey)"
        />
      </KeyMoreSettings>
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <UButton type="button" color="neutral" variant="outline" class="su-button btn btn-secondary" :disabled="submitting" @click="close">
          {{ t('common.cancel') }}
        </UButton>
        <UButton
          form="key-form"
          type="submit"
          :disabled="submitting || busy || !!routeError"
          :aria-busy="submitting"
          class="su-button su-button-solid btn btn-primary"
          data-tour="key-form-submit"
        >
          <Icon v-if="submitting" name="refresh" size="sm" class="motion-safe:animate-spin" />
          {{ submitting ? t('keys.saving') : selectedKey ? t('common.update') : t('common.create') }}
        </UButton>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import RequestSpeedSelector from '@/components/keys/RequestSpeedSelector.vue'
import AnthropicCacheTtlSelector from '@/features/sources/key-settings/AnthropicCacheTtlSelector.vue'
import KeyMoreSettings from '@/features/sources/key-settings/KeyMoreSettings.vue'
import { useAppStore } from '@/stores/app'
import { useOnboardingStore } from '@/stores/onboarding'
import type { ApiKey, Group, PublicSettings, RequestSpeedTier } from '@/types'
import KeyGroupFields from './KeyGroupFields.vue'
import { MAX_ROUTE_GROUPS, routingError } from './keyRouting'
import KeyLimitFields from './KeyLimitFields.vue'
import {
  customKeyError, editableStatus, hasAdvancedSettings, initialTier, keyDraft,
  saveKey, tierChanged, type KeyEditor
} from './keyForm'

const props = defineProps<{
  editor: KeyEditor | null
  groups: Group[]
  rates: Record<number, number>
  publicSettings: PublicSettings | null
  busy: boolean
}>()
const emit = defineEmits<{
  close: []
  saved: []
  resetQuota: [key: ApiKey]
  resetRate: [key: ApiKey]
}>()

const { t } = useI18n()
const appStore = useAppStore()
const onboardingStore = useOnboardingStore()
const draft = ref(keyDraft(null))
const selectedKey = computed(() => props.editor?.key ?? null)
const submitting = ref(false)
const moreSettingsOpen = ref(false)
const moreSettings = useTemplateRef('moreSettings')
const customKeyInput = ref<HTMLInputElement>()
const attempted = ref(false)
const customKeyValidationError = computed(() => {
  const error = customKeyError(draft.value, attempted.value)
  return error ? t(error) : ''
})
const statusOptions = computed(() => [
  { value: 'active', label: t('common.active') },
  { value: 'inactive', label: t('common.inactive') }
])

const routeError = computed(() => routingError(draft.value.routing, props.groups, selectedKey.value))
const primaryId = computed(() => draft.value.routing.ids[0] ?? null)
const availableGroup = computed(() => props.groups.find(group => group.id === primaryId.value))
const selectedGroup = computed(() => availableGroup.value ??
  (selectedKey.value?.group?.id === primaryId.value ? selectedKey.value.group : undefined))
const deepSeekGroup = computed(() => selectedGroup.value?.platform === 'deepseek' ? selectedGroup.value : undefined)
const deepSeekToolInjection = computed({
  get: () => {
    const tools = deepSeekGroup.value?.deepseek_tools
    if (!tools?.enabled) return false
    const mode = draft.value.deepseek_tool_mode
    return mode === 'inherit' ? tools.auto_inject : mode === 'enabled'
  },
  set: (enabled: boolean) => {
    if (deepSeekGroup.value?.deepseek_tools?.enabled) {
      draft.value.deepseek_tool_mode = enabled ? 'enabled' : 'disabled'
    }
  }
})

const speedGroup = computed(() => {
  const group = availableGroup.value
  return group?.platform === 'openai' && !group.model_hub ? group : undefined
})
const requestSpeedTier = ref<RequestSpeedTier | null>(null)
const requestSpeedError = ref('')

watch(() => props.editor, editor => {
  draft.value = keyDraft(editor)
  attempted.value = false
  moreSettingsOpen.value = !!editor?.key && hasAdvancedSettings(draft.value, selectedGroup.value)
}, { immediate: true })

// A quota reset may reactivate the key. Leave the rest of the user's draft intact.
watch(() => selectedKey.value?.status, status => {
  if (status) draft.value.status = editableStatus(status)
})

watch([() => props.editor, primaryId, () => speedGroup.value?.request_speed_selection_enabled], () => {
  requestSpeedError.value = ''
  requestSpeedTier.value = initialTier(speedGroup.value, selectedKey.value)
}, { immediate: true })

function close() {
  if (!submitting.value) emit('close')
}

async function handleSubmit() {
  if (!props.editor || submitting.value || props.busy) return
  const key = selectedKey.value
  requestSpeedError.value = ''
  if (routeError.value) {
    appStore.showError(t(routeError.value, { max: MAX_ROUTE_GROUPS }))
    return
  }
  if (primaryId.value === null) {
    appStore.showError(t('keys.groupRequired'))
    return
  }
  const group = speedGroup.value
  let tier: RequestSpeedTier | undefined
  if (group?.request_speed_selection_enabled && tierChanged(group, key, requestSpeedTier.value)) {
    if (!requestSpeedTier.value || !group.available_request_speed_tiers?.includes(requestSpeedTier.value)) {
      requestSpeedError.value = t('requestSpeed.selectedUnavailable')
      appStore.showError(requestSpeedError.value)
      return
    }
    tier = requestSpeedTier.value
  }

  if (!key && draft.value.use_custom_key) {
    attempted.value = true
    if (customKeyValidationError.value) {
      appStore.showError(customKeyValidationError.value)
      if (customKeyInput.value) await moreSettings.value?.revealField(customKeyInput.value)
      return
    }
  }

  submitting.value = true
  try {
    await saveKey(draft.value, key, selectedGroup.value, tier)
    appStore.showSuccess(t(key ? 'keys.keyUpdatedSuccess' : 'keys.keyCreatedSuccess'))
    if (!key && onboardingStore.isCurrentStep('[data-tour="key-form-submit"]')) {
      onboardingStore.nextStep(500)
    }
    emit('saved')
  } catch (error) {
    type Failure = { reason?: string; message?: string; detail?: string }
    const failure = error as (Failure & { response?: { data?: Failure } }) | null
    const data = failure?.response?.data
    const detail = data ?? failure
    const reason = typeof detail?.reason === 'string' ? detail.reason : ''
    if (reason === 'GROUP_NOT_ALLOWED' || reason.startsWith('API_KEY_GROUP_')) {
      appStore.showError(t('keys.routing.denied'))
      return
    }
    const speedFailure = reason.startsWith('REQUEST_SPEED_')
    const message = speedFailure && detail?.message ? detail.message : data?.detail || t('keys.failedToSave')
    if (speedFailure) requestSpeedError.value = message
    appStore.showError(message)
  } finally {
    submitting.value = false
  }
}
</script>
