<template>
  <span
    :title="name"
    class="inline-flex max-w-full items-center rounded bg-indigo-100 px-2 py-0.5 text-xs font-medium text-indigo-800 dark:bg-indigo-900 dark:text-indigo-200"
  >
    <bdi class="min-w-0" :class="compact ? 'max-w-44 truncate md:max-w-28 xl:max-w-44' : 'whitespace-normal [overflow-wrap:anywhere]'">{{ name }}</bdi>
  </span>
</template>

<script setup lang="ts">
defineProps<{ name: string; compact?: boolean }>()
</script>
