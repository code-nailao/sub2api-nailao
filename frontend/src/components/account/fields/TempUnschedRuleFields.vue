<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { TempUnschedulableScope } from '@/types'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ index: number; total: number }>()
const errorCode = defineModel<number | null>('errorCode', { required: true })
const duration = defineModel<number | null>('duration', { required: true })
const keywords = defineModel<string>('keywords', { required: true })
const description = defineModel<string>('description', { required: true })
const scope = defineModel<TempUnschedulableScope>('scope', { required: true })
const emit = defineEmits<{ move: [direction: 1 | -1]; remove: [] }>()
const { t } = useI18n()
const id = useId()
const tempUnschedScopeOptions = computed<Array<{ value: TempUnschedulableScope; label: string; description: string }>>(() => [
  {
    value: 'model',
    label: t('admin.accounts.tempUnschedulable.scopeModel'),
    description: t('admin.accounts.tempUnschedulable.scopeModelDesc')
  },
  {
    value: 'account',
    label: t('admin.accounts.tempUnschedulable.scopeAccount'),
    description: t('admin.accounts.tempUnschedulable.scopeAccountDesc')
  }
])
</script>

<template>
  <div class="rounded-lg border border-gray-200 p-3 dark:border-dark-600">
    <div class="mb-2 flex items-center justify-between">
      <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.tempUnschedulable.ruleIndex', { index: index + 1 }) }}
      </span>
      <div class="flex items-center gap-2">
        <button
          type="button"
          :disabled="index === 0"
          :aria-label="t('admin.settings.customMenu.moveUp')"
          @click="emit('move', -1)"
          class="rounded p-1 text-gray-400 transition-colors hover:text-gray-600 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:text-gray-200"
        >
          <Icon name="chevronUp" size="sm" :stroke-width="2" />
        </button>
        <button
          type="button"
          :disabled="index === total - 1"
          :aria-label="t('admin.settings.customMenu.moveDown')"
          @click="emit('move', 1)"
          class="rounded p-1 text-gray-400 transition-colors hover:text-gray-600 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:text-gray-200"
        >
          <Icon name="chevronDown" size="sm" :stroke-width="2" />
        </button>
        <button
          type="button"
          :aria-label="t('common.delete')"
          @click="emit('remove')"
          class="rounded p-1 text-red-500 transition-colors hover:text-red-600"
        >
          <Icon name="x" size="sm" :stroke-width="2" />
        </button>
      </div>
    </div>

    <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div>
        <label :for="`${id}-errorCode`" class="input-label">{{ t('admin.accounts.tempUnschedulable.errorCode') }}</label>
        <input
          :id="`${id}-errorCode`"
          v-model.number="errorCode"
          type="number"
          min="100"
          max="599"
          class="input"
          :placeholder="t('admin.accounts.tempUnschedulable.errorCodePlaceholder')"
        />
      </div>
      <div>
        <label :for="`${id}-duration`" class="input-label">{{ t('admin.accounts.tempUnschedulable.durationMinutes') }}</label>
        <input
          :id="`${id}-duration`"
          v-model.number="duration"
          type="number"
          min="1"
          class="input"
          :placeholder="t('admin.accounts.tempUnschedulable.durationPlaceholder')"
        />
      </div>
      <div class="sm:col-span-2">
        <label class="input-label">{{ t('admin.accounts.tempUnschedulable.scope') }}</label>
        <div
          class="grid grid-cols-1 gap-2 sm:grid-cols-2"
          role="radiogroup"
          :aria-label="t('admin.accounts.tempUnschedulable.scope')"
        >
          <button
            v-for="option in tempUnschedScopeOptions"
            :key="option.value"
            type="button"
            role="radio"
            :aria-checked="scope === option.value"
            :data-testid="`temp-unsched-scope-${option.value}`"
            @click="scope = option.value"
            :class="[
              'flex items-center gap-3 rounded-lg border-2 p-3 text-left transition-all',
              scope === option.value
                ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20'
                : 'border-gray-200 hover:border-gray-400 dark:border-dark-600 dark:hover:border-gray-600'
            ]"
          >
            <span
              :class="[
                'flex h-4 w-4 shrink-0 items-center justify-center rounded-full border-2',
                scope === option.value ? 'border-primary-500' : 'border-gray-300 dark:border-dark-500'
              ]"
            >
              <span v-if="scope === option.value" class="h-1.5 w-1.5 rounded-full bg-primary-500" />
            </span>
            <span>
              <span class="block text-sm font-medium text-gray-900 dark:text-white">{{ option.label }}</span>
              <span class="text-xs text-gray-500 dark:text-gray-400">{{ option.description }}</span>
            </span>
          </button>
        </div>
        <p class="input-hint">{{ t('admin.accounts.tempUnschedulable.scopeHint') }}</p>
      </div>
      <div class="sm:col-span-2">
        <label :for="`${id}-keywords`" class="input-label">{{ t('admin.accounts.tempUnschedulable.keywords') }}</label>
        <input
          :id="`${id}-keywords`"
          v-model="keywords"
          type="text"
          class="input"
          :placeholder="t('admin.accounts.tempUnschedulable.keywordsPlaceholder')"
        />
        <p class="input-hint">{{ t('admin.accounts.tempUnschedulable.keywordsHint') }}</p>
      </div>
      <div class="sm:col-span-2">
        <label :for="`${id}-description`" class="input-label">{{ t('admin.accounts.tempUnschedulable.description') }}</label>
        <input
          :id="`${id}-description`"
          v-model="description"
          type="text"
          class="input"
          :placeholder="t('admin.accounts.tempUnschedulable.descriptionPlaceholder')"
        />
      </div>
    </div>
  </div>
</template>
