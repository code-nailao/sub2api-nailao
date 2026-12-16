<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AccountOption from './AccountOption.vue'
import Icon from '@/components/icons/Icon.vue'
import TempUnschedRuleFields from './TempUnschedRuleFields.vue'
import type { TempUnschedRuleForm } from './useTempUnschedRules'
import { useFormRows } from './useFormRows'

const enabled = defineModel<boolean>('enabled', { required: true })
const rules = defineModel<TempUnschedRuleForm[]>('rules', { required: true })
const { keyFor, patchRow, removeRow } = useFormRows(rules)
const { t } = useI18n()

const tempUnschedPresets = computed(() => [
  {
    label: t('admin.accounts.tempUnschedulable.presets.overloadLabel'),
    rule: {
      error_code: 529,
      keywords: 'overloaded, too many',
      duration_minutes: 60,
      description: t('admin.accounts.tempUnschedulable.presets.overloadDesc'),
      scope: 'model' as const
    }
  },
  {
    label: t('admin.accounts.tempUnschedulable.presets.rateLimitLabel'),
    rule: {
      error_code: 429,
      keywords: 'rate limit, too many requests',
      duration_minutes: 10,
      description: t('admin.accounts.tempUnschedulable.presets.rateLimitDesc'),
      scope: 'model' as const
    }
  },
  {
    label: t('admin.accounts.tempUnschedulable.presets.unavailableLabel'),
    rule: {
      error_code: 503,
      keywords: 'unavailable, maintenance',
      duration_minutes: 30,
      description: t('admin.accounts.tempUnschedulable.presets.unavailableDesc'),
      scope: 'model' as const
    }
  }
])

function addRule(preset?: TempUnschedRuleForm) {
  const row: TempUnschedRuleForm = preset ? { ...preset } : {
    error_code: null, keywords: '', duration_minutes: 30, description: '', scope: 'model'
  }
  rules.value = [...rules.value, row]
}

function moveRule(index: number, direction: number) {
  const target = index + direction
  if (target < 0 || target >= rules.value.length) return
  const next = [...rules.value]
  const [moved] = next.splice(index, 1)
  next.splice(target, 0, moved)
  rules.value = next
}
</script>

<template>
  <AccountOption
    v-model="enabled"
    section
    class="space-y-4"
    :label="t('admin.accounts.tempUnschedulable.title')"
    :hint="t('admin.accounts.tempUnschedulable.hint')"
  >
    <div class="space-y-3">
      <div class="rounded-lg bg-blue-50 p-3 dark:bg-blue-900/20">
        <p class="text-xs text-blue-700 dark:text-blue-400">
          <Icon name="exclamationTriangle" size="sm" class="mr-1 inline" :stroke-width="2" />
          {{ t('admin.accounts.tempUnschedulable.notice') }}
        </p>
      </div>

      <div class="flex flex-wrap gap-2">
        <button
          v-for="preset in tempUnschedPresets"
          :key="preset.label"
          type="button"
          @click="addRule(preset.rule)"
          class="rounded-lg bg-gray-100 px-3 py-1.5 text-xs font-medium text-gray-600 transition-colors hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-300 dark:hover:bg-dark-500"
        >
          + {{ preset.label }}
        </button>
      </div>

      <div v-if="rules.length" class="space-y-3">
        <TempUnschedRuleFields
          v-for="(rule, index) in rules"
          :key="keyFor(rule)"
          :index="index"
          :total="rules.length"
          :error-code="rule.error_code"
          :duration="rule.duration_minutes"
          :keywords="rule.keywords"
          :description="rule.description"
          :scope="rule.scope"
          @update:error-code="patchRow(index, { error_code: $event })"
          @update:duration="patchRow(index, { duration_minutes: $event })"
          @update:keywords="patchRow(index, { keywords: $event })"
          @update:description="patchRow(index, { description: $event })"
          @update:scope="patchRow(index, { scope: $event })"
          @move="moveRule(index, $event)"
          @remove="removeRow(index)"
        />
      </div>

      <button
        type="button"
        class="w-full rounded-lg border-2 border-dashed border-gray-300 px-4 py-2 text-sm text-gray-600 transition-colors hover:border-gray-400 hover:text-gray-700 dark:border-dark-500 dark:text-gray-400 dark:hover:border-dark-400 dark:hover:text-gray-300"
        @click="addRule()"
      >
        <Icon name="plus" size="sm" :stroke-width="2" class="mr-1 inline" aria-hidden="true" />
        {{ t('admin.accounts.tempUnschedulable.addRule') }}
      </button>
    </div>
  </AccountOption>
</template>
