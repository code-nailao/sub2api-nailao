<template>
  <form
    role="search"
    :aria-label="lookupText('inputLabel')"
    autocomplete="off"
    class="card flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2.5 sm:px-4"
    @submit.prevent="emit('search', input?.value ?? draft)"
  >
    <div class="grid min-w-0 flex-1 basis-full grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-2 sm:flex-initial sm:basis-[29rem]">
      <label class="relative min-w-0">
        <Icon name="search" size="sm" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted" aria-hidden="true" />
        <input
          ref="input"
          v-model="draft"
          name="request_lookup"
          type="text"
          class="input h-9 min-w-0 pl-9 max-sm:text-base"
          :class="{ 'input-error': invalid }"
          :aria-label="lookupText('inputLabel')"
          :aria-describedby="messageId"
          :aria-invalid="invalid || undefined"
          :placeholder="lookupText('placeholder')"
          autocapitalize="off"
          spellcheck="false"
          enterkeyhint="search"
          @paste="searchPastedId"
        />
      </label>
      <button type="submit" class="btn btn-secondary h-9 whitespace-nowrap">{{ lookupText('search') }}</button>
      <button type="button" class="btn btn-ghost h-9 whitespace-nowrap" :disabled="!clearable" @click="clear">
        {{ lookupText('clear') }}
      </button>
    </div>
    <div class="flex min-h-10 min-w-0 flex-1 basis-full items-center justify-between gap-3 text-xs leading-5 sm:min-h-5 lg:basis-[18rem]">
      <p
        :id="messageId"
        :role="invalid ? 'alert' : 'status'"
        :class="invalid ? 'text-error' : 'text-muted'"
        class="min-w-0"
      >{{ message }}</p>
      <RouterLink :to="diagnosticsTo" class="shrink-0 rounded text-toned underline-offset-4 hover:text-highlighted hover:underline focus-visible:ring-2 focus-visible:ring-primary">
        {{ diagnosticsLabel }}
      </RouterLink>
    </div>
  </form>
</template>

<script setup lang="ts">
import { ref, useId } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { useUsageLookupText } from './messages'

defineProps<{
  clearable: boolean
  diagnosticsTo: RouteLocationRaw
  diagnosticsLabel: string
  invalid: boolean
  message: string
}>()
const draft = defineModel<string>({ required: true })
const emit = defineEmits<{ search: [value: string]; clear: [] }>()
const { t: lookupText } = useUsageLookupText()
const input = ref<HTMLInputElement>()
const messageId = useId()

function searchPastedId(event: ClipboardEvent) {
  const pasted = event.clipboardData?.getData('text/plain')
  if (!pasted) return
  event.preventDefault()
  emit('search', pasted)
}

function clear() {
  emit('clear')
  input.value?.focus()
}
</script>
