<template>
  <USwitch
    :model-value="modelValue"
    size="xl"
    class="inline-flex shrink-0 align-middle"
    :ui="{
      base: 'cursor-pointer data-[state=checked]:bg-[var(--sources-button-from)] disabled:cursor-not-allowed disabled:opacity-50',
      thumb: 'bg-white shadow data-[state=checked]:bg-[var(--sources-button-foreground)]'
    }"
    @update:model-value="$emit('update:modelValue', $event)"
  />
</template>

<script setup lang="ts">
import USwitch from '@nuxt/ui/components/Switch.vue'

defineProps<{
  modelValue: boolean
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
}>()
</script>
