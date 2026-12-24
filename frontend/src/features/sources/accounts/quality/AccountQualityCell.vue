<template>
  <div class="w-[8.5rem] max-w-full text-xs tabular-nums">
    <div v-if="loading && !metrics" class="space-y-1 py-0.5 motion-safe:animate-pulse" aria-busy="true">
      <div v-for="i in 5" :key="i" class="h-3 rounded bg-gray-100 dark:bg-dark-700" />
    </div>
    <button v-else-if="unavailable" type="button" class="text-xs text-gray-500 hover:text-primary-600" @click.stop="$emit('retry')">
      {{ t('admin.accounts.quality.retry') }}
    </button>
    <dl v-else-if="metrics" class="leading-4">
      <div v-for="line in lines" :key="line.name" class="flex cursor-help items-center justify-between gap-2" :title="line.description">
        <dt class="shrink-0 text-muted">{{ t('admin.accounts.quality.' + line.name) }}</dt>
        <dd :class="tone(line)" class="whitespace-nowrap font-medium">
          {{ display(line) }}<span class="sr-only"> · {{ line.description }}</span>
        </dd>
      </div>
    </dl>
    <span v-else class="text-gray-400">—</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTimeToMinute } from '@/utils/format'
import type { AccountQualityMetrics } from './api'

const props = defineProps<{ metrics?: AccountQualityMetrics | null; asOf: string; loading: boolean; unavailable: boolean }>()
defineEmits<{ retry: [] }>()
const { t, locale } = useI18n()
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
      t('admin.accounts.quality.' + name + 'Hint'),
      t('admin.accounts.quality.' + (part == null ? 'samples' : 'ratio'), { count, part: part ?? 0 }),
      formatDateTimeToMinute(props.asOf, locale.value)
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
