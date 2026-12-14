<script setup lang="ts">
import { computed, ref, watch, watchPostEffect } from 'vue'
import { clamp, useEventListener, useIntersectionObserver, useResizeObserver, useTimeoutFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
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
const canGoBack = ref(false)
const canGoForward = ref(false)
const gap = (el: HTMLElement) => parseFloat(getComputedStyle(el).getPropertyValue('--gap')) || 0
const tabSync = useTimeoutFn(syncTabStop, 120, { immediate: false })

// RTL keeps the right edge anchored to this week as the available width changes.
function updateEdges() {
  const el = scroller.value
  if (!el) return
  canGoForward.value = el.scrollLeft < -1
  canGoBack.value = el.scrollWidth - el.clientWidth + el.scrollLeft > 1
  tabSync.start() // Also covers resizing and browsers without scrollend.
}
useResizeObserver(scroller, updateEdges)

// A partially visible month at either edge is harder to read than the next full label.
const labels = ref<HTMLElement[]>([])
useIntersectionObserver(labels, entries => {
  for (const entry of entries) {
    entry.target.classList.toggle('invisible', entry.intersectionRatio < 0.99)
  }
}, { root: scroller, threshold: 0.99 })

function pageWeeks(direction: -1 | 1) {
  const el = scroller.value
  if (!el) return
  shown.value = undefined
  el.scrollBy({ left: direction * (el.clientWidth + gap(el)) })
  tabSync.start()
}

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
    return [{ date, column: column + 1, alignRight, label: format.format(Date.parse(date)) }]
  })
})

const cells = computed(() => {
  const when = formatter({ year: 'numeric', month: 'short', day: 'numeric', weekday: 'short' })
  const label = t(metrics[props.metric])
  return props.weeks.flat().flatMap((day, slot) => {
    if (!day) return []
    const value = props.metric === 'actual_cost' ? formatDashboardSpend(day.value) : formatNumberLocaleString(day.value)
    return [{
      date: day.date, level: day.level, when: when.format(Date.parse(day.date)),
      detail: day.missing ? t('admin.dashboard.siteActivityMissing') : `${label} ${value}`,
      tokens: !day.missing && props.metric === 'total_tokens' ? day.value : undefined,
      style: { gridColumn: Math.floor(slot / 7) + 1, gridRow: slot % 7 + 2, background: `var(--activity-${day.level})` },
    }]
  })
})
const active = computed(() => shown.value === undefined ? undefined : cells.value[shown.value])

// Use K/M/B/T in both languages. Only abbreviate the visible day, not every accessible name.
const compactTokens = new Intl.NumberFormat('en-US', {
  notation: 'compact', minimumFractionDigits: 2, maximumFractionDigits: 2,
})
const tokenTip = computed(() => {
  const count = active.value?.tokens
  if (count === undefined || count < 1_000) return
  return { label: `${t(metrics.total_tokens)} ${compactTokens.format(count)}`, exact: formatNumberLocaleString(count) }
})

watch(() => cells.value[cells.value.length - 1]?.date, () => {
  cursor.value = shown.value = undefined
  tabSync.start()
})

// Only replace an offscreen tab stop. Shift by whole weeks to preserve the weekday.
function syncTabStop() {
  tabSync.stop()
  const el = scroller.value
  if (!el?.clientWidth || el.scrollWidth <= el.clientWidth || !cells.value.length) return
  const step = (el.scrollWidth + gap(el)) / props.weeks.length
  const overflow = el.scrollWidth - el.clientWidth
  const offset = clamp(Math.round(-el.scrollLeft), 0, overflow)
  const first = 1 + Math.ceil((overflow - offset) / step)
  const last = props.weeks.length - Math.ceil(offset / step)
  const index = cursor.value ?? cells.value.length - 1
  const column = cells.value[index].style.gridColumn
  if (first > last || (column >= first && column <= last)) return
  cursor.value = clamp(index + (last - column) * 7, 0, cells.value.length - 1)
}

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
  const port = scroller.value
  if (!button || !port) return
  const bounds = port.getBoundingClientRect()
  const cell = button.getBoundingClientRect()
  if (cell.left < bounds.left) port.scrollLeft += cell.left - bounds.left
  if (cell.right > bounds.right) port.scrollLeft += cell.right - bounds.right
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
useEventListener(document, 'keydown', event => {
  if (event.key === 'Escape') shown.value = undefined
  if (event.key === 'Tab' && tabSync.isPending.value) syncTabStop()
})
</script>

<template>
  <div v-if="weeks.length" class="activity-calendar" :style="{ '--weeks': weeks.length }" role="group" :aria-label="t('dashboard.activityTitle')">
    <div class="weekdays" aria-hidden="true">
      <span v-for="(day, i) in weekdays" :key="day" :style="{ gridRow: i * 2 + 2 }">{{ day }}</span>
    </div>
    <!-- Anchor the scroll origin at the latest week without reversing day order. -->
    <div ref="scroller" class="calendar-scroll" dir="rtl" @scroll.passive="updateEdges" @scrollend="syncTabStop">
      <div v-memo="[cells, cursor]" class="calendar-days" dir="ltr">
        <span
          v-for="month in months" :key="month.date" ref="labels" class="month" aria-hidden="true"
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
    <div class="activity-footer">
      <span class="inline-flex items-center gap-1" aria-hidden="true">
        {{ t('dashboard.activityLess') }}
        <i v-for="level in [0, 1, 2, 3, 4]" :key="level" class="h-2.5 w-2.5 rounded-[3px]" :style="{ background: `var(--activity-${level})` }" />
        {{ t('dashboard.activityMore') }}
      </span>
      <div v-if="canGoBack || canGoForward" class="flex gap-1">
        <button v-for="direction in ([-1, 1] as const)" :key="direction" type="button" class="calendar-page"
          :disabled="direction === -1 ? !canGoBack : !canGoForward"
          :aria-label="t(direction === -1 ? 'dashboard.earlierWeeks' : 'dashboard.laterWeeks')"
          @click="pageWeeks(direction)">
          <Icon :name="direction === -1 ? 'chevronLeft' : 'chevronRight'" size="sm" aria-hidden="true" />
        </button>
      </div>
    </div>
    <Teleport to="body">
      <div v-if="active" ref="tooltip" role="tooltip"
        class="pointer-events-none fixed left-0 top-0 z-50 w-max max-w-[calc(100vw-1rem)] break-words rounded-lg border border-gray-200 bg-white px-3 py-2 text-xs tabular-nums text-gray-900 shadow-md dark:border-dark-600 dark:bg-dark-800 dark:text-white">
        <div>
          <strong class="font-semibold">{{ tokenTip?.label ?? active.detail }}</strong>
          <span v-if="tokenTip" class="text-gray-600 dark:text-dark-200"> · {{ tokenTip.exact }}</span>
        </div>
        <span class="mt-0.5 block text-gray-500 dark:text-dark-300">{{ active.when }}</span>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.activity-calendar {
  --axis: 2.125rem;
  --gap: 3px;
  --cell: 13px;
  --step: calc(var(--cell) + var(--gap));
  max-width: calc(var(--axis) + var(--weeks) * var(--step) - var(--gap));
  display: grid;
  grid-template-columns: var(--axis) minmax(0, 1fr);
  min-width: 0;
  color: var(--console-muted);
  font-size: 0.6875rem;
  line-height: 1;
}
.weekdays, .calendar-days {
  display: grid;
  grid-template-rows: 1.125rem repeat(7, var(--cell));
  gap: var(--gap);
}
.weekdays { align-items: center; }
.calendar-scroll {
  overflow-x: auto;
  overscroll-behavior-inline: contain;
  scrollbar-width: none;
  /* Leave less than a single week unused, never a fragment of a column. */
  width: 100%;
  width: calc(round(down, 100% + var(--gap), var(--step)) - var(--gap));
  scroll-snap-type: x proximity;
  justify-self: end;
  max-width: 100%;
}
.calendar-scroll::-webkit-scrollbar { display: none; }
.activity-footer {
  grid-column: 2;
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 6px;
  min-height: 24px;
}
.calendar-page { display: grid; place-items: center; width: 28px; height: 24px; border-radius: 6px; }
.calendar-page:hover:not(:disabled) { background: var(--console-hover); color: var(--console-strong); }
.calendar-page:disabled { opacity: .35; }
.calendar-days {
  width: max-content;
  grid-template-columns: repeat(var(--weeks), var(--cell));
  overflow: clip;
}
.month { grid-row: 1; width: max-content; white-space: nowrap; padding-top: 1px; }
.month-end { grid-column-end: -1; justify-self: end; }
.day { position: relative; border-radius: 4px; scroll-snap-align: start; }
.day::after { content: ''; position: absolute; inset: calc(var(--gap) / -2); }
.calendar-days .day:is(:hover, :focus-visible) { outline: 2px solid var(--console-strong); outline-offset: -2px; }
@media (pointer: coarse) {
  .activity-calendar { --cell: 16px; --gap: 4px; }
  .activity-footer { min-height: 32px; }
  .calendar-page { width: 36px; height: 32px; }
}
</style>
