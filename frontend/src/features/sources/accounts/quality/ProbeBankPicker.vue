<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UPopover from '@nuxt/ui/components/Popover.vue'
import Icon from '@/components/icons/Icon.vue'
import { isImeKey } from '@/features/sources/keys/keyboard'
import type { ProbeBank } from './api'
import { bankLabel } from './probeBank'
import { useProbeText } from './probeMessages'

const props = defineProps<{
  id: string
  banks?: ProbeBank[]
  modelValue: number[]
  limit: number
  disabled: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [ids: number[]] }>()
const { tr } = useProbeText()
const open = ref(false)
const draft = ref<number[]>([])
const query = ref('')
const search = useTemplateRef<HTMLInputElement>('search')
const options = useTemplateRef<HTMLElement>('options')
const searchHeight = ref<string>()
let composing = false
let touch = false

const byId = computed(() => new Map(props.banks?.map(b => [b.id, b])))
const missing = computed(() => props.banks ? props.modelValue.filter(id => !byId.value.has(id)) : [])
const label = computed(() => {
  const first = props.modelValue[0]
  if (!props.banks || !first) return tr('chooseBank')
  return byId.value.get(first)?.name ?? tr('unavailableBank', { id: first })
})
const count = computed(() => props.modelValue.length > 1 ? tr('bankCount', { n: props.modelValue.length }) : '')
const title = computed(() => props.modelValue.map(id => {
  const bank = byId.value.get(id)
  return bank ? bankLabel(bank) : tr('unavailableBank', { id })
}).join('\n'))
// Keep the source order (including missing entries) stable while checking boxes.
const rows = computed(() => [
  ...missing.value.map(id => ({ id, name: tr('unavailableBank', { id }), detail: '' })),
  ...(props.banks ?? []).map(b => ({ id: b.id, name: b.name, detail: [b.version, b.category].filter(Boolean).join(' · ') }))
])
const filtered = computed(() => {
  const term = query.value.trim().toLowerCase()
  return term ? rows.value.filter(row => (row.name + ' ' + row.detail).toLowerCase().includes(term)) : rows.value
})
const canApply = computed(() => draft.value.length > 0 && draft.value.length <= props.limit &&
  draft.value.every(id => byId.value.has(id)))

function setOpen(value: boolean) {
  if (value && props.disabled) return
  if (value && !open.value) {
    draft.value = [...props.modelValue]
    query.value = ''
    composing = false
  }
  open.value = value
}
function apply() {
  if (!open.value || props.disabled || !canApply.value) return
  setOpen(false)
  emit('update:modelValue', [...draft.value])
}
watch([() => props.modelValue, () => props.banks, () => props.disabled], () => setOpen(false))
// In particular, an upward-opening popover must not move under the pointer.
watch(query, (text, previous) => {
  if (!text) searchHeight.value = undefined
  else if (!previous && options.value) searchHeight.value = options.value.offsetHeight + 'px'
  if (options.value) options.value.scrollTop = 0
})

function onOpenAutoFocus(event: Event) {
  if (!touch) return
  event.preventDefault()
  options.value?.focus({ preventScroll: true })
  touch = false
}
function guardIme(event: KeyboardEvent) {
  if (composing || isImeKey(event)) event.preventDefault()
}
function navigate(event: KeyboardEvent) {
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

<template>
  <UPopover
    :open="open" modal
    :content="{ align: 'start', sideOffset: 4, prioritizePosition: true, onEscapeKeyDown: guardIme, onOpenAutoFocus }"
    :ui="{ content: 'z-[100000020] flex max-h-[var(--reka-popover-content-available-height)] w-[var(--reka-popover-trigger-width)] min-w-[min(18rem,calc(100vw-1rem))] flex-col overflow-hidden rounded-[var(--su-panel-radius)] shadow-lg data-[state=closed]:animate-none motion-reduce:animate-none!' }"
    @update:open="setOpen"
  >
    <UButton
      :id="id" type="button" color="neutral" variant="outline" :disabled="disabled"
      :title="banks ? title : undefined" :aria-label="[tr('bank'), label, count].filter(Boolean).join(' · ')"
      :aria-invalid="!!missing.length || undefined"
      class="select-trigger min-h-[var(--su-control-height)] w-full justify-between gap-2 rounded-[var(--su-control-radius)] border border-default bg-default px-3 py-1.5 text-sm font-normal text-highlighted ring-0 hover:border-accented hover:bg-default focus-visible:ring-primary"
      :class="{ 'border-error!': missing.length, 'border-primary': open }"
      @pointerdown="touch = $event.pointerType === 'touch'"
      @keydown.down.prevent="setOpen(true)" @keydown.up.prevent="setOpen(true)"
    >
      <span class="min-w-0 flex-1 truncate text-left">{{ label }}</span>
      <span v-if="count" class="shrink-0 text-xs tabular-nums text-muted">{{ count }}</span>
      <Icon name="chevronDown" size="md" aria-hidden="true" class="shrink-0 text-dimmed motion-safe:transition-transform" :class="{ 'rotate-180': open }" />
    </UButton>
    <template #content>
      <div class="relative shrink-0 border-b border-default">
        <Icon name="search" size="sm" aria-hidden="true" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-dimmed" />
        <input
          ref="search" v-model="query" type="text" autocomplete="off"
          :aria-label="tr('searchBank')" :placeholder="tr('searchBank')"
          class="min-h-11 w-full bg-transparent pl-9 pr-3 text-base text-highlighted placeholder:text-muted focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary sm:text-sm"
          @compositionstart="composing = true" @compositionend="composing = false" @change="composing = false" @keydown="navigate"
        />
      </div>
      <div
        ref="options" role="group" tabindex="-1" :aria-label="tr('chooseBank')" @keydown="navigate"
        class="min-h-0 max-h-64 overflow-y-auto overscroll-contain py-1 [scrollbar-gutter:stable]" :style="{ height: searchHeight }"
      >
        <label
          v-for="row in filtered" :key="row.id"
          class="flex min-h-11 cursor-pointer items-center gap-2.5 px-3 py-2 text-sm hover:bg-elevated focus-within:ring-2 focus-within:ring-inset focus-within:ring-primary has-disabled:cursor-not-allowed has-disabled:opacity-50 motion-safe:transition-colors"
          :class="{ 'bg-primary/5': draft.includes(row.id) }"
        >
          <input v-model="draft" type="checkbox" :value="row.id" class="size-4 shrink-0 cursor-[inherit] accent-primary"
            :disabled="draft.length >= limit && !draft.includes(row.id)" />
          <span class="min-w-0 [overflow-wrap:anywhere]" :class="byId.has(row.id) ? 'text-highlighted' : 'text-error'">
            {{ row.name }}
            <span v-if="row.detail" class="block text-xs text-muted">{{ row.detail }}</span>
          </span>
        </label>
        <p v-if="!filtered.length" role="status" class="px-3 py-4 text-center text-sm text-muted">{{ tr('noBankMatch') }}</p>
      </div>
      <div class="flex shrink-0 items-center gap-2 border-t border-default px-3 py-2">
        <span role="status" class="mr-auto text-xs tabular-nums" :class="canApply ? 'text-muted' : 'text-error'">
          {{ draft.length ? tr('bankSelection', { n: draft.length, max: limit }) : tr('needBank') }}
        </span>
        <UButton type="button" size="sm" color="neutral" variant="ghost" @click="setOpen(false)">{{ tr('cancel') }}</UButton>
        <UButton type="button" size="sm" :disabled="!canApply" @click="apply">{{ tr('done') }}</UButton>
      </div>
    </template>
  </UPopover>
</template>
