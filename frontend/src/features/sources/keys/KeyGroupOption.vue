<template>
  <GroupOptionItem
    v-bind="groupBadge(group, rates)"
    :description="group.description"
    :selected="selected"
    :show-checkmark="showCheckmark"
    wrap
    data-key-group-option
  >
    <template #signal>
      <!-- An option can be inside a button or checkbox label. Tapping the
           detail must not submit a selection or change the checkbox. -->
      <UPopover
        v-if="signal"
        mode="hover"
        enable-touch
        :open="activeHint?.id === hintId"
        @update:open="setOpen"
        :open-delay="120"
        :close-delay="100"
        :content="{ side: 'top', align: 'end', sideOffset: 6, collisionPadding: 10, hideWhenDetached: true }"
        :ui="{ content: 'key-group-detail z-[100000040] max-w-[calc(100vw-1.25rem)] motion-reduce:animate-none!' }"
      >
        <span
          role="img"
          title=""
          :data-group-signal="signal.kind"
          :aria-label="[title, comparison, timestamp].filter(Boolean).join(' · ')"
          class="relative inline-flex min-h-5 shrink-0 cursor-help touch-manipulation items-center justify-center gap-0.5 whitespace-nowrap rounded-md px-1.5 font-semibold leading-none before:absolute before:-inset-y-1.5 before:-inset-x-1 motion-safe:transition-colors"
          :class="[tones[signal.kind], badges[signal.kind]]"
          @mousedown.prevent
          @click.stop.prevent
        >
          <Icon
            v-if="signal.kind !== 'new'"
            :name="signal.kind === 'up' ? 'arrowUp' : 'arrowDown'"
            size="xs"
            aria-hidden="true"
            :stroke-width="2.25"
          />
          <span aria-hidden="true">{{ label }}</span>
        </span>
        <template #content>
          <div class="space-y-0.5 px-3 py-2 text-xs leading-5" aria-hidden="true">
            <p class="font-semibold" :class="tones[signal.kind]">{{ title }}</p>
            <p v-if="comparison" class="font-medium text-default">{{ comparison }}</p>
            <p class="text-[11px] leading-4 text-muted">{{ timestamp }}</p>
          </div>
        </template>
      </UPopover>
    </template>
  </GroupOptionItem>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import UPopover from '@nuxt/ui/components/Popover.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Group } from '@/types'
import { formatDateTimeToMinute } from '@/utils/format'
import { formatMultiplier } from '@/utils/formatters'
import { groupBadge, groupSignal, useActiveGroupHint } from './keyGroups'

const props = withDefaults(defineProps<{
  group: Group
  rates: Record<number, number>
  selected?: boolean
  keyboardFocused?: boolean
  showCheckmark?: boolean
}>(), { showCheckmark: true, keyboardFocused: false })

const activeHint = useActiveGroupHint()
const hintId = Symbol()
function setOpen(open: boolean, keyboard = false) {
  // Scrolling the active option into view can dismiss its popover and
  // trigger hover on another row. Stay with the keyboard until real input.
  if (!keyboard && activeHint.value?.keyboard) return
  if (open) activeHint.value = { id: hintId, keyboard }
  else if (activeHint.value?.id === hintId) activeHint.value = undefined
}
watch(() => props.keyboardFocused, focused => setOpen(focused, true), { immediate: true })
onBeforeUnmount(() => setOpen(false, true))

const tones = {
  up: 'text-amber-800 dark:text-amber-300',
  down: 'text-emerald-800 dark:text-emerald-300',
  new: 'text-primary-700 dark:text-primary-300'
}
const badges = {
  up: 'bg-amber-500/15 text-[11px] hover:bg-amber-500/20',
  down: 'bg-emerald-500/15 text-[11px] hover:bg-emerald-500/20',
  new: 'bg-primary/10 text-[10px] tracking-wide ring-1 ring-inset ring-primary/25 hover:bg-primary/15'
}
const { t, locale } = useI18n()
const signal = computed(() => groupSignal(props.group, props.rates))
const label = computed(() => {
  const hint = signal.value
  if (!hint) return ''
  return hint.kind === 'new' ? t('keys.rateHint.newBadge') : formatMultiplier(hint.delta)
})
const title = computed(() => signal.value ? t('keys.rateHint.' + signal.value.kind, { delta: label.value }) : '')
const timestamp = computed(() => formatDateTimeToMinute(signal.value?.at, locale.value))
const comparison = computed(() => signal.value && signal.value.kind !== 'new'
  ? `${signal.value.previous}x → ${props.group.rate_multiplier}x` : '')
</script>

<style>
/* A visual hint must not steal the stationary mouse from another option
   during keyboard navigation. Reka positions it inside a separate portal. */
@media (pointer: fine) {
  [data-reka-popper-content-wrapper]:has(> .key-group-detail),
  .key-group-detail {
    pointer-events: none !important;
  }
}
</style>
