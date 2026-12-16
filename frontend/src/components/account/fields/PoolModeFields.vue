<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import AccountOption from './AccountOption.vue'
import { DEFAULT_POOL_MODE_RETRY_COUNT, DEFAULT_POOL_MODE_RETRY_STATUS_CODES, MAX_POOL_MODE_RETRY_COUNT } from './poolMode'

const enabled = defineModel<boolean>('enabled', { required: true })
const retryCount = defineModel<number | ''>('retryCount', { required: true })
const statusCodes = defineModel<string>('statusCodes', { required: true })
const { t } = useI18n()
const id = useId()
const defaultCodes = DEFAULT_POOL_MODE_RETRY_STATUS_CODES.join(', ')
</script>

<template>
  <AccountOption
    v-model="enabled"
    section
    :label="t('admin.accounts.poolMode')"
    :hint="t('admin.accounts.poolModeHint')"
  >
    <div class="rounded-lg bg-blue-50 p-3 dark:bg-blue-900/20">
      <p class="text-xs text-blue-700 dark:text-blue-400">
        <Icon name="exclamationCircle" size="sm" class="mr-1 inline" :stroke-width="2" />
        {{ t('admin.accounts.poolModeInfo') }}
      </p>
    </div>
    <div class="mt-3">
      <label :for="`${id}-count`" class="input-label">{{ t('admin.accounts.poolModeRetryCount') }}</label>
      <input
        :id="`${id}-count`"
        v-model.number="retryCount"
        type="number"
        min="0"
        :max="MAX_POOL_MODE_RETRY_COUNT"
        step="1"
        class="input"
      />
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.poolModeRetryCountHint', { default: DEFAULT_POOL_MODE_RETRY_COUNT, max: MAX_POOL_MODE_RETRY_COUNT }) }}
      </p>
    </div>
    <div class="mt-3">
      <label :for="`${id}-codes`" class="input-label">{{ t('admin.accounts.poolModeRetryStatusCodes') }}</label>
      <input :id="`${id}-codes`" v-model="statusCodes" type="text" class="input" :placeholder="defaultCodes" />
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.poolModeRetryStatusCodesHint', { default: defaultCodes }) }}
      </p>
    </div>
  </AccountOption>
</template>
