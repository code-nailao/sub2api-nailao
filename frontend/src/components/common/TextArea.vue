<template>
  <div class="w-full">
    <label v-if="label" :for="inputId" class="input-label mb-1.5 block">
      {{ label }}
      <span v-if="required" class="text-red-500">*</span>
    </label>
    <UTextarea
      :id="inputId"
      ref="field"
      :model-value="modelValue ?? ''"
      :disabled="disabled"
      :required="required"
      :placeholder="placeholder || ''"
      :readonly="readonly"
      :rows="Number(rows)"
      :aria-invalid="error ? true : undefined"
      :aria-describedby="error || hint ? messageId : undefined"
      variant="none"
      class="flex w-full"
      :ui="{
        base: [
          'input min-h-[80px] resize-y border bg-default px-3 py-2 text-sm placeholder:text-muted disabled:opacity-60',
          error && 'input-error border-error! ring-2 ring-error/20'
        ]
      }"
      @update:model-value="$emit('update:modelValue', $event)"
      @change="$emit('change', ($event.target as HTMLTextAreaElement).value)"
      @blur="$emit('blur', $event)"
      @focus="$emit('focus', $event)"
    />
    <p v-if="error" :id="messageId" class="input-error-text mt-1.5 text-red-600 dark:text-red-400">{{ error }}</p>
    <p v-else-if="hint" :id="messageId" class="input-hint mt-1.5">{{ hint }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, useId, useTemplateRef } from 'vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'

interface Props {
  modelValue: string | null | undefined
  label?: string
  placeholder?: string
  disabled?: boolean
  required?: boolean
  readonly?: boolean
  error?: string
  hint?: string
  id?: string
  rows?: number | string
}

const props = withDefaults(defineProps<Props>(), {
  disabled: false,
  required: false,
  readonly: false,
  rows: 3
})

defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'change', value: string): void
  (e: 'blur', event: FocusEvent): void
  (e: 'focus', event: FocusEvent): void
}>()

const field = useTemplateRef<{ textareaRef: HTMLTextAreaElement | null }>('field')
const uid = useId()
const inputId = computed(() => props.id ?? uid)
const messageId = `${uid}-message`

defineExpose({
  focus: () => field.value?.textareaRef?.focus(),
  select: () => field.value?.textareaRef?.select()
})
</script>
