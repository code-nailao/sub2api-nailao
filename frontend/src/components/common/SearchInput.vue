<template>
  <div class="relative w-full">
    <UInput
      ref="searchInputRef"
      :model-value="displayValue"
      :placeholder="placeholder"
      :aria-label="placeholder"
      variant="none"
      class="flex w-full"
      :ui="{
        base: 'input min-w-0 border bg-default h-[var(--su-control-height)] px-3 py-1.5 ps-10 text-sm placeholder:text-muted',
        leading: 'pointer-events-none ps-3 text-dimmed'
      }"
      v-bind="inputEvents"
    >
      <template #leading>
        <Icon name="search" size="md" aria-hidden="true" />
      </template>
    </UInput>
  </div>
</template>

<script setup lang="ts">
import UInput from '@nuxt/ui/components/Input.vue'
import { useDebounceFn } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'
import { useSearchInputEvents } from './useSearchInputEvents'

const props = withDefaults(defineProps<{
  modelValue: string
  placeholder?: string
  debounceMs?: number
}>(), {
  placeholder: 'Search...',
  debounceMs: 300
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'search', value: string): void
}>()

const debouncedEmitSearch = useDebounceFn((value: string) => {
  emit('search', value)
}, props.debounceMs)

const { searchInputRef, displayValue, inputEvents } = useSearchInputEvents(
  () => props.modelValue,
  (value) => {
    emit('update:modelValue', value)
    debouncedEmitSearch(value)
  }
)
</script>
