<template>
  <SourcesAdminListToolbar
    v-model:search="search"
    :search-placeholder="t('admin.channelMonitor.searchPlaceholder')"
    :loading="loading"
    @update:search="$emit('search-input')"
    @refresh="$emit('reload')"
  >
    <Select
      v-model="provider"
      :options="providerFilterOptions"
      :placeholder="t('admin.channelMonitor.allProviders')"
      :aria-label="t('admin.channelMonitor.allProviders')"
      class="min-w-0 flex-1 sm:w-44 sm:flex-none"
      @change="$emit('reload')"
    />
    <Select
      v-model="enabled"
      :options="enabledFilterOptions"
      :placeholder="t('admin.channelMonitor.enabledFilter')"
      :aria-label="t('admin.channelMonitor.enabledFilter')"
      class="min-w-0 flex-1 sm:w-40 sm:flex-none"
      @change="$emit('reload')"
    />
    <template #actions>
      <button
        @click="$emit('manage-templates')"
        class="btn btn-secondary"
        :title="t('admin.channelMonitor.template.manageButton')"
      >
        <Icon name="cog" size="md" class="mr-2" />
        {{ t('admin.channelMonitor.template.manageButton') }}
      </button>
      <button @click="$emit('sort')" :disabled="loading || sortLoading" class="btn btn-secondary">
        <Icon name="arrowsUpDown" size="md" class="mr-2" />
        {{ t('admin.channelMonitor.sortOrder') }}
      </button>
      <button @click="$emit('create')" class="btn btn-primary">
        <Icon name="plus" size="md" class="mr-2" />
        {{ t('admin.channelMonitor.createButton') }}
      </button>
    </template>
  </SourcesAdminListToolbar>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Provider } from '@/api/admin/channelMonitor'
import SourcesAdminListToolbar from '@/components/admin/SourcesAdminListToolbar.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  PROVIDER_OPENAI,
  PROVIDER_ANTHROPIC,
  PROVIDER_GEMINI,
  PROVIDER_GROK,
  PROVIDER_ANTIGRAVITY,
  PROVIDER_KIMI,
  PROVIDER_ZHIPU,
  PROVIDER_DEEPSEEK,
  PROVIDER_MINIMAX,
  PROVIDER_OPENCODE_GO,
  PROVIDER_OLLAMA_CLOUD,
} from '@/constants/channelMonitor'

defineProps<{
  loading: boolean
  sortLoading?: boolean
}>()

defineEmits<{
  (e: 'reload'): void
  (e: 'create'): void
  (e: 'sort'): void
  (e: 'manage-templates'): void
  (e: 'search-input'): void
}>()

const search = defineModel<string>('search', { required: true })
const provider = defineModel<Provider | ''>('provider', { required: true })
const enabled = defineModel<'' | 'true' | 'false'>('enabled', { required: true })

const { t } = useI18n()

const providerFilterOptions = computed(() => [
  { value: '', label: t('admin.channelMonitor.allProviders') },
  { value: PROVIDER_OPENAI, label: t('monitorCommon.providers.openai') },
  { value: PROVIDER_ANTHROPIC, label: t('monitorCommon.providers.anthropic') },
  { value: PROVIDER_GEMINI, label: t('monitorCommon.providers.gemini') },
  { value: PROVIDER_GROK, label: t('monitorCommon.providers.grok') },
  { value: PROVIDER_ANTIGRAVITY, label: t('monitorCommon.providers.antigravity') },
  { value: PROVIDER_KIMI, label: t('monitorCommon.providers.kimi') },
  { value: PROVIDER_ZHIPU, label: t('monitorCommon.providers.zhipu') },
  { value: PROVIDER_DEEPSEEK, label: t('monitorCommon.providers.deepseek') },
  { value: PROVIDER_MINIMAX, label: t('monitorCommon.providers.minimax') },
  { value: PROVIDER_OPENCODE_GO, label: t('monitorCommon.providers.opencode_go') },
  { value: PROVIDER_OLLAMA_CLOUD, label: t('monitorCommon.providers.ollama_cloud') },
])

const enabledFilterOptions = computed(() => [
  { value: '', label: t('admin.channelMonitor.allStatus') },
  { value: 'true', label: t('admin.channelMonitor.onlyEnabled') },
  { value: 'false', label: t('admin.channelMonitor.onlyDisabled') },
])
</script>
