<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { commonErrorCodes } from '@/composables/useModelWhitelist'
import { useAppStore } from '@/stores/app'
import AccountOption from './AccountOption.vue'

const enabled = defineModel<boolean>('enabled', { required: true })
const codes = defineModel<number[]>('codes', { required: true })
const input = defineModel<number | '' | null>('input', { required: true })
const { t } = useI18n()
const appStore = useAppStore()
const sortedCodes = computed(() => [...codes.value].sort((a, b) => a - b))

function add(code: number) {
  if (code === 429 && !confirm(t('admin.accounts.customErrorCodes429Warning'))) return false
  if (code === 529 && !confirm(t('admin.accounts.customErrorCodes529Warning'))) return false
  codes.value = [...codes.value, code]
  return true
}

function remove(code: number) {
  const index = codes.value.indexOf(code)
  codes.value = codes.value.filter((_, i) => i !== index)
}

function toggle(code: number) {
  if (codes.value.includes(code)) remove(code)
  else add(code)
}

function addManualCode() {
  const code = input.value
  if (!code || code < 100 || code > 599) {
    appStore.showError(t('admin.accounts.invalidErrorCode'))
    return
  }
  if (codes.value.includes(code)) {
    appStore.showInfo(t('admin.accounts.errorCodeExists'))
    return
  }
  if (add(code)) input.value = null
}
</script>

<template>
  <AccountOption
    v-model="enabled"
    section
    :label="t('admin.accounts.customErrorCodes')"
    :hint="t('admin.accounts.customErrorCodesHint')"
  >
    <div class="space-y-3">
      <div class="rounded-lg bg-amber-50 p-3 dark:bg-amber-900/20">
        <p class="text-xs text-amber-700 dark:text-amber-400">
          <Icon name="exclamationTriangle" size="sm" class="mr-1 inline" :stroke-width="2" />
          {{ t('admin.accounts.customErrorCodesWarning') }}
        </p>
      </div>

      <div class="flex flex-wrap gap-2">
        <button
          v-for="code in commonErrorCodes"
          :key="code.value"
          type="button"
          :aria-pressed="codes.includes(code.value)"
          :class="[
            'rounded-lg px-3 py-1.5 text-sm font-medium transition-colors',
            codes.includes(code.value)
              ? 'bg-red-100 text-red-700 ring-1 ring-red-500 dark:bg-red-900/30 dark:text-red-400'
              : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
          ]"
          @click="toggle(code.value)"
        >
          {{ code.value }} {{ code.label }}
        </button>
      </div>

      <div class="flex items-center gap-2">
        <input
          v-model.number="input"
          type="number"
          min="100"
          max="599"
          class="input flex-1"
          :placeholder="t('admin.accounts.enterErrorCode')"
          :aria-label="t('admin.accounts.enterErrorCode')"
          @keydown.enter.prevent
          @keyup.enter="addManualCode"
        />
        <button type="button" :aria-label="t('common.add')" class="btn btn-secondary px-3" @click="addManualCode">
          <Icon name="plus" size="sm" :stroke-width="2" aria-hidden="true" />
        </button>
      </div>

      <div class="flex flex-wrap gap-1.5">
        <span
          v-for="code in sortedCodes"
          :key="code"
          class="inline-flex items-center gap-1 rounded-full bg-red-100 px-2.5 py-0.5 text-sm font-medium text-red-700 dark:bg-red-900/30 dark:text-red-400"
        >
          {{ code }}
          <button
            type="button"
            :aria-label="`${t('common.delete')} ${code}`"
            class="hover:text-red-900 dark:hover:text-red-300"
            @click="remove(code)"
          >
            <Icon name="x" size="sm" :stroke-width="2" />
          </button>
        </span>
        <span v-if="codes.length === 0" class="text-xs text-gray-400">
          {{ t('admin.accounts.noneSelectedUsesDefault') }}
        </span>
      </div>
    </div>
  </AccountOption>
</template>
