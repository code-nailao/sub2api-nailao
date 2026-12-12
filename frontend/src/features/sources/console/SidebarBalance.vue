<script setup lang="ts">
import { watch, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useEventListener } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'
import { formatHeaderMoney } from './navigation'
import { readTodayCost } from './todayCost'

const props = defineProps<{ userId: number; balance: number; frozen: number; recharge: boolean; usage: boolean }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const { t } = useI18n()
const today = ref<number>()
const visible = ref(!document.hidden)
const day = ref(new Date().toDateString())
useEventListener(document, 'visibilitychange', () => { visible.value = !document.hidden })
watch(() => [props.userId, props.balance, props.usage, visible.value, day.value], (_, __, onCleanup) => {
  today.value = undefined
  if (!props.usage || !props.userId || !visible.value) return
  let current = true
  const midnight = new Date()
  midnight.setHours(24, 0, 0, 0)
  const timer = window.setTimeout(() => { day.value = new Date().toDateString() }, midnight.getTime() - Date.now() + 100)
  onCleanup(() => {
    current = false
    window.clearTimeout(timer)
  })
  void readTodayCost(props.userId, props.balance).then(value => {
    if (current) today.value = value
  })
}, { immediate: true })
</script>

<template>
  <div class="console-account">
    <dl class="console-balance">
      <dt>{{ t(frozen > 0 ? 'common.availableBalance' : 'common.balance') }}</dt><dd>{{ formatHeaderMoney(balance) }}</dd>
      <template v-if="usage">
        <dt>{{ t('nav.todayUsed') }}</dt><dd>{{ today === undefined ? '—' : formatHeaderMoney(today) }}</dd>
      </template>
      <template v-if="frozen > 0">
        <dt>{{ t('common.frozenBalance') }}</dt><dd>{{ formatHeaderMoney(frozen) }}</dd>
        <dt>{{ t('common.totalBalance') }}</dt><dd>{{ formatHeaderMoney(balance + frozen) }}</dd>
      </template>
    </dl>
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
  </div>
</template>
