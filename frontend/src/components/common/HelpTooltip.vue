<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId, useTemplateRef, nextTick } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import Icon from '@/components/icons/Icon.vue'
import { getTooltipPosition } from '@/utils/floatingPanel'

const props = withDefaults(defineProps<{
  content?: string
  trigger?: 'hover' | 'click'
  widthClass?: string
}>(), {
  trigger: 'hover',
  widthClass: 'w-64',
})

const tooltipId = useId()
const show = ref(false)
const triggerRef = useTemplateRef<HTMLElement>('trigger')
const tooltipRef = useTemplateRef<HTMLElement>('tooltip')
const tooltipStyle = ref({ top: '0px', left: '0px' })
// 上方放不下时翻到图标下方；箭头始终对准图标中心
const placeBelow = ref(false)
const arrowLeft = ref('50%')

function openTooltip() {
  show.value = true
  nextTick(updatePosition)
}

function closeTooltip() {
  show.value = false
}

function onEnter() {
  if (props.trigger !== 'hover') return
  openTooltip()
}

function isInside(container: HTMLElement | null, target: EventTarget | null): boolean {
  return target instanceof Node && !!container?.contains(target)
}

// 悬停模式下指针在触发图标与提示框之间往返时保持打开，便于选中提示里的文字。
function onLeave(event: MouseEvent) {
  if (props.trigger !== 'hover') return
  if (isInside(tooltipRef.value, event.relatedTarget)) return
  closeTooltip()
}

function onTooltipLeave(event: MouseEvent) {
  if (props.trigger !== 'hover') return
  if (isInside(triggerRef.value, event.relatedTarget)) return
  closeTooltip()
}

function onClick(event: MouseEvent) {
  if (props.trigger !== 'click') return
  event.stopPropagation()
  if (show.value) {
    closeTooltip()
    return
  }
  openTooltip()
}

function onDocumentClick(event: MouseEvent) {
  if (props.trigger !== 'click' || !show.value) return
  const target = event.target as Node | null
  if (!target) return
  if (triggerRef.value?.contains(target) || tooltipRef.value?.contains(target)) return
  closeTooltip()
}

function onDocumentKeydown(event: KeyboardEvent) {
  if (!show.value || event.isComposing || event.key !== 'Escape') return
  if (props.trigger === 'click') event.preventDefault()
  closeTooltip()
}

function onViewportChange() {
  if (!show.value) return
  updatePosition()
}

function updatePosition() {
  const el = triggerRef.value
  const tip = tooltipRef.value
  if (!el || !tip) return
  const rect = el.getBoundingClientRect()
  const { width, height } = tip.getBoundingClientRect()
  const { left, top } = getTooltipPosition(
    rect,
    { width, height },
    document.documentElement.clientWidth || window.innerWidth,
    window.innerHeight
  )
  placeBelow.value = top >= rect.bottom
  arrowLeft.value = `${rect.left + rect.width / 2 - left}px`
  tooltipStyle.value = { top: `${top}px`, left: `${left}px` }
}

onMounted(() => {
  document.addEventListener('click', onDocumentClick, true)
  document.addEventListener('keydown', onDocumentKeydown, true)
  window.addEventListener('resize', onViewportChange)
  window.addEventListener('scroll', onViewportChange, true)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', onDocumentClick, true)
  document.removeEventListener('keydown', onDocumentKeydown, true)
  window.removeEventListener('resize', onViewportChange)
  window.removeEventListener('scroll', onViewportChange, true)
})
</script>

<template>
  <div
    ref="trigger"
    class="group relative ml-1 inline-flex items-center align-middle"
    @mouseenter="onEnter"
    @mouseleave="onLeave"
    @click="onClick"
  >
    <!-- Trigger Icon -->
    <slot name="trigger">
      <UButton
        type="button"
        color="neutral"
        variant="ghost"
        size="xs"
        square
        class="size-4 min-h-0 cursor-help p-0 text-dimmed hover:bg-transparent hover:text-primary"
        :aria-label="content || 'Help'"
        :aria-describedby="show ? tooltipId : undefined"
        :aria-expanded="trigger === 'click' ? show : undefined"
        @focus="onEnter"
        @blur="trigger === 'hover' && closeTooltip()"
      >
        <Icon name="infoCircle" size="sm" :stroke-width="2" aria-hidden="true" />
      </UButton>
    </slot>

    <!-- Teleport to body to escape modal overflow clipping -->
    <Teleport to="body">
      <!-- before: 伪元素朝触发图标延伸一段透明区域，盖住提示框与图标之间的空隙，让指针能连续移入提示框。 -->
      <div
        :id="tooltipId"
        ref="tooltip"
        v-show="show"
        role="tooltip"
        :class="[
          'fixed z-[99999] max-w-[calc(100vw-1rem)] rounded-[var(--su-panel-radius)] bg-gray-900 p-3 [overflow-wrap:anywhere] text-xs leading-relaxed text-white shadow-xl ring-1 ring-white/10 selection:bg-primary-200 selection:text-gray-900 before:absolute before:inset-x-0 before:h-3 dark:bg-gray-800 dark:selection:bg-primary-200 dark:selection:text-gray-900',
          placeBelow ? 'before:bottom-full' : 'before:top-full',
          props.trigger === 'click' && 'pr-8',
          props.widthClass,
        ]"
        :style="tooltipStyle"
        @mouseleave="onTooltipLeave"
      >
        <UButton
          v-if="props.trigger === 'click'"
          color="neutral"
          variant="ghost"
          size="xs"
          square
          type="button"
          class="absolute right-1.5 top-1.5 min-h-0 rounded p-1 text-gray-300 transition-colors hover:bg-white/10 hover:text-white"
          aria-label="Close"
          @click.stop="closeTooltip"
        >
          <Icon name="x" size="xs" :stroke-width="2" aria-hidden="true" />
        </UButton>
        <slot>{{ content }}</slot>
        <div
          :class="['absolute h-2 w-2 -translate-x-1/2 rotate-45 bg-gray-900 dark:bg-gray-800', placeBelow ? '-top-1' : '-bottom-1']"
          :style="{ left: arrowLeft }"
        ></div>
      </div>
    </Teleport>
  </div>
</template>
