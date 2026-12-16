<template>
  <section ref="panel" class="dashboard-activity px-4 py-4 sm:px-5" :class="site ? 'card site-activity' : 'border-t border-gray-100 dark:border-dark-700'" :aria-label="t(titleKey)" :aria-busy="activity.loading">
    <div class="mb-2.5 flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t(titleKey) }}</h2>
        <div class="relative">
          <button type="button" class="flex h-6 w-5 items-center justify-center text-gray-500 dark:text-dark-400"
            :aria-expanded="showHint" :aria-label="t('dashboard.activityInfo')" :aria-controls="hintId"
            @click="showHint = !showHint" @keydown.esc="showHint = false" @blur="showHint = false">
            <Icon name="infoCircle" size="sm" aria-hidden="true" />
          </button>
          <p v-if="showHint" :id="hintId" class="activity-hint">{{ t(site ? 'admin.dashboard.siteActivityHint' : 'dashboard.activityHint') }}</p>
        </div>
      </div>
      <div v-if="site" class="activity-controls" role="group" :aria-label="t('dashboard.metric')">
        <button v-for="(label, key) in metrics" :key="key" type="button" :aria-pressed="metric === key"
          @click="emit('update:metric', key)">{{ t(label) }}</button>
      </div>
      <DashboardLoadError
        v-else-if="activity.failed && activity.data"
        class="flex-1 justify-end"
        compact retained
        :message="t('dashboard.activityFailed')"
        @retry="activity.load"
      />
      <span v-else class="flex-1 text-right text-xs text-gray-500 dark:text-dark-400">{{ t(metrics[metric]) }}</span>
    </div>
    <div class="relative">
      <DashboardLoadError
        v-if="activity.failed && (site || !activity.data)"
        :class="site ? 'activity-error' : 'absolute inset-0 z-10 m-auto h-fit w-fit max-w-full justify-center'"
        :message="t('dashboard.activityFailed')"
        :retained="!!activity.data"
        @retry="activity.load"
      />
      <p v-if="site && !activity.failed && activity.data?.points.length === 0" role="status" class="activity-empty">
        {{ t('admin.dashboard.siteActivityEmpty') }}
      </p>
      <div v-if="!site || hasData" class="activity-body" :class="{ invisible: activity.failed && !activity.data }">
        <dl class="activity-stats">
          <div v-for="stat in stats" :key="stat.label">
            <dt>{{ t(stat.label) }}</dt>
            <dd v-if="activity.data" :title="site && !calendar.reportedDays ? undefined : stat.title">{{ site && !calendar.reportedDays ? '—' : stat.value }}</dd>
            <dd v-else aria-hidden="true"><span class="console-placeholder inline-block h-2.5 w-10 rounded bg-gray-100 dark:bg-dark-700" /></dd>
          </div>
        </dl>
        <div class="min-w-0" :inert="!activity.data" :aria-hidden="!activity.data">
          <ActivityCalendar :weeks="calendar.weeks" :metric="metric" />
        </div>
      </div>
      <div v-else class="activity-reserved" aria-hidden="true" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import { useIntersectionObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { usageAPI } from '@/api/usage'
import { useAppStore } from '@/stores/app'
import Icon from '@/components/icons/Icon.vue'
import { formatCompactNumber, formatNumberLocaleString } from '@/utils/format'
import { activityRange, buildActivity, type ActivityMetric, type ActivityPoint } from './activity'
import ActivityCalendar from './ActivityCalendar.vue'
import DashboardLoadError from './DashboardLoadError.vue'
import { formatDashboardSpend } from './spending'
import { activitySnapshots, useDashboardSection } from './useDashboardSection'

const props = defineProps<{
  metric: ActivityMetric
  refresh: number
  site?: (signal: AbortSignal) => Promise<{ end_date: string; trend: ActivityPoint[] }>
}>()
const emit = defineEmits<{ 'update:metric': [metric: ActivityMetric] }>()
const titleKey = computed(() => props.site ? 'admin.dashboard.siteActivity' : 'dashboard.activityTitle')
const { t } = useI18n()
const appStore = useAppStore()
const currentRange = () => activityRange(new Date(), appStore.cachedPublicSettings?.server_timezone)
const panel = ref<HTMLElement>()
const showHint = ref(false)
const hintId = useId()
const metrics = { total_tokens: 'dashboard.tokens', requests: 'dashboard.requests', actual_cost: 'dashboard.spending' }

// The same read serves the annual summary and all scroll positions, at every width.
const activity = useDashboardSection(async signal => {
  if (props.site) {
    const { trend, end_date: end } = await props.site(signal)
    if (!Array.isArray(trend) || !/^\d{4}-\d{2}-\d{2}$/.test(end) || !Number.isFinite(Date.parse(end)) || new Date(end).toISOString().slice(0, 10) !== end) {
      throw new Error('Invalid site activity response')
    }
    return { end, points: trend }
  }
  const range = currentRange()
  const { trend } = await usageAPI.getDashboardTrend({ ...range, granularity: 'day' }, signal)
  return { end: range.end_date, points: trend ?? [] }
}, [], props.site ? undefined : activitySnapshots)
let visible = false
function loadVisible() {
  visible = true
  void activity.load()
}
const { stop, isSupported } = useIntersectionObserver(panel, entries => {
  if (entries.some(entry => entry.isIntersecting)) {
    stop()
    loadVisible()
  }
}, { rootMargin: '160px', threshold: 0 })
onMounted(() => { if (!isSupported.value) loadVisible() })
watch(() => props.refresh, () => {
  if (visible && !activity.loading) void activity.load()
})

const hasData = computed(() => !!activity.data?.points.length)
const calendar = computed(() => buildActivity(activity.data?.points ?? [], activity.data?.end ?? currentRange().end_date, props.metric, !!props.site))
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
.activity-controls { display: flex; padding: 3px; gap: 2px; background: var(--console-soft); border-radius: var(--console-radius-control); }
.activity-controls button { border-radius: var(--console-radius-inner); padding: 4px 10px; font-size: 12px; line-height: 18px; color: var(--console-muted); }
.activity-controls button[aria-pressed="true"] { background: var(--console-surface); color: var(--console-active-icon); box-shadow: 0 1px 3px rgb(0 0 0 / .08); }
.activity-empty { position: absolute; inset: 0; display: grid; place-items: center; color: var(--console-muted); font-size: 14px; }
/* The admin page defers the entire calendar until its daily totals arrive. */
.activity-reserved { height: 210px; }
@container (min-width: 76rem) { .activity-reserved { height: 160px; } }
@container (max-width: 39rem) { .activity-reserved { height: 260px; } }
@media (pointer: coarse) { .activity-reserved { padding-bottom: 36px; box-sizing: content-box; } }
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
/* Separate ramps keep low-volume days blue against both surfaces. */
:global(html:is([data-theme-color="tide-blue"], [data-theme-color="ink"]) .dashboard-activity) {
  --activity-0: #eef1f5;
  --activity-1: #cfe8ff;
  --activity-2: #80c3ff;
  --activity-3: #299aff;
  --activity-4: #0863bd;
}
:global(html.dark:is([data-theme-color="tide-blue"], [data-theme-color="ink"]) .dashboard-activity) {
  --activity-0: #1c2026;
  --activity-1: #0d3154;
  --activity-2: #0c508d;
  --activity-3: #147bdc;
  --activity-4: #57afff;
}
/* Neutral empty days keep the Ink canvas monochrome. */
:global(html[data-theme-color="ink"] .dashboard-activity) { --activity-0: #eee; }
:global(html.dark[data-theme-color="ink"] .dashboard-activity) { --activity-0: #202020; }
.activity-error { position: absolute; inset: 0 0 auto; z-index: 2; }
.activity-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.activity-stats { @apply grid grid-cols-4 gap-y-3; width: min(100%, 38rem); }
.activity-stats > div + div { @apply border-l pl-6; border-color: var(--console-line); }
.activity-stats dt { @apply text-xs; color: var(--console-muted); }
.activity-stats dd { @apply mt-0.5 h-5 truncate text-sm font-semibold tabular-nums; color: var(--console-strong); }
.activity-hint {
  @apply absolute top-full z-20 mt-1 rounded-lg border p-3 text-xs leading-relaxed shadow-lg;
  left: -2.5rem;
  width: min(18rem, calc(100cqw - 1.5rem));
  color: var(--console-text);
  background: var(--console-surface);
  border-color: var(--console-line);
}
@container (min-width: 76rem) {
  .activity-body { grid-template-columns: minmax(18rem, 1fr) minmax(0, min(78%, 107rem)); gap: 24px; }
  .activity-stats { align-content: center; gap: 20px 0; padding-right: 20px; border-right: 1px solid var(--console-line); }
}
@container (max-width: 39rem) or (min-width: 76rem) {
  .activity-stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .activity-stats > div, .activity-stats > div + div { padding: 0; border: 0; }
  .activity-stats > div:nth-child(even) { padding-left: 1rem; border-left: 1px solid var(--console-line); }
}
</style>
