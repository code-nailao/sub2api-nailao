<template>
  <form
    role="search"
    :aria-label="lookupText('inputLabel')"
    autocomplete="off"
    class="relative min-w-0"
    @submit.prevent="submit(input?.value ?? draft)"
  >
    <div class="flex flex-wrap items-baseline justify-between gap-x-2">
      <label :for="inputId" class="input-label">{{ lookupText('inputLabel') }}</label>
      <RouterLink
        v-if="diagnosticsTo"
        :to="diagnosticsTo"
        class="mb-1.5 rounded text-xs text-primary hover:underline focus-visible:ring-2 focus-visible:ring-primary"
      >{{ diagnosticsLabel }}</RouterLink>
    </div>
    <div class="relative">
      <input
        :id="inputId"
        ref="input"
        v-model="draft"
        name="request_lookup"
        type="text"
        class="input min-w-0 truncate max-sm:text-base"
        :class="[clearable ? 'pr-16' : 'pr-9', { 'input-error': invalid }]"
        :aria-describedby="messageId"
        :aria-invalid="invalid || undefined"
        :placeholder="lookupText('placeholder')"
        :title="lookupText('examples')"
        @focus="showHelp = true"
        @blur="showHelp = false"
        @input="showHelp = true"
        autocapitalize="off"
        spellcheck="false"
        enterkeyhint="search"
        @paste="searchPastedId"
        @keydown.esc.prevent="clear"
      />
      <div class="absolute inset-y-0 right-0 flex items-stretch">
        <button
          v-if="clearable"
          type="button"
          class="grid w-8 place-items-center rounded text-muted hover:text-highlighted"
          :title="lookupText('clear')"
          :aria-label="lookupText('clear')"
          @click="clear"
        ><Icon name="x" size="sm" aria-hidden="true" /></button>
        <button
          type="submit"
          class="grid w-9 place-items-center rounded text-primary hover:bg-primary/10"
          :title="lookupText('search')"
          :aria-label="lookupText('search')"
        ><Icon name="search" size="sm" aria-hidden="true" /></button>
      </div>
    </div>
    <p
      v-show="message || showHelp"
      :id="messageId"
      :role="invalid ? 'alert' : 'status'"
      class="mt-1.5 text-xs leading-5 [overflow-wrap:anywhere]"
      :class="[
        invalid ? 'text-error' : 'text-muted',
        !invalid && !message && 'absolute bottom-full left-0 z-40 mb-2 w-[min(20rem,100%)] rounded-lg border border-default bg-default p-2 shadow-md sm:w-80',
      ]"
    >
      <template v-if="message">{{ message }}</template>
      <template v-else>
        <span class="block font-medium text-default">{{ lookupText('examples') }}</span>
        {{ lookupText(diagnosticsTo ? 'adminHelp' : 'help') }}
      </template>
    </p>
  </form>
</template>

<script setup lang="ts">
import { ref, useId } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { useUsageLookupText } from './messages'

defineProps<{
  clearable: boolean
  diagnosticsTo?: RouteLocationRaw
  diagnosticsLabel?: string
  invalid: boolean
  message?: string
}>()
const draft = defineModel<string>({ required: true })
const emit = defineEmits<{ search: [value: string]; clear: [] }>()
const { t: lookupText } = useUsageLookupText()
const input = ref<HTMLInputElement>()
const showHelp = ref(false)
const inputId = useId()
const messageId = useId()

function submit(value: string) {
  showHelp.value = false
  if (!value.trim()) clear()
  else emit('search', value)
}

function searchPastedId(event: ClipboardEvent) {
  const pasted = event.clipboardData?.getData('text/plain')
  if (!pasted) return
  event.preventDefault()
  // Preserve an operator typed before pasting the ID.
  const operator = input.value?.selectionStart === 1 && /^[=^]$/.test(draft.value) ? draft.value : ''
  submit(operator + pasted.trim())
}

function clear() {
  emit('clear')
  input.value?.focus()
  showHelp.value = false
}
</script>
