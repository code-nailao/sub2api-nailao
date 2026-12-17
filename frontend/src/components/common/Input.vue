<template>
  <div class="w-full">
    <label v-if="label" :for="inputId" class="input-label mb-1.5 block">
      {{ label }}
      <span v-if="required" class="text-red-500">*</span>
    </label>
    <UInput
      :id="inputId"
      ref="field"
      :type="type"
      :inputmode="inputmode"
      :model-value="String(modelValue ?? '')"
      :disabled="disabled"
      :required="required"
      :placeholder="placeholder || ''"
      :autocomplete="autocomplete"
      :readonly="readonly"
      :aria-invalid="error ? true : undefined"
      :aria-describedby="error || hint ? messageId : undefined"
      variant="none"
      class="flex w-full"
      :ui="{
        base: [
          'input border bg-default h-[var(--su-control-height)] px-3 py-1.5 text-sm placeholder:text-muted disabled:opacity-60',
          $slots.prefix && 'ps-11',
          $slots.suffix && 'pe-11',
          error && 'input-error border-error! ring-2 ring-error/20'
        ],
        leading: 'pointer-events-none ps-3.5 text-dimmed',
        trailing: 'pe-3 text-dimmed'
      }"
      @input="onInput"
      @change="$emit('change', ($event.target as HTMLInputElement).value)"
      @blur="$emit('blur', $event)"
      @focus="$emit('focus', $event)"
      @keyup.enter="$emit('enter', $event)"
    >
      <template v-if="$slots.prefix" #leading><slot name="prefix" /></template>
      <template v-if="$slots.suffix" #trailing><slot name="suffix" /></template>
    </UInput>
    <p v-if="error" :id="messageId" class="input-error-text mt-1.5 text-red-600 dark:text-red-400">{{ error }}</p>
    <p v-else-if="hint" :id="messageId" class="input-hint mt-1.5">{{ hint }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, useId, useTemplateRef } from 'vue'
import UInput from '@nuxt/ui/components/Input.vue'

interface Props {
  modelValue: string | number | null | undefined
  type?: string
  inputmode?: 'decimal' | 'numeric' | 'text' | 'email' | 'tel' | 'url' | 'search' | 'none'
  label?: string
  placeholder?: string
  disabled?: boolean
  required?: boolean
  readonly?: boolean
  error?: string
  hint?: string
  id?: string
  autocomplete?: string
}

const props = withDefaults(defineProps<Props>(), {
  type: 'text',
  disabled: false,
  required: false,
  readonly: false
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'change', value: string): void
  (e: 'blur', event: FocusEvent): void
  (e: 'focus', event: FocusEvent): void
  (e: 'enter', event: KeyboardEvent): void
}>()

const field = useTemplateRef<{ inputRef: HTMLInputElement | null }>('field')
const uid = useId()
const inputId = computed(() => props.id ?? uid)
const messageId = `${uid}-message`

// Read the DOM value before UInput coerces numeric strings to numbers.
const onInput = (event: Event) => {
  emit('update:modelValue', (event.target as HTMLInputElement).value)
}

defineExpose({
  focus: () => field.value?.inputRef?.focus(),
  select: () => field.value?.inputRef?.select()
})
</script>
