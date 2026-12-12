<script setup lang="ts">
import MetricCell from './MetricCell.vue'

withDefaults(defineProps<{
  columns?: 3 | 4 | 5
  rows?: number
  count?: number
  compact?: boolean
  loading?: boolean
  failed?: boolean
}>(), { columns: 4, rows: 1 })
</script>

<template>
  <div class="metric-grid" :class="{ 'metric-compact': compact, invisible: failed }"
    :aria-busy="loading && !failed" :aria-hidden="failed || undefined">
    <div class="metric-cells" :data-columns="columns" :style="{ '--columns': columns }">
      <template v-if="loading || failed">
        <MetricCell v-for="i in (count ?? columns * rows)" :key="i" loading />
      </template>
      <slot v-else />
    </div>
  </div>
</template>

<style scoped>
.metric-grid {
  container-type: inline-size;
  min-width: 0;
  border-radius: 1rem;
  border: 1px solid var(--console-line);
  background: var(--console-line);
  overflow: clip;
}
@supports (corner-shape: squircle) {
  .metric-grid { corner-shape: squircle; }
}
.metric-cells {
  display: grid;
  grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
  gap: 1px;
}
/* A simple account has seven metrics, with no place reserved for a balance. */
.metric-cells[data-columns="4"] > :deep(:last-child:nth-child(7)) { grid-column: span 2; }
@container (max-width: 49rem) {
  .metric-cells[data-columns="5"] { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .metric-cells[data-columns="5"] > :deep(:last-child) { grid-column: span 2; }
}
@container (max-width: 42rem) {
  .metric-cells[data-columns="4"] { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@container (max-width: 31rem) {
  .metric-cells[data-columns="3"] { grid-template-columns: minmax(0, 1fr); }
}
</style>
