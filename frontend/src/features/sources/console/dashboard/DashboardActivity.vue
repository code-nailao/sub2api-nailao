<template>
  <section ref="panel" class="dashboard-activity border-t border-gray-100 p-4 dark:border-dark-700 sm:p-5" :aria-label="t('dashboard.activityTitle')" :aria-busy="activity.loading">
    <div class="mb-4 flex items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.activityTitle') }}</h2>
        <div class="relative">
          <button type="button" class="flex h-6 w-5 items-center justify-center text-gray-500 dark:text-dark-400"
            :aria-expanded="showHint" :aria-label="t('dashboard.activityInfo')" :aria-controls="hintId"
            @click="showHint = !showHint" @keydown.esc="showHint = false" @blur="showHint = false">
            <Icon name="infoCircle" size="sm" aria-hidden="true" />
          </button>
          <p v-if="showHint" :id="hintId" class="activity-hint">{{ t('dashboard.activityHint') }}</p>
        </div>
        <span class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.activityRange') }}</span>
      </div>
      <span class="flex-1 text-right text-xs text-gray-500 dark:text-dark-400">{{ t(metrics[metric]) }}</span>
    </div>
    <div class="relative">
      <DashboardLoadError v-if="activity.failed" class="activity-error" :message="t('dashboard.activityFailed')" :retained="!!activity.data" @retry="activity.load" />
      <div :class="{ invisible: activity.failed && !activity.data }">
        <dl class="activity-stats">
          <div v-for="stat in stats" :key="stat.label">
            <dt>{{ t(stat.label) }}</dt>
            <dd v-if="activity.data" :title="stat.title">{{ stat.value }}</dd>
            <dd v-else aria-hidden="true"><span class="inline-block h-3 w-14 rounded bg-gray-100 dark:bg-dark-700 motion-safe:animate-pulse" /></dd>
          </div>
        </dl>
        <div :inert="!activity.data" :aria-hidden="!activity.data" :class="{ 'motion-safe:animate-pulse': !activity.data }">
          <ActivityCalendar :weeks="calendar.weeks" :metric="metric" />
        </div>
        <div class="activity-footer mt-3 flex items-center justify-between gap-2 text-xs text-gray-500 dark:text-dark-400">
          <span>{{ activity.data ? t('dashboard.activeDays', { count: calendar.activeDays }, calendar.activeDays) : t('common.loading') }}</span>
          <span class="inline-flex items-center gap-1" aria-hidden="true">
            {{ t('dashboard.activityLess') }}
            <i v-for="level in [0, 1, 2, 3, 4]" :key="level" class="h-3 w-3 rounded-[3px]" :style="{ background: `var(--activity-${level})` }" />
            {{ t('dashboard.activityMore') }}
          </span>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import { useIntersectionObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { usageAPI } from '@/api/usage'
import Icon from '@/components/icons/Icon.vue'
import { formatCompactNumber, formatNumberLocaleString } from '@/utils/format'
import { activityRange, buildActivity, type ActivityMetric } from './activity'
import ActivityCalendar from './ActivityCalendar.vue'
import DashboardLoadError from './DashboardLoadError.vue'
import { formatDashboardSpend } from './spending'
import { useDashboardSection } from './useDashboardSection'

const props = defineProps<{ metric: ActivityMetric; refresh: number }>()
const { t } = useI18n()
const panel = ref<HTMLElement>()
const showHint = ref(false)
const hintId = useId()
const metrics = { total_tokens: 'dashboard.tokens', requests: 'dashboard.requests', actual_cost: 'dashboard.spending' }

// A daily read for the calendar is independent of hourly and short-range filters.
const activity = useDashboardSection(async () => {
  const range = activityRange(new Date())
  const { trend } = await usageAPI.getDashboardTrend({ ...range, granularity: 'day' })
  return { end: range.end_date, points: trend ?? [] }
})
const { stop, isSupported } = useIntersectionObserver(panel, entries => {
  if (entries.some(entry => entry.isIntersecting)) {
    stop()
    void activity.load()
  }
}, { rootMargin: '160px', threshold: 0 })
onMounted(() => { if (!isSupported.value) void activity.load() })
watch(() => props.refresh, () => {
  if (!activity.loading && (activity.data || activity.failed)) void activity.load()
})

const calendar = computed(() => buildActivity(activity.data?.points ?? [], activity.data?.end ?? activityRange(new Date()).end_date, props.metric))
const stats = computed(() => {
  const { total, longestStreak, dailyAverage, weeklyAverage } = calendar.value
  const currency = props.metric === 'actual_cost'
  function summary(label: string, value: number) {
    return {
      label,
      value: currency ? formatDashboardSpend(value) : formatCompactNumber(Number(value.toFixed(3))),
      title: currency ? `${t('dashboard.actualCharge')} ${formatDashboardSpend(value)}` : `${formatNumberLocaleString(value)} ${t(metrics[props.metric])}`,
    }
  }
  return [
    { label: 'dashboard.longestStreak', value: t('dashboard.activityDays', { count: longestStreak }, longestStreak), title: undefined },
    summary('dashboard.dailyAverage', dailyAverage),
    summary('dashboard.weeklyAverage', weeklyAverage),
    summary('dashboard.activityTotal', total),
  ]
})
</script>

<style scoped>
.dashboard-activity {
  --activity-0: color-mix(in srgb, var(--console-strong) 6%, var(--console-surface));
  --activity-ink: var(--color-primary-600);
  --activity-1: color-mix(in srgb, var(--activity-ink) 21%, var(--console-surface));
  --activity-2: color-mix(in srgb, var(--activity-ink) 44%, var(--console-surface));
  --activity-3: color-mix(in srgb, var(--activity-ink) 71%, var(--console-surface));
  --activity-4: var(--activity-ink);
  container-type: inline-size;
}
:global(.dark .dashboard-activity) { --activity-ink: var(--color-primary-400); }
.activity-error { position: absolute; inset: 0 0 auto; z-index: 2; }
.activity-stats { @apply mb-5 grid grid-cols-4 gap-y-3; width: min(100%, 40rem); }
.activity-stats > div + div { @apply border-l pl-6; border-color: var(--console-line); }
.activity-stats dt { @apply text-xs; color: var(--console-muted); }
.activity-stats dd { @apply mt-1 h-6 truncate text-base font-semibold tabular-nums; color: var(--console-strong); }
.activity-hint {
  @apply absolute top-full z-20 mt-1 rounded-lg border p-3 text-xs leading-relaxed shadow-lg;
  left: -2.5rem;
  width: min(18rem, calc(100cqw - 1.5rem));
  color: var(--console-text);
  background: var(--console-surface);
  border-color: var(--console-line);
}
@container (max-width: 39rem) {
  .activity-stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .activity-stats > div, .activity-stats > div + div { padding: 0; border: 0; }
  .activity-stats > div:nth-child(even) { padding-left: 1rem; border-left: 1px solid var(--console-line); }
}
@container (max-width: 18rem) {
  .activity-stats dd { font-size: .875rem; }
  .activity-footer { font-size: 11px; }
  .activity-footer i { width: .55rem; height: .55rem; }
}
</style>
