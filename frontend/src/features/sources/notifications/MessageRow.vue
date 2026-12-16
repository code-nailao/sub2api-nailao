<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { formatRelativeTime, formatRelativeWithDateTime } from '@/utils/format'

const props = defineProps<{
  title: string
  icon: 'bell' | 'chat' | 'document'
  opening?: boolean
  target?: number
  date: string
  unread: boolean
  busy: boolean
}>()
defineEmits<{ open: [origin: HTMLElement]; read: [] }>()
const { t } = useI18n()
const openButton = ref<HTMLButtonElement>()
const readButton = ref<HTMLButtonElement>()
watch(() => props.unread, unread => {
  if (!unread && readButton.value === document.activeElement) openButton.value?.focus({ preventScroll: true })
})
</script>

<template>
  <li class="message-row flex items-center gap-1 px-3 sm:px-5">
    <button ref="openButton" type="button" class="message-open aria-busy:cursor-progress flex min-w-0 flex-1 items-center gap-3 py-3.5 text-left" :aria-busy="opening || undefined" @click="$emit('open', $event.currentTarget as HTMLElement)">
      <span class="relative grid size-8 shrink-0 place-items-center rounded-full bg-muted text-muted">
        <Icon :name="icon" size="sm" aria-hidden="true" />
        <span v-if="unread" class="absolute top-0 right-0 size-2 rounded-full bg-primary ring-2 ring-default"></span>
      </span>
      <span class="min-w-0">
        <span class="line-clamp-2 break-words text-sm" :class="unread ? 'font-medium text-highlighted' : 'text-toned'">{{ title }}</span>
        <span class="sr-only">{{ unread ? t('announcements.unread') : t('announcements.read') }}</span>
        <span class="mt-0.5 block truncate text-xs text-muted">
          <span v-if="target" class="tabular-nums">#{{ target }} · </span>
          <time :datetime="date" :title="formatRelativeWithDateTime(date)">{{ formatRelativeTime(date) }}</time>
        </span>
      </span>
    </button>
    <slot />
    <button v-if="unread" ref="readButton" type="button" class="message-read grid size-9 shrink-0 place-items-center rounded-md text-muted hover:bg-elevated hover:text-highlighted"
      :title="t('announcements.markRead')" :aria-label="`${t('announcements.markRead')} · ${title}`"
      :aria-disabled="busy" @click="!busy && $emit('read')">
      <Icon name="check" size="sm" aria-hidden="true" />
    </button>
    <span v-else class="pointer-events-none grid size-9 shrink-0 place-items-center text-dimmed" aria-hidden="true">
      <Icon name="chevronRight" size="sm" />
    </span>
  </li>
</template>

<style scoped>
.message-row + .message-row { border-top: 1px solid var(--ui-border-muted); }
.message-row:is(:hover, :focus-within) { background: var(--ui-bg-muted); }
.message-row :is(button, a):focus-visible { outline: 2px solid var(--ui-primary); outline-offset: -2px; }
@media (prefers-reduced-motion: no-preference) {
  .message-row, .message-read { transition: background-color .14s, color .14s; }
}
</style>
