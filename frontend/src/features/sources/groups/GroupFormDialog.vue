<template>
  <BaseDialog
    :show="show"
    :title="t(editing ? 'admin.groups.editGroup' : 'admin.groups.createGroup')"
    width="wide"
    @close="close"
  >
    <form :id="formId" class="space-y-5" @submit.prevent="submit">
      <div>
        <GroupI18nField
          v-model="form.name"
          v-model:i18n="form.i18n"
          :label="t('admin.groups.form.name')"
          field="name"
          required
          :placeholder="editing ? undefined : t('admin.groups.enterGroupName')"
          :data-tour="editing ? 'edit-group-form-name' : 'group-form-name'"
        />
      </div>
      <div>
        <GroupI18nField
          v-model="form.description"
          v-model:i18n="form.i18n"
          :label="t('admin.groups.form.description')"
          field="description"
          multiline
          rows="3"
          :placeholder="editing ? undefined : t('admin.groups.optionalDescription')"
        />
      </div>
      <div>
        <label class="input-label">{{
          t("admin.groups.form.platform")
        }}</label>
        <Select
          v-model="form.platform"
          :options="platformOptions"
          :aria-label="t('admin.groups.form.platform')"
          :disabled="editing"
          data-tour="group-form-platform"
          @change="form.copy_accounts_from_group_ids = []"
        />
        <p class="input-hint">{{ t(editing ? 'admin.groups.platformNotEditable' : 'admin.groups.platformHint') }}</p>
      </div>
      <GroupNonStreamingField v-model="form.disable_non_streaming" />
      <template v-if="!authStore.isSimpleMode">
        <GroupCopyAccountsField
          v-model="form.copy_accounts_from_group_ids"
          :groups="groups"
          :platform="form.platform"
          :group-id="form.original?.id"
        />
        <div>
          <label class="input-label">{{
            t("admin.groups.form.rateMultiplier")
          }}</label>
          <input
            :value="form.pricing.rate_multiplier"
            @input="form.pricing.rate_multiplier = readGroupRate($event.target as HTMLInputElement) ?? Number.NaN"
            type="number"
            step="0.0001"
            :min="form.pricing.existingZeroRate && form.pricing.rate_multiplier === 0 ? 0 : 0.0001"
            max="999999.9999"
            required
            class="input"
            data-tour="group-form-multiplier"
          />
          <p v-if="!editing" class="input-hint">{{ t("admin.groups.rateMultiplierHint") }}</p>
          <p class="input-hint">{{ t('admin.groups.ratePrecision') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t("admin.groups.form.rpmLimit") }}</label>
          <input
            v-model.number="form.rpm_limit"
            type="number"
            min="0"
            step="1"
            class="input"
            :placeholder="t('admin.groups.form.rpmLimitPlaceholder')"
          />
          <p class="input-hint">{{ t("admin.groups.form.rpmLimitHint") }}</p>
        </div>
        <ReasoningEffortPolicyFields
          v-if="supportsReasoningEffortPolicyPlatform(form.platform)"
          ref="reasoningField"
          :id-prefix="`${mode}-group-reasoning`"
          :platform="form.platform"
          v-model:max-effort="form.policy.max_reasoning_effort"
          v-model:over-limit="form.policy.max_reasoning_effort_over_limit"
          v-model:mappings="form.policy.reasoning_effort_mappings"
        />
        <GroupSubscriptionFields
          v-model="form.pricing"
          v-model:exclusive="form.is_exclusive"
          v-model:status="form.status"
          :editing="editing"
        />
        <GroupModelAllowlist
          :key="form.platform"
          v-model="form.models.allowlist"
          :loading="form.models.loading"
        />
        <GroupMediaPricingFields v-model="form.pricing" :platform="form.platform" :mode="mode" />
        <GroupRateFields v-model="form.pricing" :platform="form.platform" />
        <GroupPlatformPolicyFields
          v-model="form.policy"
          :platform="form.platform"
          :fallback-groups="fallbackGroups"
        />

        <!-- Codex 网页搜索按次计费（仅 openai 平台） -->
        <div
          v-if="form.platform === 'openai'"
          class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
        >
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
            {{ t("admin.groups.webSearchPricing.title") }}
          </h4>
          <div>
            <label class="input-label">{{
              t("admin.groups.webSearchPricing.pricePerCall")
            }}</label>
            <input
              v-model.number="form.pricing.web_search_price_per_call"
              :aria-label="t('admin.groups.webSearchPricing.pricePerCall')"
              type="number"
              step="0.001"
              min="0"
              :placeholder="String(defaultWebSearchPrice)"
              class="input"
            />
            <p class="input-hint">
              {{ t("admin.groups.webSearchPricing.pricePerCallHint") }}
            </p>
            <div
              class="mt-2 rounded-lg bg-gray-50 p-3 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300"
            >
              {{
                t("admin.groups.webSearchPricing.finalPricePreview", {
                  price: webSearchPreview,
                })
              }}
            </div>
          </div>
        </div>

        <CodexManifestAccountsField
          v-if="form.original && form.platform === 'openai'"
          ref="manifestField"
          :group-id="form.original.id"
          :model-value="form.models.manifest"
          :account-names="form.models.accountNames"
          @update:model-value="Object.assign(form.models.manifest, $event)"
        />
        <GroupModelPricingFields v-model="form.pricing" :platform="form.platform" :mode="mode" />
        <GroupServicePolicyFields
          v-model="form.policy"
          :platform="form.platform"
          :mode="mode"
          :request-speed-error="requestSpeedError"
          @toggle-live="toggleLive"
        />
        <GroupMessagesDispatchFields v-model="form.policy" :platform="form.platform" />
        <GroupAccountPolicyFields
          v-model="form.policy"
          :platform="form.platform"
          :subscription-type="form.pricing.subscription_type"
          :fallback-groups="fallbackGroups"
        />
        <GroupModelRoutingFields
          v-if="form.platform === 'anthropic'"
          v-model:enabled="form.policy.model_routing_enabled"
          v-model:rules="form.models.routing"
        />
      </template>
    </form>

    <template #footer>
      <div class="flex flex-wrap justify-end gap-3 pt-4">
        <button
          @click="close"
          type="button"
          class="btn btn-secondary"
        >
          {{ t("common.cancel") }}
        </button>
        <button
          type="submit"
          :form="formId"
          :disabled="submitting"
          class="btn btn-primary"
          data-tour="group-form-submit"
        >
          <svg
            v-if="submitting"
            class="-ml-1 mr-2 h-4 w-4 animate-spin"
            fill="none"
            viewBox="0 0 24 24"
          >
            <circle
              class="opacity-25"
              cx="12"
              cy="12"
              r="10"
              stroke="currentColor"
              stroke-width="4"
            ></circle>
            <path
              class="opacity-75"
              fill="currentColor"
              d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
            ></path>
          </svg>
          {{ submitLabel }}
        </button>
      </div>
    </template>
  </BaseDialog>

  <ConfirmDialog
    :show="confirmLive"
    :title="t('admin.groups.openaiLive.unsupportedTitle')"
    :message="t('admin.groups.openaiLive.unsupportedMessage')"
    :confirm-text="t('admin.groups.openaiLive.enableAnyway')"
    :cancel-text="t('common.cancel')"
    :danger="true"
    @confirm="enableLive"
    @cancel="confirmLive = false"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import type { AdminGroup } from '@/types'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import GroupI18nField from '@/components/admin/group/GroupI18nField.vue'
import ReasoningEffortPolicyFields from '@/components/admin/group/ReasoningEffortPolicyFields.vue'
import CodexManifestAccountsField from '@/components/admin/group/CodexManifestAccountsField.vue'
import { supportsReasoningEffortPolicyPlatform } from '@/views/admin/groupsReasoningEffort'
import GroupNonStreamingField from './GroupNonStreamingField.vue'
import GroupCopyAccountsField from './GroupCopyAccountsField.vue'
import GroupSubscriptionFields from './GroupSubscriptionFields.vue'
import GroupModelAllowlist from './GroupModelAllowlist.vue'
import GroupMediaPricingFields from './GroupMediaPricingFields.vue'
import GroupRateFields from './GroupRateFields.vue'
import GroupPlatformPolicyFields from './GroupPlatformPolicyFields.vue'
import GroupModelPricingFields from './GroupModelPricingFields.vue'
import GroupServicePolicyFields from './GroupServicePolicyFields.vue'
import GroupMessagesDispatchFields from './GroupMessagesDispatchFields.vue'
import GroupAccountPolicyFields from './GroupAccountPolicyFields.vue'
import GroupModelRoutingFields from './GroupModelRoutingFields.vue'
import { readGroupRate } from './groupRate'
import { defaultWebSearchPrice, previewPrice } from './groupPricing'
import { useGroupEditor } from './useGroupEditor'

const props = defineProps<{ groups: AdminGroup[] }>()
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const authStore = useAuthStore()
const {
  form, mode, show, submitting, requestSpeedError, reasoningField, manifestField,
  confirmLive, toggleLive, enableLive, open, close, submit
} = useGroupEditor(() => emit('saved'))

const editing = computed(() => mode.value === 'edit')
const formId = computed(() => `${mode.value}-group-form`)
const submitLabel = computed(() => {
  if (submitting.value) return t(editing.value ? 'admin.groups.updating' : 'admin.groups.creating')
  return t(editing.value ? 'common.update' : 'common.create')
})
const platformOptions = computed(() =>
  GROUP_PLATFORM_OPTIONS.filter(option => !authStore.isSimpleMode || option.value !== 'composite')
)
const fallbackGroups = computed(() => props.groups.filter(group =>
  group.platform === 'anthropic' && group.status === 'active' && group.id !== form.value.original?.id
))
const webSearchPreview = computed(() => previewPrice(
  form.value.pricing.web_search_price_per_call, defaultWebSearchPrice,
  form.value.pricing.rate_multiplier, t('admin.groups.imagePricing.notConfigured')
))

defineExpose({ open })
</script>
