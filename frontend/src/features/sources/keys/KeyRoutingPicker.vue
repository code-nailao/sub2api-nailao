<template>
  <UPopover
    :open="open"
    modal
    :content="{ align: 'start', sideOffset: 4, prioritizePosition: true, onEscapeKeyDown: guardIme }"
    :ui="{ content: 'z-[100000020] flex max-h-[var(--reka-popover-content-available-height)] w-[var(--reka-popover-trigger-width)] flex-col overflow-hidden rounded-[var(--su-panel-radius)] shadow-lg data-[state=closed]:animate-none motion-reduce:animate-none!' }"
    @update:open="setOpen"
  >
    <UButton
      id="key-form-group"
      type="button"
      color="neutral"
      variant="outline"
      class="select-trigger min-h-[var(--su-control-height)] w-full justify-between gap-2 border border-default bg-default px-3 py-1.5 text-sm font-normal text-muted ring-0 hover:border-accented hover:bg-default focus-visible:ring-primary"
      aria-describedby="key-routing-status"
      data-tour="key-form-group"
      data-test="smart-route-add"
      @keydown.down.prevent="setOpen(true)"
      @keydown.up.prevent="setOpen(true)"
    >
      <span class="truncate">{{ t(groups.length ? 'keys.routing.add' : 'keys.routing.empty') }}</span>
      <Icon name="chevronDown" size="md" aria-hidden="true" class="shrink-0 motion-safe:transition-transform" :class="{ 'rotate-180': open }" />
    </UButton>
    <template #content>
      <div class="relative shrink-0 border-b border-default">
        <Icon name="search" size="sm" aria-hidden="true" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-dimmed" />
        <input
          ref="search"
          v-model="query"
          type="text"
          autocomplete="off"
          :aria-label="t('keys.searchGroup')"
          :placeholder="t('keys.searchGroup')"
          class="min-h-11 w-full bg-transparent pl-9 pr-3 text-base text-highlighted placeholder:text-muted focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary sm:text-sm"
          data-test="smart-route-search"
          @compositionstart="composing = true"
          @compositionend="composing = false"
          @change="composing = false"
          @keydown="onKeydown"
        />
      </div>
      <div
        ref="options"
        role="group"
        :aria-label="t('keys.routing.add')"
        class="min-h-0 max-h-64 overflow-y-auto overscroll-contain py-1"
        :style="{ height: searchHeight }"
        @mousemove="focusedId = null"
        @pointerdown="focusedId = null"
        @keydown="onKeydown"
      >
        <label
          v-for="group in filtered"
          :key="group.id"
          class="flex min-h-11 items-start gap-2.5 px-3 py-2.5 focus-within:ring-2 focus-within:ring-inset focus-within:ring-primary"
          :class="[
            draft.includes(group.id) && 'bg-primary/5',
            disabled(group.id) ? 'cursor-not-allowed opacity-45' : 'cursor-pointer hover:bg-elevated'
          ]"
        >
          <input
            type="checkbox"
            :value="group.id"
            :checked="draft.includes(group.id)"
            :disabled="disabled(group.id)"
            class="mt-1 size-4 shrink-0 cursor-[inherit] accent-primary"
            @change="toggle(group.id)"
            @focus="onCandidateFocus($event, group.id)"
            @blur="focusedId = null"
          />
          <KeyGroupOption :group="group" :rates="rates" :show-checkmark="false" :keyboard-focused="focusedId === group.id" />
        </label>
        <p v-if="!filtered.length" role="status" class="px-3 py-5 text-center text-sm text-muted">
          {{ t(groups.length ? 'keys.noGroupFound' : 'keys.routing.empty') }}
        </p>
      </div>
      <div class="flex shrink-0 items-center gap-2 border-t border-default px-3 py-2">
        <span role="status" class="mr-auto text-xs tabular-nums text-muted" :class="atLimit && 'font-medium text-primary'">
          {{ t('keys.routing.total', { count: draft.length, max: MAX_ROUTE_GROUPS }) }}
        </span>
        <UButton type="button" size="sm" color="neutral" variant="ghost" data-test="smart-route-cancel" @click="setOpen(false)">
          {{ t('common.cancel') }}
        </UButton>
        <UButton type="button" size="sm" data-test="smart-route-done" @click="apply">
          {{ t('keys.routing.done') }}
        </UButton>
      </div>
    </template>
  </UPopover>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import UPopover from '@nuxt/ui/components/Popover.vue'
import KeyGroupOption from './KeyGroupOption.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Group } from '@/types'
import { MAX_ROUTE_GROUPS } from './keyRouting'
import { isImeKey } from './keyboard'

const props = defineProps<{ ids: number[]; groups: Group[]; rates: Record<number, number> }>()
const emit = defineEmits<{ change: [ids: number[]] }>()
const { t } = useI18n()
const open = ref(false)
const draft = ref<number[]>([])
const focusedId = ref<number | null>(null)
const query = ref('')
const search = ref<HTMLInputElement>()
const options = ref<HTMLElement>()
const searchHeight = ref<string>()
let composing = false
const atLimit = computed(() => draft.value.length >= MAX_ROUTE_GROUPS)
const disabled = (id: number) => atLimit.value && !draft.value.includes(id)
const filtered = computed(() => {
  const term = query.value.trim().toLowerCase()
  return term ? props.groups.filter(group =>
    group.name.toLowerCase().includes(term) || group.description?.toLowerCase().includes(term)
  ) : props.groups
})

function setOpen(value: boolean) {
  if (value && !open.value) {
    // Keep all providers in the draft. Only the current provider is editable here.
    draft.value = [...props.ids]
    focusedId.value = null
    query.value = ''
    composing = false
  }
  open.value = value
}

watch(() => props.ids, () => setOpen(false))

// A popup above the trigger would move the search field on every keystroke.
// Keep the unfiltered list height until the search is cleared.
watch(query, (text, previous) => {
  if (!text) searchHeight.value = undefined
  else if (!previous && options.value) searchHeight.value = `${options.value.offsetHeight}px`
  if (options.value) options.value.scrollTop = 0
})

function onCandidateFocus(event: FocusEvent, id: number) {
  // A pointer click also focuses its checkbox, but only keyboard navigation
  // should open details without explicitly targeting the hint.
  focusedId.value = (event.currentTarget as HTMLInputElement).matches(':focus-visible') ? id : null
}

function toggle(id: number) {
  if (id === props.ids[0] || disabled(id)) return
  const index = draft.value.indexOf(id)
  if (index >= 0) draft.value.splice(index, 1)
  else draft.value.push(id)
}

function apply() {
  if (!open.value) return
  // Preserve the order of existing candidates even after an uncheck/recheck.
  const kept = props.ids.filter((id, index) => !index || draft.value.includes(id))
  const added = draft.value.filter(id => !props.ids.includes(id) && props.groups.some(group => group.id === id))
  setOpen(false)
  if (added.length || kept.length !== props.ids.length) emit('change', [...kept, ...added])
}

function guardIme(event: KeyboardEvent) {
  if (composing || isImeKey(event)) event.preventDefault()
}

function onKeydown(event: KeyboardEvent) {
  if (composing || isImeKey(event) || !['ArrowDown', 'ArrowUp', 'Enter'].includes(event.key)) return
  event.preventDefault()
  const boxes = Array.from(options.value?.querySelectorAll<HTMLInputElement>('input:enabled') ?? [])
  const index = boxes.indexOf(event.target as HTMLInputElement)
  if (event.key === 'Enter') {
    if (!event.repeat) boxes[Math.max(0, index)]?.click()
    return
  }
  const next = event.key === 'ArrowDown' ? index + 1 : index < 0 ? boxes.length - 1 : index - 1
  const target = boxes[next] ?? search.value
  target?.focus()
}
</script>
