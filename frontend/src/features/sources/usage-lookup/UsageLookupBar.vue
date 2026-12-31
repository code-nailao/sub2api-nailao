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
        :aria-describedby="message ? messageId + ' ' + helpId : helpId"
        :aria-invalid="invalid || undefined"
        :placeholder="lookupText(mode === 'prefix' ? 'prefixPlaceholder' : 'placeholder')"
        :title="showHelp ? undefined : helpTitle"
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
      v-if="message"
      :id="messageId"
      :role="invalid ? 'alert' : 'status'"
      class="mt-1.5 text-xs leading-5 [overflow-wrap:anywhere]"
      :class="invalid ? 'text-error' : 'text-muted'"
    >{{ message }}</p>
    <p
      v-show="showHelp && !invalid"
      ref="help"
      :id="helpId"
      class="absolute left-0 z-40 w-[min(22rem,100%)] space-y-1 overflow-y-auto overscroll-contain rounded-lg border border-default bg-default p-2 text-xs leading-5 text-muted shadow-md [overflow-wrap:anywhere] sm:w-[22rem]"
      :class="below ? 'top-full mt-2' : 'bottom-full mb-2'"
      :style="{ maxHeight: helpMaxHeight }"
    >
      <span class="block font-medium text-default">{{ lookupText(mode === 'prefix' ? 'prefixHelp' : 'billingId') }}</span>
      <span v-if="mode === 'exact'" class="block">{{ lookupText('examples') }}</span>
      <span class="block">{{ lookupText(mode === 'prefix' ? 'prefixExact' : 'historyCoverage') }}</span>
      <span class="block">{{ lookupText(diagnosticsLabel ? 'adminHelp' : 'help') }} {{ lookupText('shortcuts') }}</span>
    </p>
  </form>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { useUsageLookupText } from './messages'

const props = defineProps<{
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
const { t: lookupText, locale } = useUsageLookupText()
const input = ref<HTMLInputElement>()
const showHelp = ref(false)
const inputId = useId()
const messageId = useId()
const helpId = useId()
const help = ref<HTMLElement>()
const below = ref(false)
const helpMaxHeight = ref<string>()
function placeHelp() {
  const panel = help.value
  if (!showHelp.value || props.invalid || !panel?.parentElement) return
  const box = panel.parentElement.getBoundingClientRect()
  const viewport = window.visualViewport
  const top = viewport?.offsetTop ?? 0
  const above = box.top - top - 8
  const under = top + (viewport?.height ?? window.innerHeight) - box.bottom - 8
  const height = panel.scrollHeight + panel.offsetHeight - panel.clientHeight
  below.value = above < height && under > above
  helpMaxHeight.value = Math.max(0, below.value ? under : above) + 'px'
}
watch([showHelp, mode, () => locale?.value, () => props.invalid, () => props.message], (_, __, cleanup) => {
  if (!showHelp.value || props.invalid) return
  // Measure after v-show and follow the visible viewport while the keyboard is open.
  void nextTick(placeHelp)
  const viewport = window.visualViewport ?? window
  viewport.addEventListener('resize', placeHelp)
  cleanup(() => viewport.removeEventListener('resize', placeHelp))
})
const helpTitle = computed(() => mode.value === 'prefix'
  ? lookupText('prefixHelp') + ' ' + lookupText('prefixExact')
  : lookupText('billingId') + ' ' + lookupText('historyCoverage'))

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
