<template>
  <div class="w-[8.5rem] max-w-full text-xs tabular-nums" :aria-busy="(retrying || showSkeleton) || undefined">
    <div v-if="showSkeleton" class="space-y-1 py-0.5 motion-safe:animate-pulse">
      <div v-for="i in 5" :key="i" class="h-3 rounded bg-gray-100 dark:bg-dark-700" />
    </div>
    <dl v-else-if="metrics && !expired" class="leading-4">
      <div v-for="line in lines" :key="line.name" class="flex cursor-help items-center justify-between gap-2" :title="line.description">
        <dt class="shrink-0 text-muted">{{ t('admin.accounts.quality.' + line.name, { hours: windowHours }) }}</dt>
        <dd :class="tone(line)" class="whitespace-nowrap font-medium">
          {{ display(line) }}<span class="sr-only"> · {{ line.description }}</span>
        </dd>
      </div>
    </dl>
    <span v-else-if="!unavailable && !fallback" class="text-gray-400">—</span>
    <time
      v-if="fallback && !expired"
      :datetime="measuredAt"
      :title="t('admin.accounts.quality.metricsStaleHint')"
      class="block text-[11px] text-amber-700 dark:text-amber-400"
    >
      {{ formatDateTimeToMinute(measuredAt, locale) }}
    </time>
    <span v-if="!pending && status === 'limit'" class="block text-xs text-muted" :title="t('admin.accounts.quality.metricsLimitHint')">
      {{ t('admin.accounts.quality.metricsLimit') }}
    </span>
    <button
      v-else-if="retrying || (!loading && (fallback || (unavailable && !metrics)))"
      type="button"
      :disabled="retrying"
      class="text-left text-xs text-muted enabled:hover:text-primary"
      @click.stop="$emit('retry')"
    >
      {{ retrying ? t('admin.accounts.quality.metricsRetrying') : retryText }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTimeToMinute } from '@/utils/format'
import { defaultMetricWindowHours, type MetricStatus } from './api'
import type { MetricReading } from './useQualityBatch'

const props = withDefaults(defineProps<{
  metrics?: MetricReading | null
  status?: MetricStatus
  windowHours?: number
  asOf: string
  loading: boolean
  retrying?: boolean
  unavailable: boolean
}>(), {
  windowHours: defaultMetricWindowHours
})
defineEmits<{ retry: [] }>()
const { t, locale } = useI18n()
const retryText = computed(() => {
  switch (props.status) {
    case 'busy': return t('admin.accounts.quality.metricsBusy')
    case 'timeout': return t('admin.accounts.quality.metricsTimeout')
    default: return t('admin.accounts.quality.retry')
  }
})
const measuredAt = computed(() => props.metrics?.as_of || props.asOf)

// A different row or slice can be unavailable. Only a retained reading
// (or an unmarked legacy response) should show the retry state.
const fallback = computed(() => !!props.metrics && (
  props.metrics.stale || (props.unavailable && !props.metrics.as_of)
))
const expired = ref(false)
const pending = computed(() => props.loading || props.retrying)
const showSkeleton = computed(() => pending.value && (!props.metrics || expired.value))
const staleLifetimeMs = 5 * 60_000
watch([fallback, measuredAt], ([stale, at], _, onCleanup) => {
  expired.value = false
  if (!stale) return
  // The service caps stale readings by their original measurement time.
  const remaining = staleLifetimeMs - Math.max(0, Date.now() - Date.parse(at))
  if (!Number.isFinite(remaining) || remaining <= 0) {
    expired.value = true
    return
  }
  const timer = setTimeout(() => { expired.value = true }, remaining)
  onCleanup(() => clearTimeout(timer))
}, { immediate: true })

interface Line {
  name: string
  value: number | null
  count: number
  description: string
}
const lines = computed(() => {
  const info = props.metrics
  if (!info) return []
  const line = (name: string, value: number | null, count: number, part?: number): Line => {
    const description = [
      t('admin.accounts.quality.' + name + 'Hint', { duration: t('admin.accounts.quality.windowDuration', props.windowHours) }),
      t('admin.accounts.quality.' + (part == null ? 'samples' : 'ratio'), { count, part: part ?? 0 }),
      formatDateTimeToMinute(measuredAt.value, locale.value)
    ].filter(Boolean).join(' · ')
    return { name, value, count, description }
  }
  return [
    line('tps', info.avg_tps, info.tps_samples),
    line('cache', info.cache_rate, info.cache_samples),
    line('five', info.error_rate_5m, info.requests_5m, info.errors_5m),
    line('overall', info.error_rate, info.requests, info.errors),
    line('burst', info.burst_rate, info.stream_samples, info.bursts)
  ]
})

function display({ name, value, count }: Line) {
  if (!count || value == null || !Number.isFinite(value)) return '—'
  return name === 'tps' ? value.toFixed(1) + ' t/s' : value.toFixed(1) + '%'
}

function tone({ name, value, count }: Line) {
  if (!count || value == null) return 'text-gray-400 dark:text-gray-500'
  if (name === 'cache' || name === 'tps' || count < 10) return 'text-gray-800 dark:text-gray-100'
  if (value >= 10) return 'text-red-600 dark:text-red-400'
  if (value >= 3) return 'text-amber-700 dark:text-amber-400'
  return 'text-emerald-700 dark:text-emerald-400'
}
</script>
