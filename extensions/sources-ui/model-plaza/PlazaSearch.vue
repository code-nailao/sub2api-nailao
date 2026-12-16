<template>
  <div class="plaza-search relative min-w-0 max-w-full">
    <svg class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-gray-500 dark:text-dark-400" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
      <circle cx="11" cy="11" r="6.5" /><path stroke-linecap="round" d="m16 16 4 4" />
    </svg>
    <input
      ref="input"
      v-model="query"
      type="text"
      :placeholder="translate('modelPlaza.filters.searchPlaceholder')"
      :aria-label="translate('modelPlaza.filters.searchPlaceholder')"
      enterkeyhint="search"
      class="input w-full"
      @keydown.esc="onEscape"
    />
    <button
      v-if="query"
      type="button"
      class="absolute inset-y-0 right-0 flex items-center justify-center text-gray-500 hover:text-gray-900 dark:text-dark-400 dark:hover:text-white"
      :aria-label="translate('modelPlaza.toolbar.clearSearch')"
      @click="clear"
    >
      <svg class="h-4 w-4" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
        <path stroke-linecap="round" d="m6 6 12 12M18 6 6 18" />
      </svg>
    </button>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import type { PlazaTranslate } from './tableMessages'

defineProps<{ translate: PlazaTranslate }>()
const query = defineModel<string>({ required: true })
const input = ref<HTMLInputElement | null>(null)

function clear() {
  query.value = ''
  input.value?.focus()
}

function onEscape(event: KeyboardEvent) {
  if (event.isComposing || !query.value) return
  event.preventDefault()
  event.stopPropagation()
  clear()
}

defineExpose({ clear })
</script>

<style scoped>
.plaza-search { --search-size: var(--su-control-height); }
.plaza-search .input {
  min-height: var(--search-size);
  padding: 0.375rem var(--search-size) 0.375rem 2.25rem;
  border-radius: var(--su-control-radius);
  font-size: 0.8125rem;
  background: var(--console-surface);
  color: var(--console-strong);
  transition: border-color var(--su-transition), box-shadow var(--su-transition);
}
.plaza-search .input::placeholder { color: var(--console-muted); }
.plaza-search .input:not(:focus) { border-color: var(--ui-border-accented); }
.plaza-search button {
  width: var(--search-size);
  border-radius: var(--su-control-radius);
}
.plaza-search button:focus-visible {
  outline: 2px solid var(--color-primary-600);
  outline-offset: -3px;
}
.dark .plaza-search button:focus-visible { outline-color: var(--color-primary-300); }
@media (max-width: 767px) {
  .plaza-search { --search-size: 2.75rem; }
  .plaza-search .input { font-size: 1rem; }
}
@media (prefers-reduced-motion: reduce) {
  .plaza-search .input { transition: none; }
}
</style>
