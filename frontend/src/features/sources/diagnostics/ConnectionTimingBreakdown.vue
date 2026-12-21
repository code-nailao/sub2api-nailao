<script setup lang="ts">
import { computed, ref, shallowRef, useId, useTemplateRef, watch, watchPostEffect } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useChartTheme } from '@/utils/chartTheme'
import { getTooltipPosition } from '@/utils/floatingPanel'
import type { ConnectionDetail, TimingInterval } from './api'
import { duration, useDiagnosticText } from './messages'
import { timingChart, type TimingRow } from './timingChart'

const props = defineProps<{
  intervals: TimingInterval[]
  readings: ConnectionDetail['timeline']
  totalMs?: number
}>()
const { t: diagText, locale } = useDiagnosticText()
const theme = useChartTheme()
const chart = computed(() => timingChart(props.intervals, props.readings, props.totalMs))
const root = useTemplateRef<HTMLElement>('root')
const tip = useTemplateRef<HTMLElement>('tip')
const tipId = useId()
const cursor = ref(0)
const target = shallowRef<{ key: string; element: HTMLElement; x?: number }>()
const active = computed(() => chart.value.rows.find(row => row.key === target.value?.key))
const exact = computed(() => active.value && new Intl.NumberFormat(locale.value).format(active.value.ms))

function label(row: TimingRow) {
  return diagText(row.phase ? 'interval.' + row.phase : 'stage.' + row.stage)
}

function show(event: Event, row: TimingRow) {
  const element = event.currentTarget as HTMLElement
  // Keep the floating label anchored to the row while the pointer
  // crosses it. The overview uses the actual hit point on the segment.
  const x = element.hasAttribute('data-phase') && event instanceof MouseEvent ? event.clientX : undefined
  target.value = { key: row.key, element, x }
}

function hover(event: PointerEvent, row?: TimingRow) {
  if (event.pointerType === 'touch') return
  if (row) show(event, row)
  else target.value = undefined
}

function toggle(event: MouseEvent, row: TimingRow) {
  if (target.value?.key === row.key && event.detail > 0 && 'pointerType' in event && event.pointerType === 'touch') {
    target.value = undefined
    return
  }
  show(event, row)
}

function focus(event: FocusEvent, row: TimingRow, index: number) {
  cursor.value = index
  if ((event.currentTarget as HTMLElement).matches(':focus-visible')) show(event, row)
}

function navigate(event: KeyboardEvent, index: number) {
  const last = chart.value.rows.length - 1
  const destinations: Record<string, number> = { ArrowUp: index - 1, ArrowDown: index + 1, Home: 0, End: last }
  const next = destinations[event.key]
  if (next == null) return
  event.preventDefault()
  root.value?.querySelectorAll<HTMLButtonElement>('[data-timing-row]')[Math.min(last, Math.max(0, next))]?.focus()
}

function place() {
  const anchor = target.value
  const el = tip.value
  if (!anchor || !el || !active.value) return
  const bounds = anchor.element.getBoundingClientRect()
  const port = anchor.element.closest('.modal-body')?.getBoundingClientRect()
  if (port && (bounds.bottom < port.top || bounds.top > port.bottom)) {
    target.value = undefined
    return
  }
  const x = anchor.x != null && anchor.x >= bounds.left && anchor.x <= bounds.right
    ? anchor.x : (bounds.left + bounds.right) / 2
  const box = el.getBoundingClientRect()
  const { left, top } = getTooltipPosition(
    { left: x, right: x, top: bounds.top, bottom: bounds.bottom }, box,
    document.documentElement.clientWidth || window.innerWidth, window.innerHeight, 'top', 10
  )
  el.style.left = left + 'px'
  el.style.top = top + 'px'
  el.style.setProperty('--arrow', Math.max(14, Math.min(box.width - 14, x - left)) + 'px')
  el.classList.toggle('below', top >= bounds.bottom)
}

watch(chart, () => { cursor.value = 0; target.value = undefined })
watchPostEffect(() => {
  // Reposition a translated, potentially taller popover without reloading data.
  if (locale.value && active.value) place()
})
useEventListener(window, 'resize', place)
useEventListener(window, 'scroll', place, true)
useEventListener(document, 'pointerdown', event => {
  if (!root.value?.contains(event.target as Node)) target.value = undefined
})
useEventListener(document, 'keydown', event => {
  if (!active.value || event.isComposing || event.key !== 'Escape') return
  event.preventDefault()
  target.value = undefined
}, true)
</script>

<template>
  <div v-if="chart.rows.length" ref="root" data-timing-breakdown class="timing-chart"
    role="group" :aria-label="diagText('timeline')" @pointerleave="hover($event)">
    <template v-if="chart.longest">
      <p class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 text-sm">
        <span class="font-medium text-highlighted">{{ diagText('longestInterval', { phase: label(chart.longest) }) }}</span>
        <span class="shrink-0 font-semibold tabular-nums text-highlighted">
          {{ duration(chart.longest.ms) }} <span class="ml-1 text-xs font-normal text-toned">{{ chart.longest.share }}</span>
        </span>
      </p>
      <div class="flex h-7 items-center" aria-hidden="true">
        <div class="timing-overview flex w-full overflow-hidden rounded-full bg-elevated" @pointerleave="hover($event)">
          <span v-for="segment in chart.segments" :key="segment.key" :data-phase="segment.phase"
            :class="{ dimmed: active?.phase && active.key !== segment.key }"
            :style="{ width: segment.width + '%', backgroundColor: segment.color }"
            @pointerenter="hover($event, segment)" @click="toggle($event, segment)" />
        </div>
      </div>
    </template>
    <div class="flex items-center justify-between gap-3 text-xs text-muted">
      <span class="font-medium text-toned">{{ diagText('timeline') }}</span>
      <span>{{ diagText('explore') }}</span>
    </div>
    <ol class="mt-1 -mx-1.5" @pointerleave="hover($event)">
      <li v-for="(row, index) in chart.rows" :key="row.key">
        <button type="button" class="timing-row" :data-timing-row="row.key" :data-stage="row.stage"
          :class="{ selected: active?.key === row.key, longest: chart.longest?.key === row.key }"
          :style="{ '--segment': row.color }"
          :tabindex="index === cursor ? 0 : -1"
          :aria-describedby="active?.key === row.key ? tipId : undefined"
          @pointerenter="hover($event, row)" @click="toggle($event, row)" @focus="focus($event, row, index)"
          @blur="target = undefined" @keydown="navigate($event, index)">
          <span class="timing-label">{{ label(row) }}</span>
          <span aria-hidden="true" class="timing-track">
            <span v-if="row.ms > 0" :style="{ width: row.width + '%' }" />
          </span>
          <span class="whitespace-nowrap text-right">{{ duration(row.ms) }}</span>
          <span class="text-right text-xs text-muted">{{ row.share ?? diagText('independent') }}</span>
        </button>
      </li>
    </ol>
    <p v-if="chart.rows.length > chart.segments.length" class="mt-2 text-xs leading-5 text-muted">{{ diagText('timingNote') }}</p>
    <Teleport to="body">
      <Transition name="diagnostic-float">
        <aside v-if="active" :id="tipId" ref="tip" role="tooltip" class="timing-tooltip"
          :style="{
            '--tip-bg': theme.tooltip.backgroundColor, '--tip-edge': theme.tooltip.borderColor,
            '--tip-fg': theme.tooltip.bodyColor, '--tip-title': theme.tooltip.titleColor,
            '--segment': active.color, borderRadius: theme.tooltip.cornerRadius + 'px'
          }">
          <div class="flex items-center justify-between gap-2 font-semibold">
            <span class="timing-label">{{ label(active) }}</span>
            <span v-if="active.share" class="shrink-0">{{ active.share }}</span>
          </div>
          <p class="mt-1 leading-5">{{ active.phase ? diagText('explain.' + active.phase) : diagText('reading.' + active.stage) }}</p>
          <div class="mt-1.5 flex items-baseline justify-between gap-3 font-semibold">
            <span>{{ diagText('latency') }}</span>
            <span>{{ duration(active.ms) }}<template v-if="active.ms >= 1000"> · {{ exact }} ms</template></span>
          </div>
          <div v-if="active.related.length || active.source" class="mt-2 space-y-1 border-t border-default pt-2">
            <div v-if="active.source" class="flex justify-between gap-2">
              <span>{{ diagText('origins') }}</span><span>{{ diagText('source.' + active.source) }}</span>
            </div>
            <div v-for="point in active.related" :key="point.stage" :data-stage="point.stage" class="flex justify-between gap-2">
              <span>{{ diagText('stage.' + point.stage) }}</span>
              <span class="shrink-0 font-medium">{{ duration(point.ms) }}</span>
            </div>
          </div>
        </aside>
      </Transition>
    </Teleport>
  </div>
</template>

<style scoped>
.timing-chart { container-type: inline-size; }
.timing-overview { height: 10px; }
.timing-overview > span { cursor: help; }
.timing-overview .dimmed { opacity: .32; }
.timing-row {
  display: grid;
  grid-template-columns: minmax(0, 8.75rem) minmax(1.5rem, 1fr) 5.25rem 3.75rem;
  gap: .625rem;
  align-items: center;
  width: 100%;
  min-height: 32px;
  padding: 5px 6px;
  border-radius: var(--su-control-radius);
  font-size: 13px;
  line-height: 1.35;
  text-align: left;
  cursor: help;
}
.timing-row.longest { font-weight: 600; color: var(--ui-text-highlighted); }
.timing-row.selected { background: color-mix(in srgb, var(--segment) 11%, transparent); }
.timing-row:focus-visible { outline: 2px solid var(--ui-primary); outline-offset: -1px; }
.timing-label { display: flex; align-items: center; gap: 7px; }
.timing-label::before {
  content: '';
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 2px;
  background: var(--segment);
}
.timing-track { background: var(--ui-border); height: 5px; border-radius: 999px; }
.timing-track > span { display: block; min-width: 2px; height: 100%; border-radius: inherit; background: var(--segment); }
.timing-row.selected .timing-track { transform: scaleY(1.5); }
.timing-row.selected .timing-track > span {
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--segment) 28%, transparent);
}
.timing-row.selected .timing-label::before { box-shadow: 0 0 0 3px color-mix(in srgb, var(--segment) 20%, transparent); }
.timing-tooltip {
  position: fixed;
  z-index: 10000;
  pointer-events: none;
  width: min(17.75rem, calc(100vw - 20px));
  padding: 10px 12px;
  background: var(--tip-bg);
  color: var(--tip-fg);
  border: 1px solid var(--tip-edge);
  box-shadow: 0 5px 20px rgb(0 0 0 / .14);
  font-size: 12px;
  line-height: 1.5;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.timing-tooltip > .font-semibold { color: var(--tip-title); }
.timing-tooltip::before {
  content: '';
  position: absolute;
  left: var(--arrow);
  bottom: -6px;
  width: 10px;
  height: 10px;
  background: var(--tip-bg);
  border: solid var(--tip-edge);
  border-width: 0 1px 1px 0;
  transform: translateX(-50%) rotate(45deg);
}
.timing-tooltip.below::before { top: -6px; bottom: auto; transform: translateX(-50%) rotate(225deg); }
@container (max-width: 400px) {
  .timing-row { grid-template-columns: minmax(0, 7.5rem) minmax(1rem, 1fr) 4.6rem 3.35rem; gap: 6px; font-size: 12px; min-height: 36px; }
}
@container (max-width: 295px) {
  .timing-row { grid-template-columns: minmax(0, 1fr) 4.65rem 3.4rem; gap: 5px; min-height: 42px; }
  .timing-track { grid-area: 2 / 1 / 3 / -1; height: 3px; }
}
@media (prefers-reduced-motion: no-preference) {
  .timing-overview > span { transition: opacity 160ms ease-out; }
  .timing-track { transition: transform 160ms ease-out; }
  .timing-label::before, .timing-track > span { transition: box-shadow 160ms ease-out; }
  .timing-row { transition: background-color 160ms ease-out, color 160ms ease-out; }
  .timing-tooltip { transition: left 120ms ease-out, top 120ms ease-out; }
  .diagnostic-float-enter-active, .diagnostic-float-leave-active {
    transition: opacity 150ms ease-out, transform 150ms ease-out;
  }
  .diagnostic-float-enter-from, .diagnostic-float-leave-to { opacity: 0; transform: translateY(4px); }
}
</style>
