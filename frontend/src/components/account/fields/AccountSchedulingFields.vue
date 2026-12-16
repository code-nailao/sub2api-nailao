<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { formatDateTimeLocalInput, getBrowserTimeZone, parseDateTimeLocalInput } from '@/utils/format'
import { getAccountExpiryTimestamp } from '../accountExpiry'

defineProps<{ showRateSync?: boolean; rateSync?: boolean }>()
const emit = defineEmits<{ 'update:rateSync': [enabled: boolean] }>()
const concurrency = defineModel<number>('concurrency', { required: true })
const loadFactor = defineModel<number | null>('loadFactor', { required: true })
const priority = defineModel<number>('priority', { required: true })
const rateMultiplier = defineModel<number>('rateMultiplier', { required: true })
const expiresAt = defineModel<number | null>('expiresAt', { required: true })

const { t } = useI18n()
const id = useId()
const browserTimeZone = getBrowserTimeZone()
const expiresAtInput = computed({
  get: () => formatDateTimeLocalInput(expiresAt.value),
  set: (value: string) => { expiresAt.value = parseDateTimeLocalInput(value) }
})

// Normalize the input event itself. Reading a model prop here would use the previous keystroke.
function setConcurrency(event: Event) {
  const input = event.target as HTMLInputElement
  const next = Math.max(1, input.valueAsNumber || 1)
  if (input.valueAsNumber !== next) input.value = String(next)
  concurrency.value = next
}

function setLoadFactor(event: Event) {
  const input = event.target as HTMLInputElement
  const next = input.valueAsNumber >= 1 ? input.valueAsNumber : null
  if (next === null) input.value = ''
  loadFactor.value = next
}
</script>

<template>
  <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
    <div>
      <label :for="`${id}-concurrency`" class="input-label">{{ t('admin.accounts.concurrency') }}</label>
      <input
        :id="`${id}-concurrency`"
        :value="concurrency"
        type="number"
        min="1"
        class="input"
        @input="setConcurrency"
      />
    </div>
    <div>
      <label :for="`${id}-load`" class="input-label">{{ t('admin.accounts.loadFactor') }}</label>
      <input
        :id="`${id}-load`"
        :value="loadFactor"
        type="number"
        min="1"
        class="input"
        :placeholder="String(concurrency || 1)"
        @input="setLoadFactor"
      />
      <p class="input-hint">{{ t('admin.accounts.loadFactorHint') }}</p>
    </div>
    <div>
      <label :for="`${id}-priority`" class="input-label">{{ t('admin.accounts.priority') }}</label>
      <input
        :id="`${id}-priority`"
        v-model.number="priority"
        type="number"
        min="1"
        class="input"
        data-tour="account-form-priority"
      />
      <p class="input-hint">{{ t('admin.accounts.priorityHint') }}</p>
    </div>
    <div>
      <label :for="`${id}-rate`" class="input-label">{{ t('admin.accounts.billingRateMultiplier') }}</label>
      <input
        :id="`${id}-rate`"
        v-model.number="rateMultiplier"
        type="number"
        min="0"
        step="0.001"
        class="input disabled:cursor-not-allowed disabled:opacity-60"
        data-testid="account-rate-multiplier"
        :disabled="rateSync"
      />
      <p class="input-hint">
        {{ t(rateSync ? 'admin.accounts.upstreamBilling.syncRateManagedHint' : 'admin.accounts.billingRateMultiplierHint') }}
      </p>
      <div v-if="showRateSync" class="mt-3 flex items-center justify-between gap-3">
        <div class="min-w-0">
          <p class="text-xs font-medium text-gray-700 dark:text-gray-200">
            {{ t('admin.accounts.upstreamBilling.syncRate') }}
          </p>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.upstreamBilling.syncRateHint') }}
          </p>
        </div>
        <Toggle
          :model-value="!!rateSync"
          data-testid="upstream-billing-rate-sync"
          :aria-label="t('admin.accounts.upstreamBilling.syncRate')"
          @update:model-value="emit('update:rateSync', $event)"
        />
      </div>
    </div>
  </div>
  <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
    <label :for="`${id}-expiry`" class="input-label">{{ t('admin.accounts.expiresAt') }}</label>
    <input :id="`${id}-expiry`" v-model="expiresAtInput" type="datetime-local" class="input" />
    <div class="mt-2 flex gap-2">
      <button type="button" class="btn btn-secondary btn-sm" @click="expiresAt = getAccountExpiryTimestamp(1)">
        {{ t('payment.oneMonth') }}
      </button>
      <button type="button" class="btn btn-secondary btn-sm" @click="expiresAt = getAccountExpiryTimestamp(12)">
        {{ t('payment.oneYear') }}
      </button>
    </div>
    <p class="input-hint">
      {{ t('admin.accounts.expiresAtHint') }}
      {{ t('admin.accounts.expiresAtTimezoneHint', { timezone: browserTimeZone }) }}
    </p>
  </div>
</template>
