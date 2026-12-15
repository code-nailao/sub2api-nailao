<template>
  <BaseDialog
    :show="show"
    :title="t('keys.useKeyModal.title')"
    width="wide"
    body-class="min-w-0 [scrollbar-gutter:stable]"
    @close="emit('close')"
  >
    <div class="min-w-0 space-y-4">
      <!-- No Group Assigned Warning -->
      <div v-if="!platform" class="flex items-start gap-3 p-4 rounded-lg bg-yellow-50 dark:bg-yellow-900/20 border border-yellow-200 dark:border-yellow-800">
        <svg class="w-5 h-5 text-yellow-500 flex-shrink-0 mt-0.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="1.5">
          <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v3.75m-9.303 3.376c-.866 1.5.217 3.374 1.948 3.374h14.71c1.73 0 2.813-1.874 1.948-3.374L13.949 3.378c-.866-1.5-3.032-1.5-3.898 0L2.697 16.126zM12 15.75h.007v.008H12v-.008z" />
        </svg>
        <div>
          <p class="text-sm font-medium text-yellow-800 dark:text-yellow-200">
            {{ t('keys.useKeyModal.noGroupTitle') }}
          </p>
          <p class="text-sm text-yellow-700 dark:text-yellow-300 mt-1">
            {{ t('keys.useKeyModal.noGroupDescription') }}
          </p>
        </div>
      </div>

      <!-- Platform-specific content -->
      <template v-else>
        <!-- Description -->
        <p class="text-sm text-gray-600 dark:text-gray-400">
          {{ platformDescription }}
        </p>

        <GuideTabs v-model="activeClientTab" :tabs="clientTabs" label="Client" />

        <!-- Codex Authentication Mode -->
        <div
          v-if="showCodexAuthMode"
          class="rounded-lg border border-gray-200 p-3 dark:border-dark-700"
        >
          <div class="mb-2">
            <p class="text-sm font-medium text-gray-900 dark:text-white">
              {{ t('keys.useKeyModal.openai.authModeTitle') }}
            </p>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('keys.useKeyModal.openai.authModeDescription') }}
            </p>
          </div>
          <div
            class="grid grid-cols-2 gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-700"
            role="radiogroup"
            :aria-label="t('keys.useKeyModal.openai.authModeTitle')"
            @keydown="navigateOptions"
          >
            <button
              v-for="mode in authModes"
              :key="mode.id"
              type="button"
              role="radio"
              :data-testid="'codex-auth-mode-' + mode.id"
              :aria-checked="codexAuthMode === mode.id"
              :tabindex="codexAuthMode === mode.id ? 0 : -1"
              class="su-button min-w-0 px-3 py-2 text-sm font-medium [overflow-wrap:anywhere]"
              :class="codexAuthMode === mode.id
                ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-800 dark:text-primary-300'
                : 'text-gray-600 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'"
              @click="codexAuthMode = mode.id"
            >
              {{ t(mode.label) }}
            </button>
          </div>
          <div
            v-if="codexAuthMode === 'api-key'"
            data-testid="codex-api-key-restart-notice"
            class="mt-3 flex items-start gap-2 border-l-2 border-amber-400 bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-800 dark:border-amber-500 dark:bg-amber-950/30 dark:text-amber-200"
          >
            <Icon name="exclamationCircle" size="sm" class="mt-0.5 flex-shrink-0" />
            <p>{{ t('keys.useKeyModal.openai.authModeApiKeyRestartNotice') }}</p>
          </div>
        </div>

        <GuideTabs v-if="currentTabs.length" v-model="activeTab" :tabs="currentTabs" label="Tabs" />
        <GuideFiles :files="currentFiles" />

        <section
          v-if="showCodexModelCatalog"
          data-testid="codex-model-catalog"
          class="overflow-hidden rounded-lg border border-gray-200 bg-gray-50 dark:border-dark-700 dark:bg-dark-800/50"
        >
          <div class="flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
            <div class="min-w-0">
              <h3 class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('keys.useKeyModal.codexModelCatalog.title') }}
              </h3>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('keys.useKeyModal.codexModelCatalog.description') }}
              </p>
              <p class="mt-1 break-all font-mono text-xs text-gray-700 dark:text-gray-300">
                {{ catalogLocation }}
              </p>
              <select
                v-model="catalogMode"
                data-testid="codex-model-catalog-mode"
                :aria-label="t('keys.useKeyModal.codexModelCatalog.mode')"
                class="input mt-2 text-sm"
              >
                <option value="remote" :disabled="oversized">{{ t('keys.useKeyModal.codexModelCatalog.remote') }}</option>
                <option value="file">{{ t('keys.useKeyModal.codexModelCatalog.local') }}</option>
              </select>
              <p v-if="oversized" class="mt-2 text-xs text-amber-700 dark:text-amber-300">
                {{ t('keys.useKeyModal.codexModelCatalog.oversized') }}
              </p>
            </div>
            <button
              v-if="catalogState === 'ready'"
              type="button"
              class="btn btn-primary min-h-9 flex-shrink-0 px-3 text-xs"
              @click="download"
            >
              <Icon name="download" size="sm" class="mr-1.5" />
              {{ t('keys.useKeyModal.codexModelCatalog.download') }}
            </button>
            <button
              v-else
              type="button"
              data-testid="codex-model-catalog-fetch"
              class="btn btn-primary min-h-9 flex-shrink-0 px-3 text-xs"
              :disabled="catalogState === 'loading' || !apiKey"
              @click="load"
            >
              <Icon
                name="refresh"
                size="sm"
                class="mr-1.5"
                :class="catalogState === 'loading' ? 'animate-spin' : ''"
              />
              {{ catalogState === 'error'
                ? t('keys.useKeyModal.codexModelCatalog.retry')
                : t('keys.useKeyModal.codexModelCatalog.fetch') }}
            </button>
          </div>
          <p
            v-if="catalogState === 'ready'"
            class="border-t border-gray-200 px-4 py-2 text-xs text-emerald-700 dark:border-dark-700 dark:text-emerald-300"
          >
            {{ t('keys.useKeyModal.codexModelCatalog.modelsCount', { count: manifest?.modelCount }) }}
          </p>
          <p
            v-else-if="catalogState === 'error'"
            class="border-t border-red-200 px-4 py-2 text-xs text-red-700 dark:border-red-900 dark:text-red-300"
          >
            {{ t('keys.useKeyModal.codexModelCatalog.errorDescription') }}
          </p>
        </section>

        <!-- Usage Note -->
        <div v-if="activeClientTab !== 'opencode'" class="flex items-start gap-3 p-3 rounded-lg bg-blue-50 dark:bg-blue-900/20 border border-blue-100 dark:border-blue-800">
          <Icon name="infoCircle" size="md" class="text-blue-500 flex-shrink-0 mt-0.5" />
          <p class="text-sm text-blue-700 dark:text-blue-300">
            {{ platformNote }}
          </p>
        </div>
      </template>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button
          type="button"
          @click="emit('close')"
          class="btn btn-secondary"
        >
          {{ t('common.close') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import GuideFiles from '@/features/sources/keys/guide/GuideFiles.vue'
import GuideTabs from '@/features/sources/keys/guide/GuideTabs.vue'
import { guideFiles } from '@/features/sources/keys/guide/files'
import { useCodexCatalog } from '@/features/sources/keys/guide/useCodexCatalog'
import { navigateOptions, useGuideTabs } from '@/features/sources/keys/guide/useGuideTabs'
import type { GroupPlatform } from '@/types'

interface Props {
  show: boolean
  apiKey: string
  baseUrl: string
  platform: GroupPlatform | null
  claudeCodeOnly?: boolean
  allowMessagesDispatch?: boolean
}

interface Emits {
  (e: 'close'): void
}

const props = defineProps<Props>()
const emit = defineEmits<Emits>()
const { t } = useI18n()
const {
  activeTab, activeClientTab, clientTabs, currentTabs, isCodex, platformDescription, platformNote
} = useGuideTabs(props)

const showCodexAuthMode = computed(() => props.platform === 'openai' && isCodex.value)
const authModes = [
  { id: 'legacy', label: 'keys.useKeyModal.openai.authModeLegacy' },
  { id: 'api-key', label: 'keys.useKeyModal.openai.authModeApiKey' }
] as const
const codexAuthMode = ref<'legacy' | 'api-key'>('api-key')
watch([() => props.show, () => props.platform, () => props.claudeCodeOnly], () => {
  codexAuthMode.value = 'api-key'
})

const showCodexModelCatalog = computed(() => props.show && isCodex.value)
const {
  mode: catalogMode, state: catalogState, location: catalogLocation,
  oversized, models, manifest, load, download
} = useCodexCatalog(props, showCodexModelCatalog, activeTab)

const currentFiles = computed(() => props.show && props.platform ? guideFiles({
  platform: props.platform,
  baseUrl: props.baseUrl || window.location.origin,
  apiKey: props.apiKey,
  shell: activeTab.value,
  client: activeClientTab.value,
  authMode: codexAuthMode.value,
  catalogMode: catalogMode.value,
  models: models.value,
  t
}) : [])
</script>
