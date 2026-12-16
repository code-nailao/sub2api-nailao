<template>
  <!-- OpenAI Fast 开关（OpenAI 与 Composite 平台） -->
  <div
    v-if="supportsGroupOpenAIFast(platform)"
    class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
  >
    <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
      {{ t("admin.groups.openaiFast.title") }}
    </h4>
    <RequestSpeedGroupFields
      v-if="platform === 'openai'"
      v-model:enabled="form.request_speed_selection_enabled"
      v-model:default-tier="form.default_request_speed_tier"
      :prefix="mode"
      :disabled-reason="form.openai_service_tier_policy === 'force_standard' ? t('admin.groups.openaiFast.forceStandardKeyHint') : undefined"
      :error="requestSpeedError"
    />
    <template v-if="!(platform === 'openai' && form.request_speed_selection_enabled)">
      <label class="block text-sm text-gray-600 dark:text-gray-400 mb-1">{{ t('admin.groups.openaiFast.policy') }}</label>
      <select
        v-model="form.openai_service_tier_policy"
        class="input"
        :data-testid="`${mode}-service-tier-policy`"
        :aria-label="t('admin.groups.openaiFast.policy')"
        @change="onServiceTierChange"
      >
        <option value="">{{ t('admin.groups.openaiFast.legacy') }}</option>
        <option value="passthrough">{{ t('admin.groups.openaiFast.passthrough') }}</option>
        <option value="force_standard">{{ t('admin.groups.openaiFast.forceStandard') }}</option>
        <option value="force_fast">{{ t('admin.groups.openaiFast.force') }}</option>
        <option value="force_ultrafast">{{ t('admin.groups.openaiFast.forceUltrafast') }}</option>
      </select>
      <p class="text-xs text-gray-500 mt-1">
        {{ t(form.openai_service_tier_policy === 'force_standard' ? 'admin.groups.openaiFast.forceStandardHint' : 'admin.groups.openaiFast.policyHint') }}
      </p>
      <div v-if="!form.openai_service_tier_policy" class="flex items-center justify-between gap-4 mt-3">
        <label class="text-sm text-gray-600 dark:text-gray-400">
          {{ t("admin.groups.openaiFast.force") }}
        </label>
        <Toggle
          :data-testid="`${mode}-force-openai-fast`"
          :aria-label="t('admin.groups.openaiFast.force')"
          v-model="form.force_openai_fast"
        />
      </div>
      <p v-if="!form.openai_service_tier_policy" class="text-xs text-gray-500 dark:text-gray-400 mt-1">
        {{ t("admin.groups.openaiFast.hint") }}
      </p>
      <div v-if="!form.openai_service_tier_policy" class="flex items-center justify-between gap-4 mt-4">
        <label class="text-sm text-gray-600 dark:text-gray-400">
          {{ t("admin.groups.openaiFast.forceUltrafast") }}
        </label>
        <Toggle
          :data-testid="`${mode}-force-openai-ultrafast`"
          :aria-label="t('admin.groups.openaiFast.forceUltrafast')"
          v-model="form.force_openai_ultrafast"
        />
      </div>
      <p v-if="!form.openai_service_tier_policy" class="text-xs text-gray-500 dark:text-gray-400 mt-1">
        {{ t("admin.groups.openaiFast.ultrafastHint") }}
      </p>
    </template>
    <div class="flex items-center justify-between gap-4 mt-4">
      <label class="text-sm text-gray-600 dark:text-gray-400">
        {{ t("admin.groups.openaiFast.free") }}
      </label>
      <Toggle
        :data-testid="`${mode}-free-openai-fast`"
        :aria-label="t('admin.groups.openaiFast.free')"
        v-model="form.free_openai_fast"
      />
    </div>
    <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
      {{ t("admin.groups.openaiFast.freeHint") }}
    </p>
  </div>

  <!-- Codex Live 开关（OpenAI 与 Composite 平台） -->
  <div
    v-if="supportsLivePlatform(platform)"
    class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
  >
    <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
      {{ t("admin.groups.openaiLive.title") }}
    </h4>
    <div class="flex items-center justify-between">
      <label class="text-sm text-gray-600 dark:text-gray-400">{{
        t("admin.groups.openaiLive.allow")
      }}</label>
      <Toggle
        :aria-label="t('admin.groups.openaiLive.allow')"
        :model-value="form.allow_live"
        @update:model-value="emit('toggleLive')"
      />
    </div>
    <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
      {{ t("admin.groups.openaiLive.hint") }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import RequestSpeedGroupFields from '@/components/admin/group/RequestSpeedGroupFields.vue'
import Toggle from '@/components/common/Toggle.vue'
import type { GroupPlatform } from '@/types'
import { supportsGroupOpenAIFast } from '@/views/admin/groupsOpenAIFast'
import { supportsLivePlatform, type GroupPolicy } from './groupPolicy'

const props = defineProps<{ platform: GroupPlatform; mode: 'create' | 'edit'; requestSpeedError: string }>()
const emit = defineEmits<{ toggleLive: [] }>()
const form = defineModel<GroupPolicy>({ required: true })
const { t } = useI18n()

function onServiceTierChange() {
  // A create draft may still hold a hidden Key selection after switching to Composite.
  if (props.mode === 'create' && form.value.openai_service_tier_policy === 'force_standard') {
    form.value.request_speed_selection_enabled = false
  }
}
</script>
