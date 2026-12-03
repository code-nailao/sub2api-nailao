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
        line.key === 'pay' ? 'font-bold text-primary-600 dark:text-primary-400' : 'text-gray-900 dark:text-white',
        grid ? 'text-sm' : 'text-right',
      ]">{{ line.value }}</dd>
    </div>
  </dl>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RechargePricing } from '@/types/payment'
import { formatPricingAmount, hasPositivePricingAmount } from './pricingDisplay'

const props = defineProps<{ pricing: RechargePricing; estimate?: boolean; grid?: boolean; locale?: string }>()
const { t } = useI18n()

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
  rows.push({ key: 'pay', label: t('payment.actualPay'), value: payCurrency(price.pay_amount) })
  rows.push({
    key: 'credited', label: t(props.estimate ? 'payment.rechargeQuote.estimatedCredit' : 'payment.creditedBalance'),
    value: credit(price.credited_amount),
  })
  return rows
})
</script>
