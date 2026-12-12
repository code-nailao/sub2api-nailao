<script setup lang="ts">
import { computed, ref, watch, watchPostEffect } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { getTooltipPosition } from '@/utils/floatingPanel'
import { formatNumberLocaleString } from '@/utils/format'
import { formatDashboardSpend } from './spending'
import type { ActivityDay, ActivityMetric } from './activity'

const props = defineProps<{ weeks: (ActivityDay | null)[][]; metric: ActivityMetric }>()
const { t, locale } = useI18n()
const metrics = {
  total_tokens: 'dashboard.tokens',
  requests: 'dashboard.requests',
  actual_cost: 'dashboard.actualCharge',
}
const scroller = ref<HTMLElement>()
const tooltip = ref<HTMLElement>()
const cursor = ref<number>()
const shown = ref<number>()

// Calendar keys are dates, not instants in the viewer's time zone.
function formatter(options: Intl.DateTimeFormatOptions) {
  return new Intl.DateTimeFormat(locale.value, { timeZone: 'UTC', ...options })
}
const weekdays = computed(() => {
  const weekday = formatter({ weekday: 'short' })
  return [1, 3, 5].map(day => weekday.format(Date.UTC(2024, 0, day)))
})
const months = computed(() => {
  const month = formatter({ month: 'short' })
  const january = formatter({ month: 'short', year: 'numeric' })
  const starts = props.weeks.flatMap((week, column) => {
    const first = week.find(day => day?.date.endsWith('-01')) ?? (column === 0 ? week.find(Boolean) : null)
    if (!first) return []
    // Keep the year visible even when January starts in the final column.
    const newYear = first.date.endsWith('-01-01')
    const start = Math.min(column, Math.max(0, props.weeks.length - (newYear ? 4 : 2)))
    return [{ date: first.date, column: start, newYear, alignRight: start < column }]
  })
  return starts.flatMap(({ date, column, newYear, alignRight }, index) => {
    const end = starts[index + 1]?.column ?? props.weeks.length
    if (end - column < 2 && index < starts.length - 1) return []
    const format = newYear && end - column >= 4 ? january : month
    return [{ column: column + 1, alignRight, label: format.format(Date.parse(date)) }]
  })
})

const cells = computed(() => {
  const when = formatter({ year: 'numeric', month: 'short', day: 'numeric', weekday: 'short' })
  const label = t(metrics[props.metric])
  return props.weeks.flat().flatMap((day, slot) => {
    if (!day) return []
    const value = props.metric === 'actual_cost' ? formatDashboardSpend(day.value) : formatNumberLocaleString(day.value)
    return [{
      date: day.date, level: day.level, when: when.format(Date.parse(day.date)), detail: `${label} ${value}`,
      style: { gridColumn: Math.floor(slot / 7) + 1, gridRow: slot % 7 + 2, background: `var(--activity-${day.level})` },
    }]
  })
})
const active = computed(() => shown.value === undefined ? undefined : cells.value[shown.value])
watch(() => cells.value[cells.value.length - 1]?.date, () => {
  cursor.value = shown.value = undefined
})

// Touch generates a synthetic mouse leave after tap on some hybrid devices.
function hover(event: PointerEvent, index?: number) {
  if (event.pointerType !== 'touch') shown.value = index
}

function navigate(event: KeyboardEvent, index: number) {
  const offsets: Record<string, number> = { ArrowLeft: -7, ArrowRight: 7, ArrowUp: -1, ArrowDown: 1 }
  const offset = offsets[event.key]
  if (!offset) return
  event.preventDefault()
  const target = cells.value[index + offset]
  if (!target) return
  const button = scroller.value?.querySelector<HTMLElement>(`[data-date="${target.date}"]`)
  button?.focus({ preventScroll: true })
  button?.scrollIntoView?.({ block: 'nearest', inline: 'nearest', behavior: 'instant' })
}

function positionTooltip() {
  const viewport = scroller.value
  const tip = tooltip.value
  if (!tip || !viewport || !active.value) return
  const rect = viewport.querySelector(`[data-date="${active.value.date}"]`)?.getBoundingClientRect()
  const bounds = viewport.getBoundingClientRect()
  if (!rect || rect.right < bounds.left || rect.left > bounds.right || rect.bottom < 0 || rect.top > window.innerHeight) {
    shown.value = undefined
    return
  }
  // Keep the newest week's tooltip inside the card, even on a wide screen.
  const right = Math.min(document.documentElement.clientWidth || window.innerWidth, bounds.right + 8)
  const { left, top } = getTooltipPosition(rect, tip.getBoundingClientRect(), right, window.innerHeight)
  tip.style.transform = `translate(${left}px, ${top}px)`
}
watchPostEffect(positionTooltip)
useEventListener(window, 'resize', positionTooltip)
useEventListener(window, 'scroll', positionTooltip, true)
useEventListener(document, 'pointerdown', event => {
  if (!scroller.value?.contains(event.target as Node)) shown.value = undefined
})
useEventListener(document, 'keydown', event => { if (event.key === 'Escape') shown.value = undefined })
</script>

<template>
  <div v-if="weeks.length" class="activity-calendar" :style="{ '--weeks': weeks.length }" role="group" :aria-label="t('dashboard.activityTitle')">
    <div class="weekdays" aria-hidden="true">
      <span v-for="(day, i) in weekdays" :key="day" :style="{ gridRow: i * 2 + 2 }">{{ day }}</span>
    </div>
    <!-- Anchor the scroll origin at the latest week without reversing day order. -->
    <div ref="scroller" class="calendar-scroll" dir="rtl">
      <div v-memo="[cells, cursor]" class="calendar-days" dir="ltr">
        <span
          v-for="month in months" :key="month.column" class="month" aria-hidden="true"
          :class="{ 'month-end': month.alignRight }" :style="{ gridColumnStart: month.column }"
        >{{ month.label }}</span>
        <button
          v-for="(cell, index) in cells" :key="cell.date" type="button" class="day"
          :data-date="cell.date" :data-level="cell.level" :style="cell.style"
          :tabindex="index === (cursor ?? cells.length - 1) ? 0 : -1"
          :aria-label="`${cell.when} · ${cell.detail}`"
          @pointerenter="hover($event, index)" @pointerleave="hover($event)"
          @focus="cursor = shown = index" @blur="shown = undefined" @click="cursor = shown = index"
          @keydown="navigate($event, index)"
        />
      </div>
    </div>
    <Teleport to="body">
      <div v-if="active" ref="tooltip" role="tooltip"
        class="pointer-events-none fixed left-0 top-0 z-50 w-max max-w-[calc(100vw-1rem)] break-words rounded-lg border border-gray-200 bg-white px-3 py-2 text-xs tabular-nums text-gray-900 shadow-md dark:border-dark-600 dark:bg-dark-800 dark:text-white">
        <strong class="block font-semibold">{{ active.detail }}</strong>
        <span class="mt-0.5 block text-gray-500 dark:text-dark-300">{{ active.when }}</span>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.activity-calendar {
  --axis: 2.125rem;
  --gap: 3px;
  --min-cell: 0.75rem;
  container-type: inline-size;
  display: grid;
  grid-template-columns: var(--axis) minmax(0, 1fr);
  min-width: 0;
  color: var(--console-muted);
  font-size: 0.6875rem;
  line-height: 1;
}
.weekdays, .calendar-days {
  --cell: max(var(--min-cell), calc((100cqw - var(--axis) + var(--gap)) / var(--weeks) - var(--gap)));
  display: grid;
  grid-template-rows: 1.125rem repeat(7, var(--cell));
  gap: var(--gap);
}
.weekdays { align-items: center; }
.calendar-scroll { overflow-x: auto; overscroll-behavior-x: contain; }
.calendar-days {
  width: max-content;
  grid-template-columns: repeat(var(--weeks), var(--cell));
  overflow: clip;
}
.month { grid-row: 1; white-space: nowrap; padding-top: 1px; }
.month-end { grid-column-end: -1; justify-self: end; }
.day { position: relative; border-radius: 3px; }
.day::after { content: ''; position: absolute; inset: calc(var(--gap) / -2); }
.calendar-days .day:is(:hover, :focus-visible) { outline: 2px solid var(--console-strong); outline-offset: -2px; }
@media (pointer: coarse) {
  .activity-calendar { --min-cell: 1.25rem; --gap: 4px; }
  .day { border-radius: 4px; }
}
</style>
