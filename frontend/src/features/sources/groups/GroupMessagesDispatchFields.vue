<template>
  <!-- OpenAI Messages 调度配置（OpenAI 与 Composite 平台） -->
  <div
    v-if="supportsMessagesDispatchPlatform(platform)"
    class="border-t border-gray-200 dark:border-dark-400 pt-4 mt-4"
  >
    <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">
      {{ t("admin.groups.openaiMessages.title") }}
    </h4>

    <!-- 允许 Messages 调度开关 -->
    <div class="flex items-center justify-between">
      <label class="text-sm text-gray-600 dark:text-gray-400">{{
        t("admin.groups.openaiMessages.allowDispatch")
      }}</label>
      <Toggle v-model="form.allow_messages_dispatch" :aria-label="t('admin.groups.openaiMessages.allowDispatch')" />
    </div>
    <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
      {{ t("admin.groups.openaiMessages.allowDispatchHint") }}
    </p>

    <div
      v-if="
        platform === 'openai' &&
        form.allow_messages_dispatch
      "
      class="mt-3"
    >
      <div
        class="relative overflow-hidden rounded-xl border border-gray-200 bg-white shadow-sm dark:border-dark-600 dark:bg-dark-800"
      >
        <div
          class="border-b border-gray-100 bg-gray-50/80 px-4 py-3 dark:border-dark-700 dark:bg-dark-700/50"
        >
          <div class="flex items-center gap-2">
            <div class="h-2 w-2 rounded-full bg-blue-500"></div>
            <label
              class="text-sm font-medium text-gray-900 dark:text-white"
              >{{
                t("admin.groups.openaiMessages.familyMappingTitle")
              }}</label
            >
          </div>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t("admin.groups.openaiMessages.familyMappingHint") }}
          </p>
        </div>
        <div class="p-4">
          <div class="grid gap-4 md:grid-cols-3">
            <div v-for="family in families" :key="family.field">
              <label class="input-label" :for="family.field">{{ t(family.label) }}</label>
              <input
                :id="family.field"
                v-model="form[family.field]"
                type="text"
                :placeholder="t(family.placeholder)"
                class="input"
              />
            </div>
          </div>
        </div>
      </div>

      <div
        class="mt-5 relative overflow-hidden rounded-xl border border-primary-200 bg-white shadow-sm dark:border-primary-900/50 dark:bg-dark-800"
      >
        <div
          class="border-b border-primary-100 bg-primary-50/80 px-4 py-3 dark:border-primary-900/40 dark:bg-primary-900/20"
        >
          <div class="flex items-start justify-between gap-3">
            <div>
              <div class="flex items-center gap-2">
                <div class="h-2 w-2 rounded-full bg-primary-500"></div>
                <label
                  class="text-sm font-medium text-primary-900 dark:text-primary-100"
                  >{{
                    t("admin.groups.openaiMessages.exactMappingTitle")
                  }}</label
                >
              </div>
              <p
                class="mt-1 text-xs text-primary-600/90 dark:text-primary-400/90"
              >
                {{ t("admin.groups.openaiMessages.exactMappingHint") }}
              </p>
            </div>
          </div>
        </div>

        <div class="p-4 bg-gray-50/30 dark:bg-dark-800/30">
          <div
            v-if="form.exact_model_mappings.length === 0"
            class="flex items-center justify-between gap-3 rounded-xl border-2 border-dashed border-primary-200 bg-white px-5 py-4 text-sm text-primary-700 transition-colors hover:border-primary-300 dark:border-primary-900/40 dark:bg-dark-800 dark:text-primary-300 dark:hover:border-primary-800"
          >
            <span>{{
              t("admin.groups.openaiMessages.noExactMappings")
            }}</span>
            <button
              type="button"
              @click="addMapping"
              class="flex items-center gap-1.5 text-sm font-medium text-primary-600 transition-colors hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
            >
              <Icon name="plus" size="sm" />
              {{ t("admin.groups.openaiMessages.addExactMapping") }}
            </button>
          </div>

          <div v-else class="space-y-3">
            <div
              v-for="row in form.exact_model_mappings"
              :key="mappingKey(row)"
              class="group relative rounded-xl border border-gray-200 bg-white p-4 shadow-sm transition-all hover:border-primary-300 hover:shadow-md dark:border-dark-600 dark:bg-dark-700 dark:hover:border-primary-700"
            >
              <div class="flex items-center gap-4">
                <div
                  class="grid min-w-0 flex-1 gap-4 md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] md:items-start"
                >
                  <div>
                    <label class="input-label">{{
                      t("admin.groups.openaiMessages.claudeModel")
                    }}</label>
                    <input
                      v-model="row.claude_model"
                      type="text"
                      :placeholder="
                        t(
                          'admin.groups.openaiMessages.claudeModelPlaceholder',
                        )
                      "
                      class="input bg-gray-50 focus:bg-white dark:bg-dark-800 dark:focus:bg-dark-900"
                    />
                  </div>
                  <div
                    class="hidden md:flex md:justify-center md:pt-7 text-primary-300 dark:text-primary-700"
                  >
                    <Icon
                      name="arrowRight"
                      size="sm"
                      class="transition-transform group-hover:translate-x-1"
                    />
                  </div>
                  <div>
                    <label class="input-label">{{
                      t("admin.groups.openaiMessages.targetModel")
                    }}</label>
                    <input
                      v-model="row.target_model"
                      type="text"
                      :placeholder="
                        t(
                          'admin.groups.openaiMessages.targetModelPlaceholder',
                        )
                      "
                      class="input bg-gray-50 focus:bg-white dark:bg-dark-800 dark:focus:bg-dark-900"
                    />
                  </div>
                </div>
                <button
                  type="button"
                  @click="removeMapping(row)"
                  class="mt-6 flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-gray-400 transition-colors hover:bg-red-50 hover:text-red-500 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                  :title="
                    t('admin.groups.openaiMessages.removeExactMapping')
                  "
                >
                  <Icon name="trash" size="sm" />
                </button>
              </div>
            </div>

            <button
              type="button"
              @click="addMapping"
              class="flex w-full items-center justify-center gap-2 rounded-xl border-2 border-dashed border-gray-300 bg-white py-3 text-sm font-medium text-gray-500 transition-all hover:border-primary-300 hover:bg-primary-50/50 hover:text-primary-600 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-400 dark:hover:border-primary-800 dark:hover:bg-primary-900/20 dark:hover:text-primary-400"
            >
              <Icon name="plus" size="sm" />
              {{ t("admin.groups.openaiMessages.addExactMapping") }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import type { GroupPlatform } from '@/types'
import { createStableObjectKeyResolver } from '@/utils/stableObjectKey'
import { supportsMessagesDispatchPlatform, type MessagesDispatchMappingRow } from '@/views/admin/groupsMessagesDispatch'
import type { GroupPolicy } from './groupPolicy'

defineProps<{ platform: GroupPlatform }>()
const form = defineModel<GroupPolicy>({ required: true })
const { t } = useI18n()
const mappingKey = createStableObjectKeyResolver<MessagesDispatchMappingRow>('messages-dispatch-row')
const families = [
  { field: 'opus_mapped_model', label: 'admin.groups.openaiMessages.opusModel', placeholder: 'admin.groups.openaiMessages.opusModelPlaceholder' },
  { field: 'sonnet_mapped_model', label: 'admin.groups.openaiMessages.sonnetModel', placeholder: 'admin.groups.openaiMessages.sonnetModelPlaceholder' },
  { field: 'haiku_mapped_model', label: 'admin.groups.openaiMessages.haikuModel', placeholder: 'admin.groups.openaiMessages.haikuModelPlaceholder' }
] as const

function addMapping() {
  form.value.exact_model_mappings.push({ claude_model: '', target_model: '' })
}

function removeMapping(row: MessagesDispatchMappingRow) {
  const rows = form.value.exact_model_mappings
  const index = rows.indexOf(row)
  if (index !== -1) rows.splice(index, 1)
}
</script>
