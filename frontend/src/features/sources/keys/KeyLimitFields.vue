<template>
  <div class="space-y-3">
    <div class="flex items-center justify-between">
      <span id="key-ip-label" class="input-label mb-0">{{ t('keys.ipRestriction') }}</span>
      <Toggle v-model="draft.enable_ip_restriction" aria-labelledby="key-ip-label" />
    </div>
    <div v-if="draft.enable_ip_restriction" class="space-y-4 pt-2">
      <div v-for="field in ipFields" :key="field.name">
        <label class="input-label" :for="field.name">{{ t(field.label) }}</label>
        <textarea
          :id="field.name"
          v-model="draft[field.name]"
          rows="3"
          class="input font-mono text-sm"
          :placeholder="t(field.placeholder)"
          :aria-describedby="field.name + '-hint'"
        />
        <p :id="field.name + '-hint'" class="input-hint">{{ t(field.hint) }}</p>
      </div>
    </div>
  </div>

  <div class="space-y-3">
    <label class="input-label" for="key-quota">{{ t('keys.quotaLimit') }}</label>
    <div class="space-y-4">
      <div>
        <div class="relative">
          <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
          <input
            id="key-quota"
            v-model.number="draft.quota"
            type="number"
            step="0.01"
            min="0"
            class="input pl-7"
            :placeholder="t('keys.quotaAmountPlaceholder')"
          />
        </div>
        <p class="input-hint">{{ t('keys.quotaAmountHint') }}</p>
      </div>

      <!-- Quota used display (only in edit mode) -->
      <div v-if="selectedKey && selectedKey.quota > 0">
        <label class="input-label">{{ t('keys.quotaUsed') }}</label>
        <div class="flex flex-wrap items-center gap-2">
          <div class="flex-1 rounded-lg bg-gray-100 px-3 py-2 dark:bg-dark-700">
            <span class="font-medium text-gray-900 dark:text-white">
              ${{ selectedKey.quota_used?.toFixed(4) || '0.0000' }}
            </span>
            <span class="mx-2 text-gray-400">/</span>
            <span class="text-gray-500 dark:text-gray-400">
              ${{ selectedKey.quota?.toFixed(2) || '0.00' }}
            </span>
          </div>
          <button
            type="button"
            :disabled="busy"
            @click="emit('resetQuota')"
            class="btn btn-secondary text-sm"
            :title="t('keys.resetQuotaUsed')"
          >
            {{ t('keys.reset') }}
          </button>
        </div>
      </div>
    </div>
  </div>

  <div class="space-y-3">
    <div class="flex items-center justify-between">
      <span id="key-rate-label" class="input-label mb-0">{{ t('keys.rateLimitSection') }}</span>
      <Toggle v-model="draft.enable_rate_limit" aria-labelledby="key-rate-label" />
    </div>
    <div v-if="draft.enable_rate_limit" class="space-y-4 pt-2">
      <p class="input-hint -mt-2">{{ t('keys.rateLimitHint') }}</p>
      <div v-for="{ limit, usage, label } in rateWindows" :key="limit">
        <label class="input-label" :for="limit">{{ t(`keys.rateLimit${label}`) }}</label>
        <div class="relative">
          <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
          <input
            :id="limit"
            v-model.number="draft[limit]"
            type="number"
            step="0.01"
            min="0"
            class="input pl-7"
            placeholder="0"
          />
        </div>
        <div v-if="selectedKey && selectedKey[limit] > 0" class="mt-2">
          <div class="rounded-lg bg-gray-100 px-3 py-2 text-sm dark:bg-dark-700">
            <span
              class="font-medium"
              :class="usageColor(selectedKey[usage], selectedKey[limit], 'text-gray-900 dark:text-white')"
            >
              ${{ selectedKey[usage]?.toFixed(4) || '0.0000' }}
            </span>
            <span class="mx-2 text-gray-400">/</span>
            <span class="text-gray-500 dark:text-gray-400">${{ selectedKey[limit].toFixed(2) }}</span>
          </div>
          <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
            <div
              class="h-full rounded-full transition-all"
              :class="progressColor(selectedKey[usage], selectedKey[limit], 'bg-green-500')"
              :style="{ width: percentage(selectedKey[usage], selectedKey[limit]) }"
            />
          </div>
        </div>
      </div>
      <button
        v-if="selectedKey && hasRateLimits(selectedKey)"
        type="button"
        class="btn btn-secondary text-sm"
        :disabled="busy"
        @click="emit('resetRate')"
      >
        {{ t('keys.resetRateLimitUsage') }}
      </button>
    </div>
  </div>

  <div class="space-y-3">
    <div class="flex items-center justify-between">
      <span id="key-expiry-label" class="input-label mb-0">{{ t('keys.expiration') }}</span>
      <Toggle v-model="draft.enable_expiration" aria-labelledby="key-expiry-label" />
    </div>
    <div v-if="draft.enable_expiration" class="space-y-4 pt-2">
      <div class="flex flex-wrap gap-2">
        <button
          v-for="preset in ['7', '30', '90', 'custom']"
          :key="preset"
          type="button"
          class="su-button rounded-lg px-3 py-1.5 text-sm"
          :aria-pressed="draft.expiration_preset === preset"
          :class="draft.expiration_preset === preset
            ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
            : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-400 dark:hover:bg-dark-600'"
          @click="setExpiration(preset)"
        >
          {{ preset === 'custom' ? t('keys.customDate') : t(selectedKey ? 'keys.extendDays' : 'keys.expiresInDays', { days: preset }) }}
        </button>
      </div>
      <div>
        <label class="input-label" for="key-expiration-date">{{ t('keys.expirationDate') }}</label>
        <input
          id="key-expiration-date"
          v-model="draft.expiration_date"
          type="datetime-local"
          class="input min-w-0 max-w-full"
          @input="draft.expiration_preset = 'custom'"
        />
        <p class="input-hint">{{ t('keys.expirationDateHint') }}</p>
      </div>
      <div v-if="selectedKey?.expires_at" class="text-sm">
        <span class="text-gray-500 dark:text-gray-400">{{ t('keys.currentExpiration') }}: </span>
        <span class="font-medium text-gray-900 dark:text-white">{{ formatDateTime(selectedKey.expires_at) }}</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import type { ApiKey } from '@/types'
import { formatDateTime } from '@/utils/format'
import { localDateTime, type KeyDraft } from './keyForm'
import { hasRateLimits, percentage, progressColor, rateWindows, usageColor } from './keyLimits'

const draft = defineModel<KeyDraft>({ required: true })
defineProps<{ selectedKey: ApiKey | null; busy: boolean }>()
const emit = defineEmits<{ resetQuota: []; resetRate: [] }>()
const { t } = useI18n()
const ipFields = [
  { name: 'ip_whitelist', label: 'keys.ipWhitelist', placeholder: 'keys.ipWhitelistPlaceholder', hint: 'keys.ipWhitelistHint' },
  { name: 'ip_blacklist', label: 'keys.ipBlacklist', placeholder: 'keys.ipBlacklistPlaceholder', hint: 'keys.ipBlacklistHint' }
] as const

function setExpiration(preset: string) {
  draft.value.expiration_preset = preset
  if (preset === 'custom') return
  const date = new Date()
  date.setDate(date.getDate() + Number(preset))
  draft.value.expiration_date = localDateTime(date)
}
</script>
