<script setup lang="ts">
import USwitch from "@nuxt/ui/components/Switch.vue";

defineProps<{ modelValue: boolean; disabled?: boolean }>();
defineEmits<{ "update:modelValue": [value: boolean] }>();
</script>

<template>
  <USwitch
    size="xl"
    class="portal-switch"
    :model-value="modelValue"
    :disabled="disabled"
    @update:model-value="$emit('update:modelValue', $event)"
  />
</template>

<style scoped>
.portal-switch :deep([aria-checked="true"] [data-slot="thumb"]) {
  background: var(--sources-button-foreground);
}
</style>
