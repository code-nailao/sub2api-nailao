<template>
  <GroupOptionItem
    v-bind="groupBadge(group, rates)"
    :description="group.description"
    :selected="selected"
    :show-checkmark="showCheckmark"
    compact
  >
    <template #signal>
      <!-- An option can be inside a button or checkbox label. Tapping the
           detail must not submit a selection or change the checkbox. -->
      <UPopover
        v-if="signal"
        mode="hover"
        enable-touch
        :open="keyboardFocused || hovered"
        @update:open="hovered = $event"
        :open-delay="120"
        :close-delay="100"
        :content="{ side: 'top', align: 'end', sideOffset: 6, collisionPadding: 10 }"
        :ui="{ content: 'z-[100000040] max-w-[calc(100vw-1.25rem)] motion-reduce:animate-none!' }"
      >
        <span
          role="img"
          :data-group-signal="signal.kind"
          :aria-label="[label, comparison, timestamp].filter(Boolean).join(' · ')"
          class="relative inline-flex cursor-help items-center gap-0.5 whitespace-nowrap rounded-md px-1.5 text-[11px] font-medium leading-[18px] before:absolute before:-inset-y-1.5 before:-start-1 before:end-0 motion-safe:transition-colors"
          :class="tones[signal.kind]"
          @mousedown.prevent
          @click.stop.prevent
        >
          <Icon
            v-if="signal.kind !== 'new'"
            :name="signal.kind === 'up' ? 'arrowUp' : 'arrowDown'"
            size="xs"
            aria-hidden="true"
            :stroke-width="2"
          />
          {{ label }}
        </span>
        <template #content>
          <div class="space-y-0.5 px-3 py-2 text-xs leading-5 tabular-nums" aria-hidden="true">
            <p class="font-medium text-highlighted">{{ signal.kind === 'new' ? label : t('keys.rateHint.change') }}</p>
            <p v-if="comparison" class="text-default">{{ comparison }}</p>
            <p class="text-muted">{{ timestamp }}</p>
          </div>
        </template>
      </UPopover>
    </template>
  </GroupOptionItem>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import UPopover from '@nuxt/ui/components/Popover.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Group } from '@/types'
import { formatDateTimeToMinute } from '@/utils/format'
import { groupBadge, groupSignal } from './keyGroups'

const props = withDefaults(defineProps<{
  group: Group
  rates: Record<number, number>
  selected?: boolean
  keyboardFocused?: boolean
  showCheckmark?: boolean
}>(), { showCheckmark: true })

const hovered = ref(false)
const tones = {
  up: 'bg-amber-500/10 text-amber-800 dark:text-amber-300',
  down: 'bg-emerald-500/10 text-emerald-800 dark:text-emerald-300',
  new: 'bg-elevated text-default ring-1 ring-inset ring-default'
}
const { t, locale } = useI18n()
const signal = computed(() => groupSignal(props.group, props.rates))
const label = computed(() => signal.value ? t('keys.rateHint.' + signal.value.kind) : '')
const timestamp = computed(() => formatDateTimeToMinute(signal.value?.at, locale.value))
const comparison = computed(() => signal.value && signal.value.kind !== 'new'
  ? signal.value.previous + '× → ' + props.group.rate_multiplier + '×' : '')
</script>
