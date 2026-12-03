<template>
  <div>
    <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
      {{ t('payment.paymentMethod') }}
    </label>
    <div
      data-testid="payment-method-grid"
      class="space-y-3"
    >
      <div v-for="row in methodRows" :key="row.id" :data-testid="`payment-method-row-${row.id}`" :class="['grid gap-3', row.columns]">
        <button
          v-for="method in row.methods"
          :key="method.type"
          type="button"
          :title="methodLabel(method)"
          :disabled="!method.available"
          :class="[
            'relative flex h-[60px] min-w-0 flex-col items-center justify-center rounded-lg border px-1.5 transition-all sm:px-3',
            !method.available
              ? 'cursor-not-allowed border-gray-200 bg-gray-50 opacity-50 dark:border-dark-700 dark:bg-dark-800/50'
              : selected === method.type
                ? methodSelectedClass(method.type)
                : 'border-gray-300 bg-white text-gray-700 hover:border-gray-400 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:border-dark-500',
          ]"
          @click="method.available && emit('select', method.type)"
        >
          <span class="flex w-full min-w-0 items-center justify-center gap-1 sm:gap-2">
            <img :src="methodIcon(method.type)" :alt="methodLabel(method)" class="h-5 w-5 shrink-0 object-contain sm:h-8 sm:w-8" />
            <span class="flex min-w-0 flex-col items-start leading-none">
              <span data-testid="payment-method-label" class="block w-full truncate text-xs font-semibold sm:text-base">
                {{ methodLabel(method) }}
              </span>
              <span
                v-if="method.fee_rate > 0"
                data-testid="payment-method-fee"
                class="text-[10px] tracking-wide text-gray-500 dark:text-dark-400"
              >
                {{ t('payment.fee') }} {{ method.fee_rate }}%
              </span>
            </span>
          </span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { METHOD_ORDER, isBuiltInAlipayMethod, isBuiltInWxpayMethod } from './providerConfig'
import alipayIcon from '@/assets/icons/alipay.svg'
import wxpayIcon from '@/assets/icons/wxpay.svg'
import stripeIcon from '@/assets/icons/stripe.svg'
import airwallexIcon from '@/assets/icons/airwallex.svg'
import paymentIcon from '@/assets/icons/payment.svg'
import arbitrumIcon from '@/assets/icons/networks/arbitrum.png'
import bnbChainIcon from '@/assets/icons/networks/bnb-chain.png'
import tronIcon from '@/assets/icons/networks/tron.png'
import ethereumIcon from '@/assets/icons/networks/ethereum.png'

export interface PaymentMethodOption {
  type: string
  display_name?: string
  fee_rate: number
  available: boolean
}

const props = defineProps<{
  methods: PaymentMethodOption[]
  selected: string
}>()

const emit = defineEmits<{
  select: [type: string]
}>()

const { t } = useI18n()

const METHOD_ICONS: Record<string, string> = {
  alipay: alipayIcon,
  wxpay: wxpayIcon,
  stripe: stripeIcon,
  airwallex: airwallexIcon,
  credit_card: paymentIcon,
  usdt_arbitrum: arbitrumIcon,
  usdt_bsc: bnbChainIcon,
  usdt_bep20: bnbChainIcon,
  usdt_tron: tronIcon,
  usdt_trc20: tronIcon,
  usdt_ethereum: ethereumIcon,
  usdt_erc20: ethereumIcon,
}

const sortedMethods = computed(() => {
  const order: readonly string[] = METHOD_ORDER
  return [...props.methods].sort((a, b) => {
    const ai = order.indexOf(a.type)
    const bi = order.indexOf(b.type)
    return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi)
  })
})

// Group by stable method IDs, never by the administrator's display names.
const methodRows = computed(() => {
  const fiat = sortedMethods.value.filter(m => isBuiltInAlipayMethod(m.type) || isBuiltInWxpayMethod(m.type))
  const usdt = sortedMethods.value.filter(m => /^usdt(?:[_-]|$)/i.test(m.type))
  const other = sortedMethods.value.filter(m => !fiat.includes(m) && !usdt.includes(m))
  return [
    { id: 'fiat', methods: fiat, columns: fiat.length === 1 ? 'grid-cols-1' : 'grid-cols-2' },
    { id: 'usdt', methods: usdt, columns: usdt.length === 1 ? 'grid-cols-1' : 'grid-cols-2 xl:grid-cols-4' },
    { id: 'other', methods: other, columns: 'grid-cols-[repeat(auto-fit,minmax(min(100%,13rem),1fr))]' },
  ].filter(row => row.methods.length > 0)
})

function methodIcon(type: string): string {
  if (isBuiltInAlipayMethod(type)) return METHOD_ICONS.alipay
  if (isBuiltInWxpayMethod(type)) return METHOD_ICONS.wxpay
  if (type === 'airwallex') return METHOD_ICONS.airwallex
  return METHOD_ICONS[type] || paymentIcon
}

function methodLabel(method: PaymentMethodOption): string {
  return method.display_name || t(`payment.methods.${method.type}`, method.type)
}

function methodSelectedClass(type: string): string {
  if (isBuiltInAlipayMethod(type)) return 'border-[#02A9F1] bg-blue-50 text-gray-900 shadow-sm dark:bg-blue-950 dark:text-gray-100'
  if (isBuiltInWxpayMethod(type)) return 'border-[#09BB07] bg-green-50 text-gray-900 shadow-sm dark:bg-green-950 dark:text-gray-100'
  if (type === 'stripe') return 'border-[#676BE5] bg-indigo-50 text-gray-900 shadow-sm dark:bg-indigo-950 dark:text-gray-100'
  if (type === 'airwallex') return 'border-[#FF6B3D] bg-orange-50 text-gray-900 shadow-sm dark:border-[#FF8E3C] dark:bg-orange-950 dark:text-gray-100'
  return 'border-primary-500 bg-primary-50 text-gray-900 shadow-sm dark:bg-primary-950 dark:text-gray-100'
}
</script>
