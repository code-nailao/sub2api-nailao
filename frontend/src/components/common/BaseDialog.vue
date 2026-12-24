<template>
  <Teleport to="body">
    <Transition name="modal" @before-leave="$event.setAttribute('inert', '')">
      <div
        v-if="show"
        ref="dialogRef"
        class="modal-overlay"
        :class="{ 'sources-drawer-overlay': placement === 'right' }"
        :style="zIndexStyle"
        :aria-labelledby="dialogId"
        role="dialog"
        aria-modal="true"
        tabindex="-1"
        @click.self="handleClose"
      >
        <UCard
          :class="[
            'modal-content overflow-visible rounded-[var(--su-panel-radius)] border-default ring-0',
            placement === 'right' ? 'sources-drawer-panel' : widthClasses
          ]"
          :ui="{
            header: 'modal-header border-default px-4 py-3 sm:px-6 sm:py-4',
            body: ['modal-body min-h-0 px-4 py-3 sm:px-6 sm:py-4', bodyClass],
            footer: 'modal-footer border-t-0 border-default px-4 py-3 sm:px-6 sm:py-4'
          }"
          @click.stop
        >
          <template #header>
            <h3 :id="dialogId" class="modal-title min-w-0 text-highlighted [overflow-wrap:anywhere]">
              {{ title }}
            </h3>
            <UButton
              v-if="showCloseButton"
              type="button"
              color="neutral"
              variant="ghost"
              square
              class="-mr-2 shrink-0 p-2 text-muted hover:text-highlighted"
              aria-label="Close modal"
              :disabled="closeButtonDisabled"
              :class="{ 'disabled:opacity-100! disabled:cursor-progress': closeButtonDisabled }"
              @click="emit('close')"
            >
              <Icon name="x" size="md" aria-hidden="true" />
            </UButton>
          </template>

          <slot />

          <template v-if="$slots.footer" #footer>
            <slot name="footer" />
          </template>
        </UCard>
      </div>
    </Transition>
  </Teleport>
</template>

<script lang="ts">
import type { Ref } from 'vue'

let dialogIdCounter = 0
interface DialogLayer {
  root: Ref<HTMLElement | null>
  opener: HTMLElement | null
}
const openDialogs: DialogLayer[] = []
const topDialog = () => openDialogs[openDialogs.length - 1]
</script>

<script setup lang="ts">
import { computed, watch, onBeforeUnmount, ref, nextTick } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UCard from '@nuxt/ui/components/Card.vue'
import Icon from '@/components/icons/Icon.vue'

// 生成唯一ID以避免多个对话框时ID冲突
const dialogId = `modal-title-${++dialogIdCounter}`

// 焦点管理
const dialogRef = ref<HTMLElement | null>(null)
const layer: DialogLayer = { root: dialogRef, opener: null }

type DialogWidth = 'narrow' | 'normal' | 'wide' | 'extra-wide' | 'full'

interface Props {
  show: boolean
  title: string
  width?: DialogWidth
  closeOnEscape?: boolean
  closeOnClickOutside?: boolean
  showCloseButton?: boolean
  closeButtonDisabled?: boolean
  zIndex?: number
  placement?: 'center' | 'right'
  bodyClass?: string
}

interface Emits {
  (e: 'close'): void
}

const props = withDefaults(defineProps<Props>(), {
  width: 'normal',
  closeOnEscape: true,
  closeOnClickOutside: false,
  showCloseButton: true,
  zIndex: 50,
  placement: 'center'
})

const emit = defineEmits<Emits>()

// Custom z-index style (overrides the default z-50 from CSS)
const zIndexStyle = computed(() => {
  return props.zIndex !== 50 ? { zIndex: props.zIndex } : undefined
})

const widthClasses = computed(() => {
  // Width guidance: narrow=confirm/short prompts, normal=standard forms,
  // wide=multi-section forms or rich content, extra-wide=analytics/tables,
  // full=full-screen or very dense layouts.
  const widths: Record<DialogWidth, string> = {
    narrow: 'max-w-md',
    normal: 'max-w-lg',
    wide: 'w-full sm:max-w-2xl md:max-w-3xl lg:max-w-4xl',
    'extra-wide': 'w-full sm:max-w-3xl md:max-w-4xl lg:max-w-5xl xl:max-w-6xl',
    full: 'w-full sm:max-w-4xl md:max-w-5xl lg:max-w-6xl xl:max-w-7xl'
  }
  return widths[props.width]
})

const handleClose = () => {
  if (props.closeOnClickOutside) {
    emit('close')
  }
}

function isAvailable(element: HTMLElement) {
  if (!element.isConnected || element.matches(':disabled, input[type="hidden"]') ||
      element.closest('[hidden], [inert], [aria-hidden="true"]')) return false
  // The entry transition starts at zero opacity, but the panel can already receive focus.
  if (typeof element.checkVisibility === 'function') return element.checkVisibility({ checkVisibilityCSS: true })
  if (getComputedStyle(element).visibility !== 'visible') return false
  for (let node: HTMLElement | null = element; node; node = node.parentElement) {
    if (getComputedStyle(node).display === 'none') return false
  }
  return true
}

function tabEdges(dialog: HTMLElement) {
  const controls = [...dialog.querySelectorAll<HTMLElement>(
    'button, a[href], input, select, textarea, details > summary:first-of-type, [tabindex], [contenteditable="true"]'
  )]
  function isTabStop(element: HTMLElement) {
    if (element.hasAttribute('tabindex') && element.tabIndex < 0) return false
    if (!isAvailable(element)) return false
    // Only the checked radio in a named group participates in sequential navigation.
    if (element instanceof HTMLInputElement && element.type === 'radio' && element.name && !element.checked) {
      return !controls.some(other => other instanceof HTMLInputElement && other.type === 'radio' &&
        other.name === element.name && other.form === element.form && other.checked)
    }
    return true
  }
  // Check visibility from the edges only, even on long, dynamically updated forms.
  const first = controls.find(isTabStop) ?? dialog
  const last = controls.reverse().find(isTabStop) ?? dialog
  return { first, last }
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key !== 'Tab' && event.key !== 'Escape') return
  const dialog = dialogRef.value
  if (!dialog || topDialog() !== layer || event.defaultPrevented || event.isComposing || event.keyCode === 229) return
  // Leave keyboard events from separate Teleports to their popup.
  if (event.target instanceof Element && event.target !== document.body && !dialog.contains(event.target)) return
  if (event.key === 'Escape') {
    // The inline proxy dropdown handles Escape on document without cancelling it.
    if (props.closeOnEscape && !dialog.querySelector('[data-dismissable-layer], .select-dropdown')) emit('close')
    return
  }
  if (event.ctrlKey || event.metaKey || event.altKey) return
  const active = document.activeElement
  if (active !== document.body && !dialog.contains(active)) return

  const { first, last } = tabEdges(dialog)
  if (first === dialog || active === document.body || active === dialog || active === (event.shiftKey ? first : last)) {
    event.preventDefault()
    const target = event.shiftKey ? last : first
    target.focus()
  }
}

function closeLayer() {
  const index = openDialogs.indexOf(layer)
  if (index < 0) return
  document.removeEventListener('keydown', handleKeydown)
  const above = openDialogs[index + 1]
  openDialogs.splice(index, 1)
  document.body.classList.toggle('modal-open', openDialogs.length > 0)

  const opener = layer.opener
  layer.opener = null
  if (above) {
    // A parent or loading panel can disappear while its successor is still open.
    if (dialogRef.value?.contains(above.opener)) above.opener = opener
    return
  }
  const parent = topDialog()?.root.value
  if (opener && (!parent || parent.contains(opener)) && isAvailable(opener)) {
    opener.focus({ preventScroll: true })
  } else if (parent) {
    tabEdges(parent).first.focus({ preventScroll: true })
  }
}

// Prevent body scroll when modal is open and manage focus
watch(
  () => props.show,
  async (isOpen) => {
    if (!isOpen) return closeLayer()
    const active = document.activeElement
    layer.opener = active instanceof HTMLElement && active !== document.body ? active : null
    openDialogs.push(layer)
    document.body.classList.add('modal-open')
    document.addEventListener('keydown', handleKeydown)

    await nextTick()
    const dialog = dialogRef.value
    if (!dialog) return
    const body = dialog.querySelector<HTMLElement>('.modal-body')
    if (body) body.scrollTop = 0
    if (topDialog() === layer && !dialog.contains(document.activeElement)) {
      tabEdges(dialog).first.focus({ preventScroll: true })
    }
  },
  { immediate: true }
)

onBeforeUnmount(closeLayer)
</script>

<style scoped>
.sources-drawer-overlay { align-items: stretch; justify-content: flex-end; padding: 0; }
.sources-drawer-panel { width: min(100%, 480px); max-width: 480px; height: 100dvh; max-height: 100dvh; margin: 0; border-radius: 0; display: flex; flex-direction: column; }
.sources-drawer-panel :deep(.modal-body) { min-height: 0; flex: 1; overflow-y: auto; }
</style>
