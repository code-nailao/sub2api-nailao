<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { PaymentOrder } from '@/types/payment'
import { formatDateTime } from '@/utils/format'
import { currencySymbol, formatPaymentAmount } from '@/components/payment/currency'
import OrderStatusBadge from '@/components/payment/OrderStatusBadge.vue'
import { formatHeaderMoney } from './navigation'

const { t, locale } = useI18n()
defineProps<{ orders: PaymentOrder[]; loading: boolean; failed: boolean }>()
</script>

<template>
  <div :aria-busy="loading" data-test="payment-history">
    <p v-if="loading && !orders.length" class="record-message">{{ t('common.loading') }}</p>
    <p v-else-if="failed" role="alert" class="record-message">{{ t('payment.orders.loadError') }}</p>
    <p v-else-if="!orders.length" class="record-message">{{ t('payment.orders.empty') }}</p>
    <ul v-else>
      <li v-for="row in orders" :key="row.id" class="record-row">
        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-2 text-sm font-medium">
            {{ t('payment.methods.' + row.payment_type, row.payment_type) }}
            <span v-if="row.order_type === 'subscription'">{{ t('nav.subscribe') }}</span>
            <OrderStatusBadge :status="row.status" />
            <slot name="actions" :row="row" />
          </div>
          <p class="record-meta">
            <span class="font-mono">#{{ row.id }}</span>
            <span v-if="row.out_trade_no" class="break-all font-mono">{{ row.out_trade_no }}</span>
            <time>{{ formatDateTime(row.created_at) }}</time>
          </p>
        </div>
        <div class="max-w-[44%] space-y-1 break-words text-right tabular-nums">
          <div class="text-sm font-semibold">
            <span class="sr-only">{{ t('payment.orders.paymentLabel') }}</span>
            {{ formatPaymentAmount(row.pay_amount, row.currency, locale) }}
          </div>
          <p v-if="row.order_type !== 'subscription'" class="text-[13px] text-gray-500 dark:text-dark-400">
            {{ t(row.status === 'COMPLETED' ? 'payment.orders.creditedAmount' : 'payment.orders.orderValue') }} {{ formatHeaderMoney(row.amount) }}
            <span v-if="row.bonus_amount && row.bonus_amount > 0">{{ t('payment.orders.bonusIncluded', { amount: currencySymbol('USD') + row.bonus_amount.toFixed(2) }) }}</span>
          </p>
          <p v-if="row.fee_rate > 0" class="text-xs text-gray-500 dark:text-dark-400">{{ t('payment.orders.fee') }} {{ row.fee_rate }}%</p>
        </div>
      </li>
    </ul>
  </div>
</template>
