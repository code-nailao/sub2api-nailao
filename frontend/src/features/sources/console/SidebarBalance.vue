<script lang="ts">
// A route change remounts AppLayout. Keep the timing, never the amounts.
let lastActivation = -Infinity
let arrivalShown = false

function isSiteEntry() {
  const navigation = performance.getEntriesByType?.('navigation')[0] as PerformanceNavigationTiming | undefined
  if (navigation && navigation.type !== 'navigate') return false
  return !document.referrer || new URL(document.referrer).origin !== location.origin
}
</script>

<script setup lang="ts">
import { ref } from 'vue'
import { useIntersectionObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { formatHeaderMoney } from './navigation'
import { useTodayCost } from './todayCost'

const props = defineProps<{ userId: number; balance: number; frozen: number; orders: boolean; usage: boolean; recharge: boolean }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const { t } = useI18n()
const today = useTodayCost(() => props.userId, () => props.balance, () => props.usage)
const start = performance.now()
const phase = `${-start}ms`
const feedbackDuration = 760
const press = ref(0)
const elapsed = ref(start - lastActivation)
const halo = ref<HTMLElement>()
const arriving = ref(false)

// The sidebar is already mounted off screen on phones. Wait for the first
// visible balance, once per document, even if the layout remounts on every route.
if (!arrivalShown && isSiteEntry()) {
  const { stop } = useIntersectionObserver(halo, entries => {
    if (!entries.some(entry => entry.isIntersecting && entry.intersectionRatio >= .75)) return
    stop()
    if (arrivalShown) return
    arrivalShown = true
    arriving.value = !window.matchMedia('(prefers-reduced-motion: reduce)').matches
  }, { threshold: .75 })
}

function activate() {
  if (!props.orders) return
  arrivalShown = true
  lastActivation = performance.now()
  arriving.value = false
  press.value++
  elapsed.value = 0
  emit('navigate', '/orders')
}
</script>

<template>
  <component
    :is="orders ? 'router-link' : 'div'"
    v-bind="orders ? { to: '/orders', title: t('nav.myOrders') } : {}"
    class="console-balance"
    :class="{ 'balance-feedback': orders && elapsed < feedbackDuration }"
    :style="elapsed < feedbackDuration ? { '--pulse-duration': `${feedbackDuration}ms`, '--pulse-delay': `${-elapsed}ms` } : undefined"
    @click="activate"
  >
    <span v-if="orders" class="sr-only">{{ t('nav.myOrders') }}</span>
    <span v-if="orders" ref="halo" class="balance-halo" aria-hidden="true" :style="{ '--breath-delay': phase }" />
    <span v-if="orders && arriving" class="balance-welcome" aria-hidden="true"
      @animationend="arriving = false" @animationcancel="arriving = false" />
    <span v-if="orders && elapsed < feedbackDuration" :key="press" class="balance-flash" aria-hidden="true"
      @animationend.self="elapsed = feedbackDuration" @animationcancel.self="elapsed = feedbackDuration" />
    <span v-if="orders" class="balance-trail" aria-hidden="true" :style="{ '--orbit-delay': phase }" />
    <dl>
      <dt>{{ t(frozen > 0 ? 'common.availableBalance' : 'common.balance') }}</dt><dd>{{ formatHeaderMoney(balance) }}</dd>
      <template v-if="usage">
        <dt>{{ t('nav.todayUsed') }}</dt><dd>{{ today === undefined ? '—' : formatHeaderMoney(today) }}</dd>
      </template>
      <template v-if="frozen > 0">
        <dt>{{ t('common.frozenBalance') }}</dt><dd>{{ formatHeaderMoney(frozen) }}</dd>
        <dt>{{ t('common.totalBalance') }}</dt><dd>{{ formatHeaderMoney(balance + frozen) }}</dd>
      </template>
    </dl>
  </component>
  <div v-if="recharge || usage" class="console-shortcuts">
    <router-link v-if="recharge" to="/purchase" class="btn shortcut-recharge" @click="emit('navigate', '/purchase')">
      <Icon name="dollar" size="sm" :stroke-width="2" />{{ t('nav.recharge') }}
    </router-link>
    <router-link v-if="usage" to="/usage" class="btn shortcut-usage" @click="emit('navigate', '/usage')">
      <svg aria-hidden="true" class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <path d="M3 3v16a2 2 0 0 0 2 2h16M7 13l4-5 4 4 6-7" />
      </svg>{{ t('keys.usage') }}
    </router-link>
  </div>
</template>
