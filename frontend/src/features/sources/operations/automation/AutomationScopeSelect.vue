<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import UPopover from '@nuxt/ui/components/Popover.vue'
import Icon from '@/components/icons/Icon.vue'
import { isImeKey } from '@/features/sources/keys/keyboard'
import type { Option } from './api'
import { useAutomationText } from './messages'

const props = defineProps<{ title: string; options: Option[]; limit: number; disabled?: boolean }>()
const ids = defineModel<number[]>({ required: true })
const { label } = useAutomationText()
const open = ref(false)
const query = ref('')
const list = ref<HTMLElement>()
const byID = computed(() => new Map(props.options.map(item => [item.id, item.name])))
const summary = computed(() => ids.value.map(id => byID.value.get(id) ?? `#${id}`).join(' / '))
const missing = ref<number[]>([])
watch(open, visible => {
  query.value = ''
  // Keep removed legacy IDs in place until close so adjacent options never move.
  if (visible) missing.value = ids.value.filter(id => !byID.value.has(id))
})
watch(() => props.disabled, disabled => { if (disabled) open.value = false })
watch(query, () => { if (list.value) list.value.scrollTop = 0 })
const options = computed(() => {
  const legacy = missing.value.filter(id => !byID.value.has(id)).map(id => ({ id, name: `#${id}` }))
  return [...props.options, ...legacy]
})
// Size from the unfiltered rows so an upward opening popover stays anchored during search.
const listHeight = computed(() => (Math.min(7, Math.max(1, options.value.length)) * 2.5 + 0.5) + 'rem')
const matches = computed(() => {
  const value = query.value.trim().toLowerCase()
  return options.value.filter(item => item.name.toLowerCase().includes(value) || String(item.id).includes(value))
})
function blocked(id: number) {
  return props.disabled || (!ids.value.includes(id) && (ids.value.length >= props.limit || !byID.value.has(id)))
}
function toggle(id: number) {
  if (blocked(id)) return
  if (ids.value.includes(id)) ids.value = ids.value.filter(item => item !== id)
  else ids.value = [...ids.value, id]
}
function selectFirst(event: KeyboardEvent) {
  if (isImeKey(event)) return
  event.preventDefault()
  if (!event.repeat) list.value?.querySelector<HTMLButtonElement>('button[aria-disabled="false"]')?.click()
}
</script>

<template>
  <div class="min-w-0 space-y-1.5">
    <div class="text-sm font-medium text-highlighted">{{ title }}</div>
    <UPopover v-model:open="open"
      :content="{ align: 'start', sideOffset: 5, collisionPadding: 8, onEscapeKeyDown: e => { if (isImeKey(e)) e.preventDefault() } }"
      :ui="{ content: 'z-[100000020] flex max-h-[var(--reka-popover-content-available-height)] w-[var(--reka-popover-trigger-width)] max-w-[calc(100vw-1rem)] flex-col overflow-hidden rounded-xl shadow-lg' }">
      <button type="button" class="input flex h-10 w-full min-w-0 items-center gap-2 text-left disabled:opacity-50"
        :aria-label="title + ' · ' + (summary || label('noneSelected'))" :title="summary" :disabled="disabled">
        <span class="min-w-0 flex-1 truncate" :class="!ids.length && 'text-muted'">{{ summary || label('noneSelected') }}</span>
        <span class="shrink-0 rounded-md bg-elevated px-2 py-0.5 text-xs tabular-nums text-toned">{{ ids.length }} / {{ limit }}</span>
        <Icon name="chevronDown" size="sm" class="shrink-0 text-muted" :class="{ 'rotate-180': open }" />
      </button>
      <template #content>
        <div class="m-2 mb-1 flex shrink-0 items-center gap-2 rounded-lg border border-default bg-elevated/50 px-3 py-1.5 transition-colors focus-within:border-primary/60 focus-within:ring-2 focus-within:ring-primary/15">
          <Icon name="search" size="sm" class="shrink-0 text-muted" />
          <input v-model="query" type="search" class="h-6 min-w-0 flex-1 bg-transparent text-base text-highlighted outline-none focus-visible:outline-none sm:text-sm"
            :aria-label="title + ' · ' + label('scopeSearch')" :placeholder="label('scopeSearch')" @keydown.enter="selectFirst" />
          <button type="button" class="shrink-0 text-xs font-medium text-primary disabled:text-muted"
            :disabled="disabled || !ids.length" @click="ids = []">{{ label('clear') }}</button>
        </div>
        <div ref="list" :style="{ height: listHeight }" role="group" :aria-label="title" class="min-h-0 max-h-64 overflow-y-auto overscroll-contain p-1 [scrollbar-gutter:stable]">
          <button v-for="item in matches" :key="item.id" type="button" role="checkbox"
            :aria-checked="ids.includes(item.id)" :aria-disabled="!!blocked(item.id)" :title="item.name"
            class="flex h-10 w-full items-center gap-2 rounded-lg px-2 text-left text-sm hover:bg-elevated focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary aria-disabled:opacity-50"
            :class="ids.includes(item.id) && 'bg-primary/10 text-primary'" @click="toggle(item.id)">
            <span class="grid size-4 shrink-0 place-items-center rounded border border-accented"
              :class="ids.includes(item.id) && 'border-primary bg-primary text-white'">
              <Icon v-if="ids.includes(item.id)" name="check" size="sm" />
            </span>
            <span class="min-w-0 flex-1 truncate">{{ item.name }}</span>
            <span v-if="byID.has(item.id)" class="text-xs text-muted">#{{ item.id }}</span>
          </button>
          <p v-if="!matches.length" role="status" class="py-2 text-center text-sm text-muted">{{ label('empty') }}</p>
        </div>
      </template>
    </UPopover>
  </div>
</template>
