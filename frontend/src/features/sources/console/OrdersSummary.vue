<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore } from '@/stores'
import Icon from '@/components/icons/Icon.vue'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { formatHeaderMoney, isVoucherShop } from './navigation'
import { useTodayCost } from './todayCost'

const { t } = useI18n()
const app = useAppStore()
const auth = useAuthStore()
const settings = computed(() => app.cachedPublicSettings)
const recharge = computed(() => resolveFeatureFlag(settings.value, FeatureFlags.payment) && !settings.value?.payment_balance_disabled)
const balance = computed(() => auth.user?.balance)
const today = useTodayCost(() => auth.user?.id ?? 0, () => balance.value ?? 0, () => !auth.isSimpleMode)
const stores = computed(() => (settings.value?.custom_menu_items ?? [])
  .filter(isVoucherShop).sort((a, b) => a.sort_order - b.sort_order))
</script>

<template>
  <section class="space-y-3" aria-labelledby="spending-heading">
    <div class="flex items-center justify-between">
      <h2 id="spending-heading" class="font-semibold">{{ t('payment.orders.summary') }}</h2>
      <router-link v-if="!auth.isSimpleMode" to="/usage" class="flex items-center gap-1 text-sm text-gray-600 hover:underline dark:text-dark-300">
        {{ t('payment.orders.viewUsage') }}<Icon name="arrowRight" size="sm" />
      </router-link>
    </div>
    <div class="card p-4 sm:p-6">
      <div class="flex flex-wrap justify-between gap-3">
        <div>
          <p class="font-medium">{{ t('common.availableBalance') }}</p>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('payment.orders.balanceHint') }}</p>
        </div>
        <div class="ml-auto text-right tabular-nums">
          <p class="font-mono text-3xl font-semibold tracking-tight sm:text-4xl">{{ balance == null ? '—' : formatHeaderMoney(balance) }}</p>
          <p v-if="!auth.isSimpleMode" class="mt-1 text-[13px] text-gray-500 dark:text-dark-300">
            {{ t('nav.todayUsed') }} <span class="inline-block min-w-[10ch]">{{ today == null ? '—' : `$${today.toFixed(4)}` }}</span>
          </p>
        </div>
      </div>
      <div v-if="!auth.isSimpleMode" class="mt-5 border-t border-gray-200 pt-5 dark:border-dark-700">
        <h3 class="mb-2.5 text-[13px] text-gray-500 dark:text-dark-400">{{ t('payment.orders.recharge') }} / {{ t('nav.redeem') }}</h3>
        <div class="grid gap-2.5 sm:grid-cols-[repeat(auto-fit,minmax(205px,1fr))]">
          <router-link v-if="recharge" to="/purchase" class="fund-link">
            <span class="fund-icon bg-gray-200 text-gray-700 dark:bg-dark-700 dark:text-dark-100"><Icon name="creditCard" /></span>
            <span><strong>{{ t('payment.orders.recharge') }}</strong><small>{{ t('payment.orders.rechargeHint') }}</small></span>
            <Icon name="chevronRight" size="sm" />
          </router-link>
          <router-link v-for="shop in stores" :key="shop.id" :to="`/custom/${shop.id}`" class="fund-link">
            <span class="fund-icon bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-400"><Icon name="badge" /></span>
            <span><strong>{{ shop.label }}</strong><small>{{ t('payment.orders.voucherHint') }}</small></span>
            <Icon name="chevronRight" size="sm" />
          </router-link>
          <router-link to="/redeem" class="fund-link">
            <span class="fund-icon bg-violet-100 text-violet-700 dark:bg-violet-900/30 dark:text-violet-400"><Icon name="gift" /></span>
            <span><strong>{{ t('nav.redeem') }}</strong><small>{{ t('payment.orders.redeemHint') }}</small></span>
            <Icon name="chevronRight" size="sm" />
          </router-link>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.fund-link {
  @apply flex min-w-0 items-center gap-3 rounded-xl border border-gray-200 bg-gray-50 px-3 py-3.5 transition-colors hover:border-primary-400 dark:border-dark-700 dark:bg-dark-800 dark:hover:border-primary-500;
}
.fund-link strong { @apply block break-words text-sm font-medium; }
.fund-link small { @apply mt-0.5 block text-[13px] text-gray-500 dark:text-dark-400; }
.fund-link > svg { @apply ml-auto shrink-0 text-gray-500 dark:text-dark-400; }
.fund-icon { @apply flex h-9 w-9 shrink-0 items-center justify-center rounded-lg; }
</style>
