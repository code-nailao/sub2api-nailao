<script setup lang="ts">
import { useId } from 'vue'
import Toggle from '@/components/common/Toggle.vue'

defineProps<{ label: string; hint: string; spaced?: boolean; section?: boolean }>()
const enabled = defineModel<boolean>({ required: true })
const id = useId()
</script>

<template>
  <div
    :class="section
      ? 'border-t border-gray-200 pt-4 dark:border-dark-600'
      : 'rounded-lg border border-gray-200 p-4 dark:border-dark-600'"
  >
    <div class="flex items-center justify-between" :class="{ 'mb-3': section || spaced }">
      <div>
        <p :id="`${id}-label`" class="input-label mb-0">{{ label }}</p>
        <p :id="`${id}-hint`" class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ hint }}</p>
      </div>
      <Toggle v-model="enabled" :aria-labelledby="`${id}-label`" :aria-describedby="`${id}-hint`" />
    </div>
    <slot v-if="enabled" />
    <slot name="footer" />
  </div>
</template>
