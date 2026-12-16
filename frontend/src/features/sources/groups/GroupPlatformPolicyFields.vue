<template>
  <!-- 支持的模型系列（仅 antigravity 平台） -->
  <div v-if="platform === 'antigravity'" class="border-t pt-4">
    <div class="mb-1.5 flex items-center gap-1">
      <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t("admin.groups.supportedScopes.title") }}
      </label>
      <!-- Help Tooltip -->
      <HelpTooltip :content="t('admin.groups.supportedScopes.tooltip')" width-class="w-72">
        <template #trigger>
          <Icon
            name="questionCircle"
            size="sm"
            :stroke-width="2"
            class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
          />
        </template>
      </HelpTooltip>
    </div>
    <div class="space-y-2">
      <label v-for="scope in scopes" :key="scope.value" class="flex items-center gap-2 cursor-pointer">
        <input
          v-model="form.supported_model_scopes"
          type="checkbox"
          :value="scope.value"
          class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-700"
        />
        <span class="text-sm text-gray-700 dark:text-gray-300">{{ t(scope.label) }}</span>
      </label>
    </div>
    <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
      {{ t("admin.groups.supportedScopes.hint") }}
    </p>
  </div>

  <!-- MCP XML 协议注入（仅 antigravity 平台） -->
  <div v-if="platform === 'antigravity'" class="border-t pt-4">
    <div class="mb-1.5 flex items-center gap-1">
      <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t("admin.groups.mcpXml.title") }}
      </label>
      <HelpTooltip :content="t('admin.groups.mcpXml.tooltip')" width-class="w-72">
        <template #trigger>
          <Icon
            name="questionCircle"
            size="sm"
            :stroke-width="2"
            class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
          />
        </template>
      </HelpTooltip>
    </div>
    <div class="flex items-center gap-3">
      <Toggle v-model="form.mcp_xml_inject" :aria-label="t('admin.groups.mcpXml.title')" />
      <span class="text-sm text-gray-500 dark:text-gray-400">
        {{
          form.mcp_xml_inject
            ? t("admin.groups.mcpXml.enabled")
            : t("admin.groups.mcpXml.disabled")
        }}
      </span>
    </div>
  </div>

  <!-- Claude Code 客户端限制（仅 anthropic 平台） -->
  <div v-if="platform === 'anthropic'" class="border-t pt-4">
    <div class="mb-1.5 flex items-center gap-1">
      <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t("admin.groups.claudeCode.title") }}
      </label>
      <!-- Help Tooltip -->
      <HelpTooltip :content="t('admin.groups.claudeCode.tooltip')" width-class="w-72">
        <template #trigger>
          <Icon
            name="questionCircle"
            size="sm"
            :stroke-width="2"
            class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
          />
        </template>
      </HelpTooltip>
    </div>
    <div class="flex items-center gap-3">
      <Toggle v-model="form.claude_code_only" :aria-label="t('admin.groups.claudeCode.title')" />
      <span class="text-sm text-gray-500 dark:text-gray-400">
        {{
          form.claude_code_only
            ? t("admin.groups.claudeCode.enabled")
            : t("admin.groups.claudeCode.disabled")
        }}
      </span>
    </div>
    <!-- 降级分组选择（仅当启用 claude_code_only 时显示） -->
    <div v-if="form.claude_code_only" class="mt-3">
      <label class="input-label">{{
        t("admin.groups.claudeCode.fallbackGroup")
      }}</label>
      <Select
        v-model="form.fallback_group_id"
        :options="fallbackGroupOptions"
        :placeholder="t('admin.groups.claudeCode.noFallback')"
      />
      <p class="input-hint">
        {{ t("admin.groups.claudeCode.fallbackHint") }}
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Icon from '@/components/icons/Icon.vue'
import type { AdminGroup, GroupPlatform } from '@/types'
import type { GroupPolicy } from './groupPolicy'

const props = defineProps<{ platform: GroupPlatform; fallbackGroups: AdminGroup[] }>()
const form = defineModel<GroupPolicy>({ required: true })
const { t } = useI18n()
const scopes = [
  { value: 'claude', label: 'admin.groups.supportedScopes.claude' },
  { value: 'gemini_text', label: 'admin.groups.supportedScopes.geminiText' },
  { value: 'gemini_image', label: 'admin.groups.supportedScopes.geminiImage' }
]
const fallbackGroupOptions = computed(() => [
  { value: null, label: t('admin.groups.claudeCode.noFallback') },
  ...props.fallbackGroups.filter(group => !group.claude_code_only)
    .map(group => ({ value: group.id, label: group.name }))
])
</script>
