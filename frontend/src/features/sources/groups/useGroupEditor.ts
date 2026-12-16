import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { LiveCapability } from '@/api/admin/groups'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingStore } from '@/stores/onboarding'
import type { AdminGroup, CreateGroupRequest, GroupI18n, UpdateGroupRequest } from '@/types'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import { createModelAllowlistState, selectedModelAllowlistCount } from '@/views/admin/groupModelAllowlist'
import { defaultAllowImageGenerationForPlatform } from '@/views/admin/groupsImagePricing'
import { isProfitControlPlatform } from '@/views/admin/groupsProfitControl'
import { createGroupModels, groupModelsPayload, useGroupModels } from './useGroupModels'
import { applyPlatformPolicy, createGroupPolicy, groupPolicyPayload, supportsLivePlatform } from './groupPolicy'
import {
  createGroupPricing, groupPricingPayload, resetDisabledBatchImagePricing, validateGroupPricing, type PricingTranslate
} from './groupPricing'

type ValidatingField = { validate: () => boolean; resetValidation: () => void }

function createDraft(group?: AdminGroup) {
  const i18n: GroupI18n = Object.fromEntries(
    Object.entries(group?.i18n ?? {}).map(([locale, text]) => [locale, { ...text }])
  )
  const draft = {
    original: group,
    name: group?.name ?? '',
    description: group?.description ?? '',
    i18n,
    platform: group?.platform ?? 'anthropic',
    disable_non_streaming: group?.disable_non_streaming === true,
    is_exclusive: group?.is_exclusive ?? false,
    status: group?.status ?? 'active',
    rpm_limit: (group?.rpm_limit ?? 0) as number | '',
    copy_accounts_from_group_ids: [] as number[],
    pricing: createGroupPricing(group),
    policy: createGroupPolicy(group),
    models: createGroupModels(group)
  }
  applyPlatformPolicy(draft.policy, draft.platform)
  resetDisabledBatchImagePricing(draft.pricing, draft.platform)
  return draft
}

type GroupDraft = ReturnType<typeof createDraft>

function groupPayload(form: GroupDraft, simple: boolean, t: PricingTranslate) {
  const { name, description, i18n, platform, disable_non_streaming, original } = form
  const basic = { name, description, i18n, disable_non_streaming }
  if (simple) return original ? basic : { ...basic, platform }

  return {
    ...basic,
    platform,
    ...(original ? { status: form.status } : {}),
    is_exclusive: form.is_exclusive,
    // v-model.number yields an empty string when cleared. The API uses integer zero for unlimited.
    rpm_limit: form.rpm_limit === '' ? 0 : form.rpm_limit,
    copy_accounts_from_group_ids: [...form.copy_accounts_from_group_ids],
    ...groupPricingPayload(form.pricing, platform, !!original, t),
    ...groupPolicyPayload(form.policy, platform, original),
    ...groupModelsPayload(form.models, platform, original)
  } satisfies CreateGroupRequest & UpdateGroupRequest
}

export function useGroupEditor(onSaved: () => void) {
  const { t } = useI18n()
  const appStore = useAppStore()
  const authStore = useAuthStore()
  const onboarding = useOnboardingStore()
  const { loadCandidates, loadAccounts } = useGroupModels()

  const form = ref(createDraft())
  const mode = computed(() => form.value.original ? 'edit' : 'create')
  const show = ref(false)
  const submitting = ref(false)
  const requestSpeedError = ref('')
  const reasoningField = ref<ValidatingField | null>(null)
  const manifestField = ref<ValidatingField | null>(null)
  const confirmLive = ref(false)
  let liveCapability: Promise<LiveCapability> | undefined

  function loadLiveCapability() {
    return liveCapability ??= adminAPI.groups.getLiveCapability().catch(() => ({ supported: false }))
  }

  async function toggleLive() {
    const { policy, platform } = form.value
    if (policy.allow_live) {
      policy.allow_live = false
      return
    }
    const capability = await loadLiveCapability()
    if (!show.value || form.value.policy !== policy || form.value.platform !== platform) return
    if (capability.supported) policy.allow_live = true
    else confirmLive.value = true
  }

  function enableLive() {
    if (supportsLivePlatform(form.value.platform)) form.value.policy.allow_live = true
    confirmLive.value = false
  }

  // Creating a fresh draft isolates validation, model selection and asynchronous account lookups.
  async function open(group?: AdminGroup) {
    if (group || form.value.original || show.value) form.value = createDraft(group)
    const draft = form.value
    if (group) await loadAccounts(draft.models, group)
    if (draft !== form.value) return
    requestSpeedError.value = ''
    confirmLive.value = false
    void loadCandidates(draft.models, draft.platform, group)
    show.value = true
  }

  function close() {
    show.value = false
    confirmLive.value = false
    form.value = createDraft()
  }

  // Initializing an edit or reselecting the current platform must not clear configured values.
  watch([form, () => form.value.platform], ([draft, platform], [previous, oldPlatform]) => {
    if (draft !== previous || draft.original || platform === oldPlatform) return
    const { pricing, policy, models } = draft
    if (platform !== 'deepseek') pricing.deepseek_tools.enabled = false
    if (!isProfitControlPlatform(platform)) {
      pricing.profit_control_enabled = false
      pricing.profit_min_margin_percent = 0
      pricing.profit_safety_buffer_percent = 0
    }
    applyPlatformPolicy(policy, platform)
    reasoningField.value?.resetValidation()
    confirmLive.value = false
    pricing.allow_image_generation = defaultAllowImageGenerationForPlatform(platform)
    resetDisabledBatchImagePricing(pricing, platform)
    models.allowlist = createModelAllowlistState()
    void loadCandidates(models, platform)
  })

  watch(() => form.value.pricing.subscription_type, (type) => {
    const { original, pricing, policy } = form.value
    if (original) return
    if (type === 'subscription') {
      form.value.is_exclusive = true
      policy.fallback_group_id_on_invalid_request = null
    } else {
      pricing.peak_rate_enabled = false
      pricing.peak_start = ''
      pricing.peak_end = ''
      pricing.peak_rate_multiplier = 1
    }
  })

  watch([
    () => form.value.pricing.allow_image_generation,
    () => form.value.pricing.allow_batch_image_generation
  ], () => resetDisabledBatchImagePricing(form.value.pricing, form.value.platform))

  function validate(draft: GroupDraft) {
    if (!draft.name.trim()) {
      appStore.showError(t('admin.groups.nameRequired'))
      return false
    }
    if (reasoningField.value && !reasoningField.value.validate()) return false
    const error = validateGroupPricing(draft.pricing, draft.platform, t)
    if (error) {
      appStore.showError(error.message)
      if (error.field) document.getElementById(`${mode.value}-${error.field}`)?.focus()
      return false
    }
    const { allowlist, manifest } = draft.models
    if (allowlist.enabled && selectedModelAllowlistCount(allowlist) === 0) {
      appStore.showError(t('admin.groups.modelAllowlist.emptySelectionError'))
      return false
    }
    if (draft.original && draft.platform === 'openai' && manifest.enabled && !manifest.account_ids.length) {
      appStore.showError(t('admin.groups.codexModelsManifest.selectAtLeastOne'))
      manifestField.value?.validate()
      return false
    }
    return true
  }

  async function submit() {
    if (submitting.value || !show.value) return
    requestSpeedError.value = ''
    const draft = form.value
    if (!validate(draft)) return
    const { original } = draft
    submitting.value = true
    try {
      const payload = groupPayload(draft, authStore.isSimpleMode, t)
      if (original) await adminAPI.groups.update(original.id, payload)
      else await adminAPI.groups.create(payload)
      appStore.showSuccess(t(original ? 'admin.groups.groupUpdated' : 'admin.groups.groupCreated'))
      if (form.value === draft) close()
      onSaved()
      if (!original && onboarding.isCurrentStep('[data-tour="group-form-submit"]')) onboarding.nextStep(500)
    } catch (error) {
      const message = extractApiErrorMessage(error, t(original ? 'admin.groups.failedToUpdate' : 'admin.groups.failedToCreate'))
      if (form.value === draft && extractApiErrorCode(error)?.startsWith('REQUEST_SPEED_')) {
        requestSpeedError.value = message
      }
      appStore.showError(message)
      console.error('Error saving group:', error)
    } finally {
      submitting.value = false
    }
  }

  onMounted(() => {
    if (authStore.isSimpleMode) return
    void loadLiveCapability()
    void loadCandidates(form.value.models, form.value.platform)
  })
  onUnmounted(close)

  return {
    form, mode, show, submitting, requestSpeedError, reasoningField, manifestField,
    confirmLive, enableLive, toggleLive, open, close, submit
  }
}
