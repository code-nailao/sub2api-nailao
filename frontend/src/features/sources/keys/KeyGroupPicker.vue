<template>
  <button
    ref="trigger"
    type="button"
    class="su-button -my-1 inline-flex min-h-9 max-w-full cursor-pointer flex-wrap items-center justify-end gap-1.5 rounded-lg py-1 hover:bg-gray-100 md:-mx-2 md:min-h-0 md:flex-nowrap md:gap-2 md:px-2 dark:hover:bg-dark-700"
    :title="t(smart ? 'keys.routing.edit' : 'keys.clickToChangeGroup')"
    :disabled="disabled"
    :aria-expanded="smart ? undefined : open"
    :aria-controls="open ? panelId : undefined"
    aria-haspopup="dialog"
    @click="smart ? emit('edit') : open = !open"
    @keydown.down="openFromKeyboard"
  >
    <GroupBadge v-if="primary" v-bind="groupBadge(primary, rates)" class="min-w-0 max-w-full whitespace-nowrap" :title="primary.name" />
    <span v-else class="text-sm text-gray-400 dark:text-dark-500">{{ t('keys.noGroup') }}</span>
    <span
      v-if="smart"
      class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md bg-primary-50 px-2 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
      data-test="key-smart-routing-count"
    >
      {{ t('keys.routing.label') }}<span v-if="additional" class="tabular-nums">+{{ additional }}</span>
      <span class="sr-only">{{ t('keys.routing.edit') }}</span>
    </span>
    <span v-else class="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-xs text-gray-500 dark:text-gray-400">
      {{ t('keys.selectGroup') }}
      <Icon name="chevronDown" size="sm" aria-hidden="true" class="shrink-0 text-gray-400" />
    </span>
  </button>

  <Teleport to="body">
    <div
      v-if="open"
      :id="panelId"
      ref="panel"
      role="dialog"
      :aria-label="t('keys.selectGroup')"
      :style="style"
      class="pointer-events-auto fixed z-[100000020] flex flex-col overflow-hidden rounded-xl bg-white shadow-lg ring-1 ring-black/5 dark:bg-dark-800 dark:ring-white/10"
      @keydown="handleKeys"
    >
      <div class="relative shrink-0 border-b border-gray-100 p-2 dark:border-dark-700">
        <Icon name="search" size="sm" class="absolute left-4 top-1/2 -translate-y-1/2 text-gray-400" />
        <input
          ref="search"
          v-model="query"
          class="input pl-8 text-sm"
          type="text"
          role="combobox"
          autocomplete="off"
          aria-expanded="true"
          aria-autocomplete="list"
          :aria-controls="listId"
          :aria-activedescendant="filtered[active] ? optionId(active) : undefined"
          :aria-label="t('keys.searchGroup')"
          :placeholder="t('keys.searchGroup')"
          @compositionstart="trackComposition"
          @compositionend="trackComposition"
          @change="trackComposition"
        />
      </div>
      <div :id="listId" role="listbox" :aria-label="t('keys.group')" class="min-h-0 max-h-80 overflow-y-auto overscroll-contain p-1.5">
        <button
          v-for="(group, index) in filtered"
          :id="optionId(index)"
          :key="group.id"
          type="button"
          role="option"
          tabindex="-1"
          :aria-selected="group.id === row.group_id"
          class="flex w-full items-center justify-between rounded-lg border-b border-gray-100 px-3 py-2.5 text-sm last:border-0 dark:border-dark-700"
          :class="[
            group.id === row.group_id && 'bg-primary-50 dark:bg-primary-900/20',
            active === index && 'ring-2 ring-inset ring-primary-500'
          ]"
          :title="group.description || undefined"
          @mousemove="keyboardNavigation = false; active = index"
          @pointerdown="keyboardNavigation = false"
          @mousedown.prevent
          @click="choose(group)"
        >
          <KeyGroupOption
            :group="group"
            :rates="rates"
            :selected="group.id === row.group_id"
            :keyboard-focused="keyboardNavigation && active === index"
          />
        </button>
        <div v-if="!filtered.length" role="status" class="py-4 text-center text-sm text-gray-400 dark:text-gray-500">
          {{ t('keys.noGroupFound') }}
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch, type CSSProperties } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from '@/components/common/GroupBadge.vue'
import KeyGroupOption from './KeyGroupOption.vue'
import Icon from '@/components/icons/Icon.vue'
import type { ApiKey, Group } from '@/types'
import { getFloatingPanelPosition } from '@/utils/floatingPanel'
import { groupBadge } from './keyGroups'
import { isImeKey } from './keyboard'
import { isSmartRouting } from './keyRouting'

const props = defineProps<{ row: ApiKey; groups: Group[]; rates: Record<number, number>; disabled: boolean }>()
const emit = defineEmits<{ change: [group: Group]; edit: [] }>()
const smart = computed(() => isSmartRouting(props.row))
const additional = computed(() => Math.max(0, (props.row.group_ids?.length ?? 0) - 1))
const primary = computed(() => props.row.group ?? props.groups.find(group => group.id === props.row.group_id))
const { t } = useI18n()
const trigger = ref<HTMLButtonElement>()
const search = ref<HTMLInputElement>()
const panel = ref<HTMLElement>()
const panelId = useId()
const listId = `${panelId}-groups`
const optionId = (index: number) => `${listId}-${index}`
const style = ref<CSSProperties>()
const open = ref(false)
const query = ref('')
const active = ref(-1)
const keyboardNavigation = ref(false)
const filtered = computed(() => {
  const value = query.value.trim().toLowerCase()
  if (!value) return props.groups
  return props.groups.filter(group => group.name.toLowerCase().includes(value) ||
    group.description?.toLowerCase().includes(value))
})

function reposition() {
  if (!trigger.value) return
  const rect = trigger.value.getBoundingClientRect()
  const width = document.documentElement.clientWidth || window.innerWidth
  const desiredWidth = 380
  const { top, bottom, left, maxHeight, width: panelWidth } = getFloatingPanelPosition(
    { top: rect.top, bottom: rect.bottom, right: rect.left + desiredWidth }, width, window.innerHeight,
    { viewportPadding: 8, maxWidth: desiredWidth, gap: 4, mobileBreakpoint: 0 }
  )
  style.value = {
    top: top === null ? undefined : `${top}px`,
    bottom: bottom === null ? undefined : `${bottom}px`,
    width: `${panelWidth}px`, left: `${left}px`, maxHeight: `${maxHeight}px`
  }
}

function close() {
  open.value = false
  trigger.value?.focus({ preventScroll: true })
}

function choose(group: Group) {
  close()
  if (group.id !== props.row.group_id) emit('change', group)
}

function scrollToActive() {
  panel.value?.querySelectorAll<HTMLElement>('[role="option"]')[active.value]?.scrollIntoView?.({ block: 'nearest' })
}

// A keydown may lack both IME flags while the input is still composing.
// Match native v-model, which also accepts change as the end of composition.
let composing = false
function trackComposition(event: Event) {
  if (event.currentTarget === search.value) composing = event.type === 'compositionstart'
}

function openFromKeyboard(event: KeyboardEvent) {
  if (isImeKey(event)) return
  event.preventDefault()
  if (smart.value) return emit('edit')
  open.value = true
}

function handleKeys(event: KeyboardEvent) {
  if (!open.value || event.currentTarget !== panel.value || composing || isImeKey(event)) return
  const { key } = event
  if (key === 'Tab') {
    // Return the browser's tab order to the table before it advances.
    close()
    return
  }
  if (!['Escape', 'Enter', 'ArrowDown', 'ArrowUp'].includes(key)) return
  event.preventDefault()
  event.stopPropagation()
  if (key === 'Escape') return close()
  const options = filtered.value
  if (!options.length) return
  if (key === 'Enter') {
    if (options[active.value]) choose(options[active.value])
    return
  }
  keyboardNavigation.value = true
  active.value = (active.value + (key === 'ArrowDown' ? 1 : -1) + options.length) % options.length
  scrollToActive()
}

watch([() => props.row, smart], () => { open.value = false })
watch(open, (visible, _, onCleanup) => {
  if (!visible) return
  composing = false
  query.value = ''
  reposition()
  const stop = watch(filtered, options => {
    keyboardNavigation.value = false
    const current = query.value ? 0 : options.findIndex(group => group.id === props.row.group_id)
    active.value = Math.max(0, current)
    void nextTick(scrollToActive)
  }, { immediate: true })
  void nextTick(() => search.value?.focus({ preventScroll: true }))

  function outside(event: Event) {
    const target = event.target
    if (target instanceof Node && !panel.value?.contains(target) && !trigger.value?.contains(target)) {
      open.value = false
    }
  }
  function scroll(event: Event) {
    if (event.target instanceof Node && panel.value?.contains(event.target)) return
    reposition()
  }
  document.addEventListener('click', outside, true)
  document.addEventListener('focusin', outside)
  window.addEventListener('resize', reposition)
  window.addEventListener('scroll', scroll, true)
  onCleanup(() => {
    stop()
    document.removeEventListener('click', outside, true)
    document.removeEventListener('focusin', outside)
    window.removeEventListener('resize', reposition)
    window.removeEventListener('scroll', scroll, true)
  })
})
</script>
