<template>
  <div
    v-if="available || $slots['footer-controls']"
    data-recommendation-controls
    class="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-x-4 gap-y-2"
  >
    <div
      v-if="available"
      role="group"
      :aria-label="ariaLabel"
      class="inline-flex max-w-full flex-wrap gap-1 rounded-2xl bg-gray-50/90 p-1.5 ring-1 ring-inset ring-gray-200/60 dark:bg-dark-900/40 dark:ring-dark-700/60"
    >
      <button
        type="button"
        class="scope-button"
        :class="modelValue === 'recommended' ? 'scope-active' : 'scope-inactive'"
        :aria-pressed="modelValue === 'recommended'"
        @click="$emit('update:modelValue', 'recommended')"
      >{{ label }}</button>
      <button
        type="button"
        class="scope-button"
        :class="modelValue === 'all' ? 'scope-active' : 'scope-inactive'"
        :aria-pressed="modelValue === 'all'"
        @click="$emit('update:modelValue', 'all')"
      >{{ allLabel }}</button>
    </div>
    <slot name="footer-controls" />
  </div>
</template>

<script setup lang="ts">
import type { RecommendationScope } from './recommendationScope'

// The parent owns the initial selection. In particular, Main starts in "all".
withDefaults(defineProps<{
  modelValue: RecommendationScope
  available: boolean
  label: string
  allLabel?: string
  ariaLabel?: string
}>(), {
  allLabel: '全部分组',
  ariaLabel: '分组范围',
})

defineEmits<{ 'update:modelValue': [value: RecommendationScope] }>()
</script>

<style scoped>
.scope-button {
  @apply inline-flex min-h-8 max-w-full items-center justify-center break-words rounded-xl px-3 py-1.5 text-[13px] font-medium transition;
  overflow-wrap: anywhere;
}
.scope-active {
  @apply bg-primary-50 text-primary-700 ring-1 ring-inset ring-primary-300/70 shadow-sm dark:bg-primary-500/15 dark:text-primary-200 dark:ring-primary-500/40;
}
.scope-inactive {
  @apply text-gray-600 hover:bg-white hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-white;
}
.scope-button:focus-visible {
  @apply outline outline-2 outline-offset-2 outline-primary-500;
}
@media (max-width: 639px) {
  .scope-button { min-height: 44px; }
}
</style>
