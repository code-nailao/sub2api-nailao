import { ref, watch } from 'vue'
import { getFloatingPanelPosition } from '@/utils/floatingPanel'

// The trigger and the panel share a relative wrapper. A panel teleported to
// body can keep its own positioning and stop clicks inside it from bubbling.
export function useToolbarMenu(width?: number) {
  const open = ref(false)
  const root = ref<HTMLElement | null>(null)
  const style = ref<Record<string, string>>()

  watch(open, (visible, _, onCleanup) => {
    if (!visible) return
    const closeOutside = (event: MouseEvent) => {
      if (!root.value || !event.composedPath().includes(root.value)) open.value = false
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
      event.preventDefault()
      open.value = false
      root.value?.querySelector<HTMLButtonElement>('button[aria-expanded]')?.focus({ preventScroll: true })
    }
    const reposition = () => {
      if (!root.value || !width) return
      const rect = root.value.getBoundingClientRect()
      const panel = getFloatingPanelPosition(rect, document.documentElement.clientWidth || window.innerWidth,
        window.innerHeight, { maxWidth: width, mobileBreakpoint: 0, gap: 6, viewportPadding: 12 })
      style.value = {
        left: `${panel.left - rect.left}px`,
        width: `${panel.width}px`,
        maxHeight: `${Math.min(320, panel.maxHeight)}px`,
        ...(panel.top === null ? { bottom: 'calc(100% + 6px)' } : { top: 'calc(100% + 6px)' }),
      }
    }
    if (width) {
      reposition()
      window.addEventListener('resize', reposition)
    }
    document.addEventListener('click', closeOutside)
    document.addEventListener('keydown', escape)
    onCleanup(() => {
      window.removeEventListener('resize', reposition)
      document.removeEventListener('click', closeOutside)
      document.removeEventListener('keydown', escape)
    })
  })
  return { open, root, style }
}
