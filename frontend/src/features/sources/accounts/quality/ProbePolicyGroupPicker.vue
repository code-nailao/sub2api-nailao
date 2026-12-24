<script setup lang="ts">
import { computed, ref, useId, useTemplateRef, watch } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UPopover from '@nuxt/ui/components/Popover.vue'
import Icon from '@/components/icons/Icon.vue'
import { isImeKey } from '@/features/sources/keys/keyboard'
import type { ProbePolicyGroup } from './probePolicy'
import { useProbePolicyText } from './probePolicyMessages'

const props = defineProps<{ groups?: ProbePolicyGroup[]; loading: boolean; disabled: boolean }>()
const selected = defineModel<number[]>({ required: true })
const emit = defineEmits<{ retry: [] }>()
const { tr } = useProbePolicyText()
const uid = useId()
const open = ref(false)
const search = ref('')
const searchInput = useTemplateRef<HTMLInputElement>('searchInput')
const list = useTemplateRef<HTMLElement>('list')
const listHeight = ref<string>()
let touch = false
const label = computed(() => {
  const ids = new Set(selected.value)
  return props.groups?.filter(group => ids.has(group.id)).map(group => group.name).join(' / ')
})
const filtered = computed(() => {
  const query = search.value.trim().toLowerCase()
  return props.groups?.filter(group => group.name.toLowerCase().includes(query)) ?? []
})
watch(open, () => { search.value = '' })
watch(search, (query, previous) => {
  if (!query) listHeight.value = undefined
  else if (!previous && list.value) listHeight.value = list.value.offsetHeight + 'px'
  if (list.value) list.value.scrollTop = 0
})
watch(() => props.disabled, disabled => { if (disabled) open.value = false })

function onOpenAutoFocus(event: Event) {
  if (!touch) return
  event.preventDefault()
  list.value?.focus({ preventScroll: true })
  touch = false
}

function navigate(event: KeyboardEvent) {
  if (isImeKey(event) || !['ArrowDown', 'ArrowUp', 'Enter'].includes(event.key)) return
  const boxes = Array.from(list.value?.querySelectorAll<HTMLInputElement>('input[type=checkbox]') ?? [])
  const index = boxes.indexOf(event.target as HTMLInputElement)
  event.preventDefault()
  if (event.key === 'Enter') {
    if (!event.repeat) boxes[Math.max(0, index)]?.click()
    return
  }
  const next = event.key === 'ArrowDown' ? index + 1 : index < 0 ? boxes.length - 1 : index - 1
  const target = boxes[next] ?? searchInput.value
  target?.focus()
}
</script>

<template>
  <div class="space-y-1.5 border-b border-default py-3">
    <div class="flex min-w-0 items-center gap-4">
      <label :for="uid + '-group-picker'" class="shrink-0 font-medium text-highlighted">{{ tr('groupLabel') }}</label>
      <div v-if="!loading && !groups?.length" class="flex min-h-9 flex-wrap items-center gap-2 text-xs">
        <span :role="groups ? 'status' : 'alert'" :class="groups ? 'text-muted' : 'text-error'">{{ tr(groups ? 'noGroups' : 'groupsFailed') }}</span>
        <UButton type="button" size="sm" color="neutral" variant="outline" @click="emit('retry')">{{ tr('retry') }}</UButton>
      </div>
      <UPopover v-else v-model:open="open" modal
        :content="{ align: 'start', sideOffset: 4, prioritizePosition: true, onOpenAutoFocus, onEscapeKeyDown: e => { if (isImeKey(e)) e.preventDefault() } }"
        :ui="{ content: 'z-[100000020] flex max-h-[var(--reka-popover-content-available-height)] w-[var(--reka-popover-trigger-width)] min-w-[min(18rem,calc(100vw-1rem))] flex-col overflow-hidden rounded-[var(--su-panel-radius)] shadow-lg data-[state=closed]:animate-none motion-reduce:animate-none!' }">
        <UButton :id="uid + '-group-picker'" type="button" color="neutral" variant="outline" :title="label"
          :aria-label="tr('groupLabel') + ' · ' + (label || tr('groupPlaceholder'))" :aria-describedby="uid + '-group-hint'"
          :disabled="loading || disabled" :aria-busy="loading"
          class="select-trigger min-h-[var(--su-control-height)] min-w-0 flex-1 justify-between gap-2 border border-default bg-default px-3 text-sm font-normal ring-0 hover:border-accented hover:bg-default focus-visible:ring-primary"
          @pointerdown="touch = $event.pointerType === 'touch'" @keydown.down.prevent="open = true" @keydown.up.prevent="open = true">
          <span class="min-w-0 flex-1 truncate text-left" :class="label ? 'text-highlighted' : 'text-muted'">{{ label || tr('groupPlaceholder') }}</span>
          <span v-if="selected.length" class="shrink-0 text-xs tabular-nums text-muted">{{ tr('groupCount', { count: selected.length }) }}</span>
          <Icon name="chevronDown" size="md" aria-hidden="true" class="shrink-0 text-dimmed motion-safe:transition-transform" :class="{ 'rotate-180': open }" />
        </UButton>
        <template #content>
          <div class="flex min-h-0 flex-col" @keydown="navigate">
            <div class="relative shrink-0 border-b border-default">
              <Icon name="search" size="sm" aria-hidden="true" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-dimmed" />
              <input ref="searchInput" v-model="search" type="search" autocomplete="off" :aria-label="tr('groupSearch')" :placeholder="tr('groupSearch')"
                class="min-h-11 w-full bg-transparent pl-9 pr-3 text-base text-highlighted focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary sm:text-sm" />
            </div>
            <div ref="list" role="group" tabindex="-1" :aria-label="tr('groupLabel')" :style="{ height: listHeight }"
              class="min-h-0 max-h-60 overflow-y-auto overscroll-contain py-1 outline-none [scrollbar-gutter:stable]">
              <label v-for="group in filtered" :key="group.id"
                class="flex min-h-11 cursor-pointer items-center gap-2.5 px-3 py-2 text-sm hover:bg-elevated focus-within:ring-2 focus-within:ring-inset focus-within:ring-primary motion-safe:transition-colors"
                :class="{ 'bg-primary/5': selected.includes(group.id) }">
                <input v-model="selected" type="checkbox" :value="group.id" class="size-4 shrink-0 cursor-pointer accent-primary" />
                <span class="text-highlighted [overflow-wrap:anywhere]">{{ group.name }}</span>
              </label>
              <p v-if="!filtered.length" role="status" class="px-3 py-4 text-center text-sm text-muted">{{ tr('noMatchGroup') }}</p>
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-2 border-t border-default px-3 py-2">
            <span role="status" class="mr-auto text-xs tabular-nums text-muted">{{ tr('groupCount', { count: selected.length }) }}</span>
            <UButton type="button" size="sm" color="neutral" variant="ghost" :disabled="!selected.length" @click="selected = []">{{ tr('clearGroups') }}</UButton>
            <UButton type="button" size="sm" @click="open = false">{{ tr('done') }}</UButton>
          </div>
        </template>
      </UPopover>
    </div>
    <p :id="uid + '-group-hint'" class="text-xs leading-5 text-muted">{{ tr('groupHint') }}</p>
  </div>
</template>
