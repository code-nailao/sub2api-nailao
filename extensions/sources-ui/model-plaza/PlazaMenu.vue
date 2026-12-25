<template>
  <details
    ref="root"
    class="plaza-menu group relative"
    :class="{ 'inline-mobile': inlineMobile }"
    @toggle.self="onToggle"
    @keydown="onKeydown"
    @pointerenter="showHint"
    @pointerleave="leaveHint"
  >
    <summary
      ref="trigger"
      :title="hint ? undefined : label"
      :aria-label="label"
      :aria-describedby="hint ? hintId : undefined"
      @click="pinHint"
    >
      <slot name="trigger" />
    </summary>
    <div ref="panel" class="menu-panel">
      <p v-if="hint" :id="hintId" class="p-1 text-left text-xs font-normal leading-5">{{ hint }}</p>
      <slot v-else :close="close" />
    </div>
  </details>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref, useId, watch } from 'vue'

const props = defineProps<{ label?: string; inlineMobile?: boolean; hint?: string }>()

const root = ref<HTMLDetailsElement | null>(null)
const trigger = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)
let listeners: AbortController | undefined
const hintId = useId()
let hovering = false
let dismissTimer: ReturnType<typeof setTimeout> | undefined

// Native summary activation covers touch, Enter and Space. A mouse can
// preview the hint before clicking to keep it open.
function showHint(event: PointerEvent) {
  if (!props.hint || event.pointerType !== 'mouse' || !root.value) return
  clearTimeout(dismissTimer)
  if (root.value.open) return
  hovering = true
  root.value.open = true
}

function leaveHint() {
  if (!hovering) return
  clearTimeout(dismissTimer)
  dismissTimer = setTimeout(() => close(false), 180)
}

function pinHint(event: MouseEvent) {
  if (!hovering) return
  event.preventDefault()
  hovering = false
  clearTimeout(dismissTimer)
}

// Fixed panels escape the table's horizontal scroll container, even on the last row.
function position() {
  const menu = panel.value
  if (!menu || !trigger.value || !root.value?.open) return
  if (getComputedStyle(menu).position !== 'fixed') {
    menu.removeAttribute('popover')
    menu.removeAttribute('style')
    return
  }
  // Portal animates its pricing section with a transform. The top layer keeps
  // viewport coordinates valid inside that containing block without teleporting.
  if (menu.isConnected && menu.showPopover && !menu.matches(':popover-open')) {
    menu.popover = 'manual'
    menu.showPopover()
  }
  const rect = trigger.value.getBoundingClientRect()
  const width = document.documentElement.clientWidth || window.innerWidth
  const height = window.innerHeight
  const edge = 12
  const gap = 6
  const maxHeight = 384
  if (rect.bottom < 0 || rect.top > height || rect.left > width || rect.right < 0) {
    close(false)
    return
  }
  const below = height - rect.bottom - gap - edge
  const above = rect.top - gap - edge
  const up = below < Math.min(menu.scrollHeight + 2, maxHeight) && above > below
  const left = Math.max(edge, Math.min(rect.right, width - edge) - menu.offsetWidth)
  menu.style.left = `${left}px`
  menu.style.top = up ? 'auto' : `${rect.bottom + gap}px`
  menu.style.bottom = up ? `${height - rect.top + gap}px` : 'auto'
  menu.style.maxHeight = `${Math.min(maxHeight, up ? above : below)}px`
  menu.style.visibility = 'visible'
}

function close(restoreFocus = true) {
  hovering = false
  clearTimeout(dismissTimer)
  listeners?.abort()
  panel.value?.removeAttribute('popover')
  if (!root.value?.open) return
  root.value.open = false
  if (restoreFocus) trigger.value?.focus({ preventScroll: true })
}

function dismissOutside(event: Event) {
  if (root.value && !event.composedPath().includes(root.value)) close(false)
}

function onToggle() {
  listeners?.abort()
  if (!root.value?.open) {
    panel.value?.removeAttribute('popover')
    return
  }
  listeners = new AbortController()
  const { signal } = listeners
  document.addEventListener('click', dismissOutside, { capture: true, signal })
  document.addEventListener('focusin', dismissOutside, { signal })
  window.addEventListener('resize', position, { signal })
  window.addEventListener('scroll', position, { capture: true, passive: true, signal })
  position()
}

function onKeydown(event: KeyboardEvent) {
  const details = root.value
  if (!details || event.isComposing || event.altKey || event.metaKey || event.ctrlKey) return
  if (event.key === 'Escape' && details.open) {
    event.preventDefault()
    event.stopPropagation()
    close()
    return
  }
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  if (!details.open && (event.key === 'Home' || event.key === 'End')) return
  const buttons = Array.from(details.querySelectorAll<HTMLButtonElement>('button:enabled'))
  if (!buttons.length) return
  event.preventDefault()
  if (!details.open) {
    details.open = true
    position()
  }
  const index = buttons.indexOf(event.target as HTMLButtonElement)
  const last = buttons.length - 1
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? last
    : event.key === 'ArrowUp' ? (index <= 0 ? last : index - 1) : (index + 1) % buttons.length
  buttons[next].focus()
}

watch(() => props.hint, position, { flush: 'post' })
onBeforeUnmount(() => {
  clearTimeout(dismissTimer)
  listeners?.abort()
})
defineExpose({ close })
</script>

<style scoped>
summary {
  display: inline-flex;
  min-height: var(--su-control-height);
  min-width: var(--su-control-height);
  gap: 0.25rem;
  align-items: center;
  justify-content: center;
  list-style: none;
  cursor: pointer;
  padding-inline: 0.375rem;
  border-radius: var(--su-control-radius);
  color: var(--console-text);
  font-size: 0.75rem;
  font-weight: 500;
}
summary::-webkit-details-marker { display: none; }
summary[aria-describedby]:focus-visible { outline: 2px solid currentColor; outline-offset: -2px; }
summary:hover, details[open] summary, .menu-panel :deep(button:hover) {
  background: var(--console-soft);
  color: var(--console-strong);
}
.menu-panel {
  position: fixed;
  inset: auto;
  margin: 0;
  visibility: hidden;
  z-index: 50;
  width: min(18rem, 100vw - 24px);
  padding: 0.375rem;
  overflow: auto;
  overscroll-behavior: contain;
  overflow-wrap: anywhere;
  color: var(--console-text);
  background: var(--console-surface);
  border: 1px solid var(--console-line);
  border-radius: var(--su-panel-radius);
  box-shadow: var(--shadow-lg, 0 10px 20px rgb(0 0 0 / 0.12));
}
.menu-panel :deep(button) {
  min-height: var(--su-control-height);
  border-radius: var(--su-control-radius);
}
@media (prefers-reduced-motion: no-preference) {
  summary, .menu-panel :deep(button) {
    transition: color var(--su-transition), background-color var(--su-transition);
  }
}
@media (max-width: 767px) {
  summary, .menu-panel :deep(button) { min-height: 44px; min-width: 44px; }
  .inline-mobile summary { width: 100%; }
  .inline-mobile .menu-panel {
    position: static;
    inset: auto;
    visibility: visible;
    margin-top: 0.25rem;
    width: 100%;
    box-shadow: none;
  }
}
</style>
