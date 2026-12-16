<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { isValidWildcardPattern } from '@/composables/useModelWhitelist'

const props = defineProps<{ index: number; grok?: boolean; compact?: boolean; validateWildcards?: boolean }>()
const from = defineModel<string>('from', { required: true })
const to = defineModel<string>('to', { required: true })
const emit = defineEmits<{ remove: [] }>()
const { t } = useI18n()
const invalidSource = computed(() => props.validateWildcards && !isValidWildcardPattern(from.value))
const invalidTarget = computed(() => props.validateWildcards && to.value.includes('*'))
const inputClass = computed(() => props.grok ? 'input min-w-0 w-full font-mono text-xs' : 'input flex-1')
</script>

<template>
  <div
    :data-testid="grok ? 'grok-model-mapping-row' : undefined"
    :class="grok
      ? 'grid grid-cols-[minmax(0,1fr)_1rem_minmax(0,1.2fr)_2rem] items-center gap-1.5 sm:gap-2'
      : 'flex items-center gap-2'"
  >
    <input
      v-model="from"
      type="text"
      :aria-label="grok ? t('admin.accounts.grokModelDiagnostics.mappingFromAria', { index: index + 1 }) : undefined"
      :aria-invalid="invalidSource || undefined"
      :class="[inputClass, { 'border-red-500 dark:border-red-500': invalidSource }]"
      :placeholder="t(compact ? 'admin.accounts.fromModel' : 'admin.accounts.requestModel')"
    />
    <span v-if="compact" class="text-gray-400">→</span>
    <Icon v-else name="arrowRight" size="sm" :stroke-width="grok ? 1.5 : 2" aria-hidden="true" class="w-4 shrink-0 text-gray-400" />
    <input
      v-model="to"
      type="text"
      :aria-label="grok ? t('admin.accounts.grokModelDiagnostics.mappingTargetAria', { index: index + 1 }) : undefined"
      :aria-invalid="invalidTarget || undefined"
      :class="[inputClass, { 'border-red-500 dark:border-red-500': invalidTarget }]"
      :placeholder="t(compact ? 'admin.accounts.toModel' : 'admin.accounts.actualModel')"
    />
    <button
      type="button"
      :aria-label="grok ? t('admin.accounts.grokModelDiagnostics.removeMappingAria', { index: index + 1 }) : undefined"
      :title="grok ? undefined : t('common.delete')"
      :class="grok
        ? 'rounded-lg p-1.5 text-gray-500 hover:bg-gray-100 focus-visible:ring-2 focus-visible:ring-primary-500 dark:text-gray-400 dark:hover:bg-dark-700'
        : compact
          ? 'text-red-500 hover:text-red-700'
          : 'rounded-lg p-2 text-red-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20'"
      @click="emit('remove')"
    >
      <Icon name="trash" size="sm" :stroke-width="grok || compact ? 1.5 : 2" aria-hidden="true" />
    </button>
  </div>
  <p v-if="invalidSource" class="text-xs text-red-500">{{ t('admin.accounts.wildcardOnlyAtEnd') }}</p>
  <p v-if="invalidTarget" class="text-xs text-red-500">{{ t('admin.accounts.targetNoWildcard') }}</p>
</template>
