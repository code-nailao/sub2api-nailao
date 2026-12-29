<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import apiClient from '@/api/client'
import { Icon } from '@/components/icons'

interface Forecast {
  enabled: boolean
  threshold_type: 'fixed' | 'percentage'
  threshold: number
  balance: number
  total_recharged: number
  effective_threshold: number | null
  rate_10m: number
  rate_60m: number
  coverage_minutes: number
  status: 'reserved' | 'incomplete' | 'idle' | 'insufficient' | 'unavailable' | 'ready' | 'exhausted'
  minutes: number | null
  tier: number
  as_of: string
}
const { t: copyText } = useI18n({ useScope: 'local', messages: {
  zh: {
    title: '余额与消耗预警', enabled: '站内提醒', balance: '可用余额', eta: '预计剩余可用',
    reserved: '有冻结余额，暂停估算', incomplete: '采样不完整', coverage: '近 60 分钟已核对 {n} 分钟。数据不足时暂停时间预测，金额提醒仍按实际余额判断。', idle: '近期无消耗', insufficient: '样本不足', unavailable: '暂时无法估算', exhausted: '余额已耗尽',
    minutes: '{n} 分钟', hours: '{n} 小时', rate: '近 {n} 分钟', unit: ' / 分钟', refresh: '更新预测',
    rule: '余额提醒阈值', fixed: '固定金额', percentage: '累计充值百分比', base: '按累计充值 {total} 计算，余额 ≤ {value} 时提醒。',
    missing: '暂无累计充值，百分比提醒暂不生效。', zero: '金额为 0 时仅提醒预计耗尽或余额已耗尽。',
    tiers: '预计可用时间降至 60、30、20、10、5 分钟时发站内消息。跨档只发最紧急的一档，充值后重置。余额提醒间隔至少 30 分钟。',
    hint: '根据最近一小时的余额扣费估算，至少需要三个有消耗的分钟。短时突增会平滑处理。',
    error: '读取失败，请重试', failed: '保存失败，请重试', saved: '站内提醒设置已保存', save: '保存设置', invalid: '请检查阈值，百分比须大于 0 且不超过 100，最多八位小数。'
  },
  en: {
    title: 'Balance and usage alerts', enabled: 'Inbox alerts', balance: 'Available balance', eta: 'Estimated time left',
    reserved: 'Funds on hold, estimate paused', incomplete: 'Incomplete coverage', coverage: 'Verified {n} of 60 minutes. Time estimates pause when data is incomplete. Amount alerts still use the current balance.', idle: 'No recent use', insufficient: 'Not enough samples', unavailable: 'Estimate unavailable', exhausted: 'Balance exhausted',
    minutes: '{n} min', hours: '{n} hr', rate: 'Last {n} min', unit: ' / min', refresh: 'Refresh forecast',
    rule: 'Low balance threshold', fixed: 'Fixed amount', percentage: '% of total recharged', base: 'Based on {total} recharged. Alert at or below {value}.',
    missing: 'Percentage alerts start after a recharge.', zero: 'Use 0 for time and exhaustion alerts only.',
    tiers: 'Inbox alerts at 60, 30, 20, 10 and 5 minutes. Only the most urgent tier is sent. Recharge to reset. Low balance alerts are at least 30 minutes apart.',
    hint: 'Based on balance charges in the last hour. Requires three active minutes. Short spikes are smoothed.',
    error: 'Could not load. Try again.', failed: 'Could not save. Try again.', saved: 'Inbox preferences saved', save: 'Save settings', invalid: 'Check the threshold. Percentage must be above 0 and at most 100. Use up to eight decimals.'
  }
} })
const endpoint = '/notifications/balance-forecast'
const data = ref<Forecast>()
const busy = ref(false)
const failed = ref(false)
const enabled = ref(false)
const type = ref<Forecast['threshold_type']>('fixed')
const value = ref<number | ''>(0)
const feedback = ref('')
const controller = new AbortController()
let timer: ReturnType<typeof setInterval>
const valid = computed(() => typeof value.value === 'number' && Number.isFinite(value.value) && value.value >= 0 &&
  Number(value.value.toFixed(8)) === value.value && (type.value === 'fixed' ? value.value < 1e12 : value.value > 0 && value.value <= 100))
const money = (n: number) => '$' + n.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 8 })
const eta = computed(() => {
  const f = data.value
  if (!f || failed.value) return copyText('unavailable')
  if (f.minutes === null) return copyText(f.status)
  return f.minutes > 120 ? copyText('hours', { n: (f.minutes / 60).toFixed(1) }) : copyText('minutes', { n: Math.ceil(f.minutes) })
})
async function refresh() {
  if (busy.value) return
  busy.value = true
  try {
    const { data: next } = await apiClient.get<Forecast>(endpoint, { signal: controller.signal })
    if (!data.value) {
      enabled.value = next.enabled
      type.value = next.threshold_type
      value.value = next.threshold
    }
    data.value = next
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}
async function save() {
  if (!valid.value || busy.value) return
  busy.value = true
  feedback.value = ''
  try {
    await apiClient.put(endpoint, { enabled: enabled.value, threshold_type: type.value, threshold: value.value }, { signal: controller.signal })
    feedback.value = 'saved'
  } catch {
    feedback.value = 'failed'
  } finally {
    busy.value = false
  }
  if (feedback.value === 'saved') await refresh()
}
onMounted(() => {
  void refresh()
  timer = setInterval(() => { if (!document.hidden) void refresh() }, 60_000)
})
onBeforeUnmount(() => { controller.abort(); clearInterval(timer) })
</script>

<template>
  <section class="card space-y-5 p-4 sm:p-6">
    <div class="flex items-center justify-between gap-3">
      <h2 class="font-semibold text-highlighted">{{ copyText('title') }}</h2>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" :aria-label="copyText('refresh')" @click="refresh">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': busy }" />
      </button>
    </div>
    <p v-if="failed" class="text-sm text-error" role="alert">{{ copyText('error') }}</p>
    <template v-if="data">
      <dl class="grid grid-cols-2 gap-4 rounded-xl bg-elevated p-4 tabular-nums sm:grid-cols-4">
        <div><dt class="text-xs text-muted">{{ copyText('balance') }}</dt><dd class="mt-1 break-words font-semibold">{{ money(data.balance) }}</dd></div>
        <div><dt class="text-xs text-muted">{{ copyText('eta') }}</dt><dd class="mt-1 font-semibold" :class="data.tier || data.balance <= 0 ? 'text-error' : 'text-primary'">{{ eta }}</dd></div>
        <div v-for="n in [10, 60]" :key="n">
          <dt class="text-xs text-muted">{{ copyText('rate', { n }) }}</dt>
          <dd class="mt-1 break-words text-sm font-medium">{{ failed || data.status === 'unavailable' || data.status === 'incomplete' || data.status === 'exhausted' || data.status === 'reserved' ? '—' : money(n === 10 ? data.rate_10m : data.rate_60m) + copyText('unit') }}</dd>
        </div>
      </dl>
      <p v-if="data.status === 'incomplete' || data.status === 'unavailable'" class="text-sm text-warning" role="status">
        {{ copyText('coverage', { n: data.coverage_minutes }) }}
      </p>
      <p class="text-xs leading-5 text-muted">{{ copyText('hint') }} · {{ new Date(data.as_of).toLocaleTimeString() }}</p>
      <form class="space-y-4 border-t border-default pt-4" @submit.prevent="save" @input="feedback = ''">
        <label class="flex items-center gap-2 text-sm font-medium">
          <input v-model="enabled" type="checkbox" class="size-4 accent-primary-600" :disabled="busy" />{{ copyText('enabled') }}
        </label>
        <fieldset :disabled="busy" class="min-w-0 space-y-2">
          <legend class="text-sm font-medium">{{ copyText('rule') }}</legend>
          <div class="flex flex-wrap gap-2">
            <select v-model="type" class="input w-full sm:w-auto" :aria-label="copyText('rule')">
              <option value="fixed">{{ copyText('fixed') }}</option>
              <option value="percentage">{{ copyText('percentage') }}</option>
            </select>
            <label class="flex min-w-28 flex-1 items-center gap-2">
              <span>{{ type === 'percentage' ? '%' : '$' }}</span>
              <input v-model.number="value" type="number" required min="0" step="0.00000001" :max="type === 'percentage' ? 100 : undefined"
                class="input min-w-0 flex-1" :aria-label="copyText(type)" />
            </label>
          </div>
          <p v-if="!valid" class="text-sm text-error">{{ copyText('invalid') }}</p>
          <p v-else-if="type === 'percentage'" class="text-xs text-muted">{{ data.total_recharged > 0 ? copyText('base', { total: money(data.total_recharged), value: money(data.total_recharged * Number(value) / 100) }) : copyText('missing') }}</p>
          <p v-else class="text-xs text-muted">{{ copyText('zero') }}</p>
        </fieldset>
        <p class="text-sm leading-6 text-muted">{{ copyText('tiers') }}</p>
        <div class="flex flex-wrap items-center gap-3">
          <button class="btn btn-primary" :disabled="busy || !valid">{{ copyText('save') }}</button>
          <span role="status" class="text-sm" :class="feedback === 'failed' ? 'text-error' : 'text-muted'">{{ feedback ? copyText(feedback) : '' }}</span>
        </div>
      </form>
    </template>
  </section>
</template>
