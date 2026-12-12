<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'

defineProps<{
  icon?: InstanceType<typeof Icon>['$props']['name']
  label?: string
  value?: string | number
  tone?: 'default' | 'success' | 'accent'
  loading?: boolean
}>()
</script>

<template>
  <div class="metric-cell" :aria-hidden="loading || undefined">
    <div class="metric-content" :class="{ 'metric-loading': loading }">
      <div v-if="icon || $slots.icon || loading" class="metric-icon" aria-hidden="true">
        <slot name="icon"><Icon v-if="icon" :name="icon" :stroke-width="1.8" /></slot>
      </div>
      <div class="metric-copy">
        <p class="metric-label"><slot name="label">{{ label }}</slot></p>
        <div class="metric-value" :data-tone="tone"><slot>{{ value }}</slot></div>
        <div v-if="$slots.detail || loading" class="metric-detail"><slot name="detail" /></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.metric-cell {
  min-width: 0;
  container: metric / inline-size;
  padding: 22px 12px 10px 16px;
  background: var(--console-surface);
}
.metric-content { display: flex; align-items: flex-start; gap: 10px; min-height: 80px; }
.metric-icon {
  display: grid;
  place-items: center;
  flex: none;
  width: 36px;
  height: 36px;
  margin-top: 14px;
  border-radius: 9px;
  background: var(--console-soft);
  color: var(--console-muted);
}
.metric-copy { flex: 1; min-width: 0; word-break: keep-all; overflow-wrap: anywhere; }
.metric-label, .metric-detail { font-size: .75rem; line-height: 1rem; }
.metric-label { font-weight: 500; color: var(--console-text); }
.metric-value, .metric-detail { font-variant-numeric: tabular-nums; }
.metric-value {
  margin-block: 2px;
  font-size: 1.375rem;
  font-weight: 600;
  line-height: 1.75rem;
  letter-spacing: -.02em;
  color: var(--console-strong);
}
.metric-value[data-tone="accent"] { color: color-mix(in srgb, var(--console-active-icon) 68%, var(--console-strong)); }
.metric-value[data-tone="success"] { @apply text-emerald-700 dark:text-emerald-400; }
.metric-detail { color: var(--console-muted); text-wrap: pretty; }
.metric-loading { @apply motion-safe:animate-pulse; }
.metric-loading :is(.metric-label, .metric-value, .metric-detail) {
  width: 50%; height: 10px; margin-block: 4px; border-radius: 4px; background: var(--console-soft);
}
.metric-loading .metric-value { width: 68%; height: 18px; margin-block: 8px; background: var(--console-line); }
.metric-loading .metric-detail { width: 80%; }
@container (max-width: 32rem) {
  .metric-cell { padding: 12px; }
}
@container metric (width < 200px) {
  .metric-content { display: grid; grid-template-columns: auto minmax(0, 1fr); align-content: start; align-items: center; gap: 0 7px; min-height: 96px; }
  .metric-icon { width: 28px; height: 28px; margin-top: 0; }
  .metric-copy { display: contents; }
  .metric-label { display: flex; align-items: center; min-height: 32px; }
  .metric-value, .metric-detail, .metric-copy:first-child .metric-label { grid-column: 1 / -1; }
  .metric-loading .metric-label { min-height: 10px; }
}
@container metric (width < 150px) {
  .metric-content { min-height: 112px; }
  .metric-value { font-size: 1.25rem; }
}
/* The three usage subtotals may need one extra line beside the icon. */
@container metric (width < 180px) {
  .usage-metrics .metric-content { min-height: 112px; }
}
@container metric (200px <= width < 240px) {
  .usage-metrics .metric-content { min-height: 96px; }
}
.metric-compact .metric-cell { padding: 12px 16px; }
.metric-compact .metric-content { min-height: 0; display: block; }
.metric-compact .metric-icon { display: none; }
.metric-compact .metric-label { min-height: 0; }
.metric-compact .metric-value { font-size: 1.125rem; margin-block: 4px 0; }
</style>
