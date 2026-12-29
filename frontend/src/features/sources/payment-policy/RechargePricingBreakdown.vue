<template>
  <dl :class="grid ? 'grid grid-cols-2 gap-4' : 'space-y-2'" data-testid="recharge-pricing-breakdown">
    <div
      v-for="line in lines"
      :key="line.key"
      :data-testid="`recharge-${line.key}-row`"
      :class="grid ? '' : 'flex justify-between gap-4'"
    >
      <dt :class="[grid ? 'text-xs' : '', 'text-gray-500 dark:text-gray-400']">{{ line.label }}</dt>
      <dd :class="[
        'font-medium',
        line.key === 'pay' && !estimateUSDTView ? 'font-bold text-primary-600 dark:text-primary-400' : 'text-gray-900 dark:text-white',
        grid ? 'text-sm' : 'text-right',
      ]">{{ line.value }}</dd>
    </div>
    <template v-if="estimateUSDTView">
      <div class="!mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-default pt-4" data-testid="recharge-usdt-pay">
        <dt class="flex items-center gap-2 font-semibold text-highlighted">
          {{ t('payment.rechargeQuote.usdt.estimatedPay') }}
          <span class="rounded-md bg-primary-50 px-1.5 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-500/10 dark:text-primary-300">{{ estimateUSDTView.network }}</span>
        </dt>
        <dd class="ml-auto text-right font-bold text-primary-600 [overflow-wrap:anywhere] dark:text-primary-400" aria-live="polite">
          <span class="text-xl tracking-tight sm:text-2xl">≈ {{ estimateUSDTView.amount }}</span> USDT
        </dd>
      </div>
      <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 text-xs leading-5 text-muted">
        <dt class="flex flex-wrap items-center gap-x-2">
          <a :href="estimateUSDTView.link" target="_blank" rel="noopener noreferrer"
            class="inline-flex items-center gap-1 font-medium text-primary-600 hover:underline dark:text-primary-400">
            {{ t('payment.rechargeQuote.usdt.provider') }}<Icon name="externalLink" size="xs" aria-hidden="true" />
          </a>
          <span aria-hidden="true">·</span>
          <time :datetime="estimateUSDTView.fetchedAt">{{ t('payment.rechargeQuote.usdt.fetched', { time: estimateUSDTView.time }) }}</time>
        </dt>
        <dd class="min-w-0 [overflow-wrap:anywhere]">{{ estimateUSDTView.notice }}</dd>
      </div>
    </template>
    <div v-else-if="preview" class="text-xs text-muted" role="status">
      <dt class="sr-only">{{ t('payment.rechargeQuote.usdt.reference') }}</dt>
      <dd>{{ t(preview.loading ? 'payment.rechargeQuote.usdt.loading' : 'payment.rechargeQuote.usdt.unavailable') }}</dd>
    </div>
  </dl>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { RechargePricing } from '@/types/payment'
import { formatPricingAmount, hasPositivePricingAmount } from './pricingDisplay'
import { estimateUSDT, type USDTPreview } from './useUSDTReference'
import { formatUSDTTransferNotice } from './transferNotice'

const props = defineProps<{ pricing: RechargePricing; estimate?: boolean; grid?: boolean; locale?: string; usdt?: USDTPreview }>()
const { t } = useI18n()

const preview = computed(() => props.estimate && !props.grid && props.pricing.currency === 'CNY' &&
  props.usdt?.method === props.pricing.payment_type ? props.usdt : undefined)

const estimateUSDTView = computed(() => {
  const ref = preview.value?.reference
  if (!ref || ref.payment_type !== props.pricing.payment_type) return null
  const amount = estimateUSDT(props.pricing.pay_amount, ref.rate)
  if (!amount) return null
  return {
    amount, rate: formatPricingAmount(ref.rate, 'CNY', props.locale),
    network: t(`payment.methods.${ref.payment_type}`).replace(/^USDT-/, ''),
    link: ref.source_url, fetchedAt: ref.fetched_at,
    notice: formatUSDTTransferNotice(ref.transfer_notice, ref.order_timeout_minutes) ||
      t('payment.rechargeQuote.usdt.deadline', { minutes: ref.order_timeout_minutes }),
    time: new Date(ref.fetched_at).toLocaleTimeString(props.locale, { hourCycle: 'h23', hour: '2-digit', minute: '2-digit', second: '2-digit' }),
  }
})

const lines = computed(() => {
  const price = props.pricing
  const payCurrency = (amount: string) => formatPricingAmount(amount, price.currency, props.locale)
  const credit = (amount: string) => formatPricingAmount(amount, 'USD', props.locale)
  const percent = price.benefit_percent
  const rows = [{ key: 'input', label: t('payment.amountLabel'), value: payCurrency(price.input_amount) }]
  if (price.benefit_mode === 'discount' && hasPositivePricingAmount(percent)) {
    rows.push({ key: 'discount', label: t('payment.rechargeQuote.discountedBase', { percent }), value: payCurrency(price.pay_base) })
  }
  if (hasPositivePricingAmount(price.fee_amount)) {
    rows.push({ key: 'fee', label: `${t('payment.fee')} (${price.fee_rate}%)`, value: payCurrency(price.fee_amount) })
  }
  if (price.benefit_mode === 'bonus' && hasPositivePricingAmount(price.bonus_amount)) {
    rows.push({ key: 'bonus', label: t('payment.rechargeBonus.amountLabelWithPercent', { percent }), value: `+${credit(price.bonus_amount)}` })
  }
  const usdt = estimateUSDTView.value
  if (!usdt || payCurrency(price.pay_amount) !== payCurrency(price.input_amount)) {
    rows.push({ key: 'pay', label: t('payment.actualPay'), value: payCurrency(price.pay_amount) })
  }
  if (usdt) {
    rows.push({ key: 'rate', label: t('payment.rechargeQuote.usdt.reference'), value: `1 USDT ≈ ${usdt.rate}` })
  }
  rows.push({
    key: 'credited', label: usdt ? t('payment.rechargeQuote.usdt.balance') : t(props.estimate ? 'payment.rechargeQuote.estimatedCredit' : 'payment.creditedBalance'),
    value: credit(price.credited_amount),
  })
  return rows
})
</script>
