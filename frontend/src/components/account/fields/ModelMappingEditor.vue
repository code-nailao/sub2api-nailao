<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { getPresetMappingsByPlatform, type ModelMappingEntry } from '@/composables/useModelWhitelist'
import { useAppStore } from '@/stores/app'
import ModelMappingRow from './ModelMappingRow.vue'
import { useFormRows } from './useFormRows'

const props = defineProps<{
  presetPlatform?: string
  compact?: boolean
  grok?: boolean
  textAddButton?: boolean
  allowDuplicatePresets?: boolean
}>()
const mappings = defineModel<ModelMappingEntry[]>({ required: true })
const { keyFor, patchRow, removeRow } = useFormRows(mappings)
const { t } = useI18n()
const appStore = useAppStore()
const presets = computed(() => props.presetPlatform ? getPresetMappingsByPlatform(props.presetPlatform) : [])
const validateWildcards = computed(() => props.presetPlatform === 'antigravity')

function addMapping(preset?: ModelMappingEntry) {
  if (preset && !props.allowDuplicatePresets && mappings.value.some(row => row.from === preset.from)) {
    appStore.showInfo(t('admin.accounts.mappingExists', { model: preset.from }))
    return
  }
  mappings.value = [...mappings.value, { from: preset?.from ?? '', to: preset?.to ?? '' }]
}
</script>

<template>
  <div
    v-if="grok"
    class="mb-1.5 grid grid-cols-[minmax(0,1fr)_1rem_minmax(0,1.2fr)_2rem] gap-1.5 text-xs text-gray-500 dark:text-dark-400 sm:gap-2"
  >
    <span>{{ t('admin.accounts.grokModelDiagnostics.requestColumn') }}</span>
    <span></span>
    <span>{{ t('admin.accounts.grokModelDiagnostics.targetColumn') }}</span>
  </div>
  <div v-if="mappings.length" :class="presetPlatform === 'bedrock' ? 'space-y-3' : 'mb-3 space-y-2'">
    <div v-for="(mapping, index) in mappings" :key="keyFor(mapping)" :class="{ 'space-y-1': validateWildcards }">
      <ModelMappingRow
        :index="index"
        :from="mapping.from"
        :to="mapping.to"
        :grok="grok"
        :compact="compact"
        :validate-wildcards="validateWildcards"
        @update:from="patchRow(index, { from: $event })"
        @update:to="patchRow(index, { to: $event })"
        @remove="removeRow(index)"
      />
    </div>
  </div>
  <button
    type="button"
    :data-testid="grok ? 'grok-model-mapping-add' : undefined"
    :class="grok
      ? 'mb-3 inline-flex items-center gap-1 py-2 text-xs text-primary-700 dark:text-primary-300'
      : compact
        ? 'btn btn-secondary text-sm'
        : 'mb-3 w-full rounded-lg border-2 border-dashed border-gray-300 px-4 py-2 text-gray-600 transition-colors hover:border-gray-400 hover:text-gray-700 dark:border-dark-500 dark:text-gray-400 dark:hover:border-dark-400 dark:hover:text-gray-300'"
    @click="addMapping()"
  >
    <template v-if="textAddButton || compact">+ </template>
    <Icon v-else name="plus" size="sm" :stroke-width="2" class="mr-1 inline" aria-hidden="true" />
    {{ t('admin.accounts.addMapping') }}
  </button>
  <div v-if="presetPlatform" class="flex flex-wrap gap-2">
    <button
      v-for="preset in presets"
      :key="presetPlatform === 'bedrock' ? preset.from : preset.label"
      type="button"
      :class="['rounded-lg px-3 py-1 text-xs transition-colors', preset.color]"
      @click="addMapping(preset)"
    >
      + {{ preset.label }}
    </button>
  </div>
</template>
