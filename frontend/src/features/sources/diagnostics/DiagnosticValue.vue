<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { useResizeObserver } from '@vueuse/core'
import UPopover from '@nuxt/ui/components/Popover.vue'
import { useDiagnosticText } from './messages'

const props = defineProps<{ value: string; label: string; wrap?: boolean }>()
const { t: diagText } = useDiagnosticText()
const text = useTemplateRef<HTMLElement>('text')
const truncated = ref(false)
const popupContent = computed(() => ({ align: 'start' as const, sideOffset: 6, 'aria-label': props.label }))

function measure() {
  const el = text.value
  truncated.value = !!el && (el.scrollWidth > el.clientWidth || el.scrollHeight > el.clientHeight)
}

useResizeObserver(text, measure)
watch([text, () => props.value, () => props.wrap], measure, { flush: 'post' })
</script>

<template>
  <div class="relative min-w-0">
    <bdi ref="text" :class="wrap ? 'line-clamp-2 [overflow-wrap:anywhere]' : 'block truncate'" :aria-hidden="truncated || undefined">{{ value }}</bdi>
    <UPopover
      v-if="truncated"
      :portal="false"
      :content="popupContent"
      :ui="{ content: 'z-10 max-h-[min(14rem,var(--reka-popper-available-height))] w-max max-w-[min(22rem,var(--reka-popper-available-width))] overflow-auto rounded-[var(--su-panel-radius)] bg-default p-3 text-sm text-highlighted motion-reduce:animate-none!' }"
    >
      <button
        type="button"
        class="absolute inset-0 cursor-zoom-in rounded-[var(--su-control-radius)] hover:ring-1 hover:ring-default focus-visible:outline-2 focus-visible:outline-primary"
        :aria-label="diagText('showFullValue', { label }) + ' · ' + value"
        :title="value"
      />
      <template #content>
        <bdi class="block select-text [overflow-wrap:anywhere]">{{ value }}</bdi>
      </template>
    </UPopover>
  </div>
</template>
