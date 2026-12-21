<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useDiagnosticText } from './messages'

withDefaults(defineProps<{ value: string; label: string; truncate?: boolean; copyable?: boolean }>(), { copyable: true })
const { t: diagText } = useDiagnosticText()
const { copyToClipboard } = useClipboard()
</script>

<template>
  <span class="inline-flex min-w-0 max-w-full items-center gap-1 text-xs">
    <code :title="truncate ? value : undefined" :class="truncate ? 'truncate' : 'min-w-0 [overflow-wrap:anywhere]'">{{ value }}</code>
    <button v-if="copyable" type="button" class="inline-grid size-7 shrink-0 place-items-center rounded-md text-muted hover:bg-elevated hover:text-highlighted focus-visible:outline-2 focus-visible:outline-primary"
      :aria-label="diagText('copyId', { label })" @click="copyToClipboard(value)">
      <Icon name="copy" size="xs" aria-hidden="true" />
    </button>
  </span>
</template>
