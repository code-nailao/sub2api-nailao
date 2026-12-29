<template>
  <div>
    <label for="usdt-transfer-notice" class="input-label">{{ t('admin.settings.payment.usdtTransferNotice') }}</label>
    <input
      id="usdt-transfer-notice"
      v-model="notice"
      class="input"
      type="text"
      maxlength="200"
      :placeholder="t('payment.rechargeQuote.usdt.deadline', { minutes: minutesToken })"
      :aria-invalid="!valid"
      aria-describedby="usdt-notice-help"
    />
    <p id="usdt-notice-help" class="mt-1.5 text-xs leading-5" :class="valid ? 'text-muted' : 'text-red-600 dark:text-red-400'">
      {{ t(valid ? 'admin.settings.payment.usdtTransferNoticeHint' : 'admin.settings.payment.usdtTransferNoticeInvalid', { token: minutesToken }) }}
    </p>
    <div v-if="valid && minutes > 0" class="mt-2 flex items-baseline gap-3 rounded-lg bg-muted px-3 py-2 text-sm">
      <span class="shrink-0 text-xs text-muted">{{ t('admin.settings.payment.preview') }}</span>
      <span class="min-w-0 text-default [overflow-wrap:anywhere]" data-testid="usdt-notice-preview">{{ preview }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatUSDTTransferNotice, minutesToken, validUSDTTransferNotice } from './transferNotice'

const props = defineProps<{ minutes: number }>()
const notice = defineModel<string>({ required: true })
const { t } = useI18n()
const valid = computed(() => validUSDTTransferNotice(notice.value))
const preview = computed(() => formatUSDTTransferNotice(notice.value, props.minutes) ||
  t('payment.rechargeQuote.usdt.deadline', { minutes: props.minutes }))
</script>
