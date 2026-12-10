<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import { formatDateTimeToMinute, formatNumber } from '@/utils/format'

type CapacitySummary = {
  start_time: string
  end_time: string
  queue_full_count: number
  concurrency_limit_count: number
  last_minute_count: number
}

const props = defineProps<{ refreshToken: number }>()
const { t, locale } = useI18n()
const summary = ref<CapacitySummary | null>(null)
const unavailable = ref(false)
const lastMinuteRate = computed(() => {
  if (summary.value === null) return '—'
  return new Intl.NumberFormat(locale.value, { maximumFractionDigits: 2 }).format(summary.value.last_minute_count / 60)
})

watch(() => props.refreshToken, async (_, __, onCleanup) => {
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  try {
    const { data } = await apiClient.get<CapacitySummary>('/admin/ops/ingress-rejections/capacity-summary', {
      signal: controller.signal,
      timeout: 1500
    })
    if (controller.signal.aborted) return
    summary.value = data
    unavailable.value = false
  } catch {
    if (controller.signal.aborted) return
    summary.value = null
    unavailable.value = true
  }
}, { immediate: true })
</script>

<template>
  <section aria-labelledby="ops-capacity-reject-title" class="card px-4 py-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 id="ops-capacity-reject-title" class="text-sm font-semibold text-gray-900 dark:text-white">
        {{ t('admin.ops.gatewayCapacity.title') }}
      </h2>
      <span class="text-xs text-gray-500 dark:text-gray-400" data-testid="capacity-period">
        {{ summary ? t('admin.ops.gatewayCapacity.period', {
          from: formatDateTimeToMinute(summary.start_time),
          to: formatDateTimeToMinute(summary.end_time)
        }) : (unavailable ? t('admin.ops.gatewayCapacity.unavailable') : t('admin.ops.gatewayCapacity.loading')) }}
      </span>
    </div>
    <dl class="mt-2 flex flex-wrap gap-x-6 gap-y-2 text-sm">
      <div class="flex items-baseline gap-2">
        <dt class="text-gray-500 dark:text-gray-400">{{ t('admin.ops.gatewayCapacity.queueFull') }}</dt>
        <dd class="font-semibold tabular-nums text-gray-900 dark:text-white" data-testid="capacity-queue-full">
          {{ summary ? formatNumber(summary.queue_full_count) : '—' }}
        </dd>
      </div>
      <div class="flex items-baseline gap-2">
        <dt class="text-gray-500 dark:text-gray-400">{{ t('admin.ops.gatewayCapacity.concurrencyLimit') }}</dt>
        <dd class="font-semibold tabular-nums text-gray-900 dark:text-white" data-testid="capacity-concurrency">
          {{ summary ? formatNumber(summary.concurrency_limit_count) : '—' }}
        </dd>
      </div>
      <div class="flex items-baseline gap-2">
        <dt class="text-gray-500 dark:text-gray-400">{{ t('admin.ops.gatewayCapacity.lastMinuteRate') }}</dt>
        <dd class="font-semibold tabular-nums text-gray-900 dark:text-white" data-testid="capacity-rejects-per-second">
          {{ lastMinuteRate }}
        </dd>
      </div>
    </dl>
    <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.ops.gatewayCapacity.note') }}</p>
  </section>
</template>
