<template>
  <!-- 账号过滤控制 (OpenAI/Antigravity/Anthropic/Gemini) -->
  <div
    v-if="supportsAccountFilters(platform)"
    class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4 space-y-4"
  >
    <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
      {{ t("admin.groups.accountFilters.title") }}
    </h4>

    <!-- require_oauth_only toggle -->
    <div class="flex items-center justify-between">
      <div>
        <label class="text-sm text-gray-600 dark:text-gray-400"
          >{{ t("admin.groups.accountFilters.oauthOnly") }}</label
        >
        <p class="text-xs text-gray-500 dark:text-gray-400 mt-0.5">
          {{
            form.require_oauth_only
              ? t("admin.groups.accountFilters.oauthOnlyEnabled")
              : t("admin.groups.accountFilters.disabled")
          }}
        </p>
      </div>
      <Toggle v-model="form.require_oauth_only" :aria-label="t('admin.groups.accountFilters.oauthOnly')" />
    </div>

    <!-- require_privacy_set toggle -->
    <div class="flex items-center justify-between">
      <div>
        <label class="text-sm text-gray-600 dark:text-gray-400"
          >{{ t("admin.groups.accountFilters.privacySetOnly") }}</label
        >
        <p class="text-xs text-gray-500 dark:text-gray-400 mt-0.5">
          {{
            form.require_privacy_set
              ? t("admin.groups.accountFilters.privacySetOnlyEnabled")
              : t("admin.groups.accountFilters.disabled")
          }}
        </p>
      </div>
      <Toggle v-model="form.require_privacy_set" :aria-label="t('admin.groups.accountFilters.privacySetOnly')" />
    </div>
  </div>

  <!-- 无效请求兜底（仅 anthropic/antigravity 平台，且非订阅分组） -->
  <div
    v-if="
      supportsInvalidRequestFallback(platform) &&
      subscriptionType !== 'subscription'
    "
    class="border-t pt-4"
  >
    <label class="input-label">{{
      t("admin.groups.invalidRequestFallback.title")
    }}</label>
    <Select
      v-model="form.fallback_group_id_on_invalid_request"
      :options="invalidRequestFallbackOptions"
      :placeholder="t('admin.groups.invalidRequestFallback.noFallback')"
    />
    <p class="input-hint">
      {{ t("admin.groups.invalidRequestFallback.hint") }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import type { AdminGroup, GroupPlatform, SubscriptionType } from '@/types'
import { supportsAccountFilters, supportsInvalidRequestFallback, type GroupPolicy } from './groupPolicy'

const props = defineProps<{
  platform: GroupPlatform
  subscriptionType: SubscriptionType
  fallbackGroups: AdminGroup[]
}>()
const form = defineModel<GroupPolicy>({ required: true })
const { t } = useI18n()

const invalidRequestFallbackOptions = computed(() => [
  { value: null, label: t('admin.groups.invalidRequestFallback.noFallback') },
  ...props.fallbackGroups
    .filter(group => group.subscription_type !== 'subscription' && group.fallback_group_id_on_invalid_request === null)
    .map(group => ({ value: group.id, label: group.name }))
])
</script>
