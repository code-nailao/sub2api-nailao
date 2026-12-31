<template>
  <form
    role="search"
    :aria-label="lookupText('inputLabel')"
    autocomplete="off"
    class="@container relative min-w-0"
    @submit.prevent="submit(input?.value ?? draft)"
  >
    <div class="mb-1.5 flex flex-wrap items-center gap-x-1.5 gap-y-1">
      <label :for="inputId" class="input-label !mb-0">{{ lookupText('inputLabel') }}</label>
      <div class="inline-flex rounded-[var(--su-control-radius)] bg-elevated p-0.5 text-xs" role="radiogroup" :aria-label="lookupText('matchMode')">
        <label
          v-for="option in modes"
          :key="option"
          class="relative cursor-pointer rounded px-1.5 py-0.5 leading-4 focus-within:ring-2 focus-within:ring-primary"
          :class="mode === option ? 'bg-default font-medium text-primary shadow-sm' : 'text-muted hover:text-highlighted'"
        >
          <input v-model="mode" type="radio" class="sr-only" :name="inputId + '-mode'" :value="option" />
          {{ lookupText(option) }}
        </label>
      </div>
      <RouterLink
        v-if="diagnosticsTo"
        :to="diagnosticsTo"
        :title="diagnosticsLabel"
        class="ml-auto inline-flex items-center rounded text-xs text-primary hover:underline focus-visible:ring-2 focus-visible:ring-primary"
      >
        <Icon name="chart" size="sm" class="@min-[20rem]:hidden @min-[13rem]:[&:lang(zh)]:hidden" aria-hidden="true" />
        <span class="sr-only @min-[20rem]:not-sr-only @min-[13rem]:[&:lang(zh)]:not-sr-only">{{ diagnosticsLabel }}</span>
      </RouterLink>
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
        :placeholder="lookupText(mode === 'prefix' ? 'prefixPlaceholder' : 'placeholder')"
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
import { RouterLink, type RouteLocationRaw } from 'vue-router'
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
const mode = defineModel<'exact' | 'prefix'>('mode', { default: 'exact' })
const modes = ['exact', 'prefix'] as const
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
  if (pasted.trim()) submit(pasted.trim())
}

function clear() {
  emit('clear')
  input.value?.focus()
  showHelp.value = false
}
</script>
