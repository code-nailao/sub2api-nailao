<template>
  <div class="mt-0.5 flex h-6 items-center justify-end sm:justify-start">
    <span v-if="loading && !summary" aria-busy="true" class="h-5 w-16 rounded-full bg-elevated motion-safe:animate-pulse" />
    <button v-else-if="unavailable" type="button" class="text-xs text-muted hover:text-primary" @click.stop="$emit('retry')">
      {{ t('admin.accounts.quality.retry') }}
    </button>
    <button
      v-else
      type="button"
      data-test="account-quality-probe"
      aria-haspopup="dialog"
      :aria-label="t('admin.accounts.quality.inspect', { name, status: accessibleStatus })"
      :title="hint"
      class="probe-badge inline-flex h-[22px] items-center gap-1.5 whitespace-nowrap rounded-full border border-default bg-elevated/40 pl-1.5 pr-2 text-[11px] font-medium leading-none outline-none hover:bg-elevated focus-visible:ring-2 focus-visible:ring-primary/60 focus-visible:ring-offset-1"
      :class="tone"
      @click.stop="$emit('open')"
    >
      <span aria-hidden="true" class="flex items-center gap-0.5">
        <span v-for="(point, i) in points" :key="i" class="h-2.5 w-1 rounded-full" :class="bars[routingStopped ? 'empty' : point]" />
      </span>
      {{ label }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTimeToMinute } from '@/utils/format'
import { failedTimeout, timeoutLabel } from './probeDiagnostics'
import type { QualitySummary } from './api'

const props = withDefaults(defineProps<{
  name: string
  summary?: QualitySummary
  schedulable?: boolean
  loading: boolean
  unavailable: boolean
}>(), { schedulable: undefined })
defineEmits<{ open: []; retry: [] }>()
const { t, locale } = useI18n()
const bars = {
  passed: 'bg-emerald-500 dark:bg-emerald-400',
  incorrect: 'bg-red-500 dark:bg-red-400',
  error: 'bg-amber-400',
  unknown: 'bg-amber-500',
  running: 'bg-primary-500 motion-safe:animate-pulse',
  empty: 'bg-gray-200 dark:bg-dark-600'
}
const points = computed(() => Array.from({ length: 5 }, (_, i) => props.summary?.recent[4 - i]?.status ?? 'empty'))
const routingStopped = computed(() => props.schedulable === false)
const state = computed(() => {
  const { summary } = props
  const last = summary?.recent[0]
  if (summary?.paused_reason === 'unknown_result' || summary?.recent.some(point => point.status === 'unknown' && !point.reviewed)) return 'unknown'
  if (routingStopped.value) return summary?.isolated ? 'isolated' : 'scheduledOff'
  if (summary?.paused_reason) return 'paused'
  if (last?.status === 'running') return 'running'
  if (failedTimeout(last)) return 'error'
  if (summary?.isolated) return 'isolated'
  if (last?.status === 'unknown' && last.reviewed) return 'reviewed'
  return last?.status ?? 'empty'
})
const label = computed(() => state.value === 'error' && failedTimeout(props.summary?.recent[0])
  ? timeoutLabel(locale.value) : t('admin.accounts.quality.' + state.value))
const scheduledOff = computed(() => t('admin.accounts.quality.scheduledOff'))
const accessibleStatus = computed(() => state.value === 'error' && props.summary?.isolated
  ? [label.value, t('admin.accounts.quality.isolated')].join(' · ')
  : routingStopped.value && state.value !== 'scheduledOff'
    ? [label.value, scheduledOff.value].join(' · ')
    : label.value)
const tone = computed(() => {
  if (state.value === 'passed') return 'text-emerald-700 dark:text-emerald-400'
  if (['incorrect', 'isolated'].includes(state.value)) return 'text-red-600 dark:text-red-400'
  if (['unknown', 'error', 'paused'].includes(state.value)) return 'text-amber-700 dark:text-amber-400'
  return 'text-muted'
})
const hint = computed(() => {
  const history = props.summary?.recent.map(p =>
    [formatDateTimeToMinute(p.started_at, locale.value), p.model, failedTimeout(p) ? timeoutLabel(locale.value) : t('admin.accounts.quality.' + p.status)].join(' · ')
  ) ?? []
  if (props.summary?.isolated) history.unshift(t(routingStopped.value ? 'admin.accounts.quality.isolated' : 'admin.accounts.quality.fallback'))
  if (routingStopped.value) history.unshift(scheduledOff.value)
  else if (props.summary?.scheduled) history.unshift(t('admin.accounts.quality.scheduled'))
  return history.join('\n') || t('admin.accounts.quality.start')
})
</script>

<style scoped>
.probe-badge:hover { border-color: color-mix(in srgb, currentColor 40%, var(--ui-border)); }
@media (prefers-reduced-motion: no-preference) {
  .probe-badge { transition: background-color var(--su-transition), border-color var(--su-transition), transform 140ms ease-out; }
  .probe-badge:active { transform: scale(.97); }
}
</style>
