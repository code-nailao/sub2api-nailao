<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { ModelMappingEntry } from '@/composables/useModelWhitelist'
import type { AccountPlatform } from '@/types'
import ModelWhitelistSelector from '../ModelWhitelistSelector.vue'
import ModelMappingEditor from './ModelMappingEditor.vue'

const props = defineProps<{
  platform: AccountPlatform
  kind: 'apikey' | 'oauth' | 'service_account' | 'bedrock'
  editing?: boolean
  disabledByPassthrough?: boolean
  accountId?: number
  unprefixedGrokOnly?: boolean
  syncCredentials?: InstanceType<typeof ModelWhitelistSelector>['$props']['syncCredentials']
}>()
const emit = defineEmits<{ 'upstream-synced': []; 'upstream-sync-finished': [] }>()
const mode = defineModel<'whitelist' | 'mapping'>('mode', { required: true })
const allowedModels = defineModel<string[]>('allowedModels', { required: true })
const mappings = defineModel<ModelMappingEntry[]>('mappings', { required: true })
const { t } = useI18n()
const selector = ref<InstanceType<typeof ModelWhitelistSelector> | null>(null)
defineExpose({ selector })

// An edit can have a sync in flight while the mapping tab is visible.
const keepSelector = computed(() => props.editing && (props.kind === 'oauth' || props.kind === 'apikey'))
const grok = computed(() => keepSelector.value && props.platform === 'grok')
const bedrock = computed(() => props.kind === 'bedrock')
const withIcons = computed(() => !grok.value && !bedrock.value && props.kind !== 'oauth')
const modes = [
  { value: 'whitelist', label: 'admin.accounts.modelWhitelist' },
  { value: 'mapping', label: 'admin.accounts.modelMapping' }
] as const

function tabClass(value: typeof mode.value) {
  if (grok.value) {
    if (value !== mode.value) return 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-gray-100'
    return value === 'whitelist'
      ? 'bg-white text-cyan-700 shadow-sm dark:bg-dark-800 dark:text-cyan-300'
      : 'bg-white text-purple-700 shadow-sm dark:bg-dark-800 dark:text-purple-300'
  }
  if (value !== mode.value) return 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
  return value === 'whitelist'
    ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
    : 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-400'
}
</script>

<template>
  <div
    class="border-t border-gray-200 pt-4 dark:border-dark-600"
    :data-testid="grok ? 'grok-model-settings' : undefined"
  >
    <label class="input-label">{{ t('admin.accounts.modelRestriction') }}</label>
    <div v-if="disabledByPassthrough" class="mb-3 rounded-lg bg-amber-50 p-3 dark:bg-amber-900/20">
      <p class="text-xs text-amber-700 dark:text-amber-400">
        {{ t('admin.accounts.openai.modelRestrictionDisabledByPassthrough') }}
      </p>
    </div>
    <template v-else>
      <div
        :data-testid="grok ? 'grok-model-mode-tabs' : undefined"
        :class="grok ? 'mb-4 flex gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-900' : 'mb-4 flex gap-2'"
      >
        <button
          v-for="tab in modes"
          :key="tab.value"
          type="button"
          :aria-pressed="grok ? mode === tab.value : undefined"
          :class="[
            grok ? 'rounded-lg px-3 py-2 text-sm' : 'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
            tabClass(tab.value)
          ]"
          @click="mode = tab.value"
        >
          <Icon
            v-if="withIcons"
            :name="tab.value === 'whitelist' ? 'checkCircle' : 'swap'"
            size="sm"
            :stroke-width="2"
            class="mr-1.5 inline"
            aria-hidden="true"
          />
          {{ t(tab.label) }}
        </button>
      </div>

      <slot v-if="grok" name="diagnostics" />
      <ModelWhitelistSelector
        v-if="keepSelector || mode === 'whitelist'"
        v-show="mode === 'whitelist'"
        ref="selector"
        v-model="allowedModels"
        :model-mappings="mappings"
        :platform="platform"
        :account-id="accountId"
        :sync-credentials="syncCredentials"
        :unprefixed-grok-only="unprefixedGrokOnly"
        :show-sync-button="!grok || !accountId"
        @upstream-synced="emit('upstream-synced')"
        @upstream-sync-finished="emit('upstream-sync-finished')"
      />
      <p v-if="mode === 'whitelist'" class="text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.selectedModels', { count: allowedModels.length }) }}
        <span v-if="!allowedModels.length && (!editing || !mappings.length)">
          {{ t('admin.accounts.supportsAllModels') }}
        </span>
      </p>
      <div
        v-else
        :class="{ 'space-y-3': bedrock }"
        :data-testid="grok ? 'grok-model-mapping-editor' : undefined"
      >
        <div v-if="!bedrock" :class="grok ? 'mb-3' : 'mb-3 rounded-lg bg-purple-50 p-3 dark:bg-purple-900/20'">
          <p :class="grok ? 'text-xs text-gray-500 dark:text-dark-400' : 'text-xs text-purple-700 dark:text-purple-400'">
            <Icon v-if="withIcons" name="infoCircle" size="sm" :stroke-width="2" class="mr-1 inline" aria-hidden="true" />
            {{ t('admin.accounts.mapRequestModels') }}
          </p>
        </div>
        <ModelMappingEditor
          v-model="mappings"
          :preset-platform="bedrock ? 'bedrock' : platform"
          :compact="bedrock"
          :grok="grok"
          :text-add-button="kind === 'oauth'"
          :allow-duplicate-presets="editing && bedrock"
        />
      </div>
    </template>
  </div>
</template>
