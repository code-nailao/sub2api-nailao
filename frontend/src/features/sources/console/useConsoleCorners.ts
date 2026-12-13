import { watchEffect, type Ref } from 'vue'
import { useAppStore } from '@/stores/app'
import { normalizeConsoleCornerRadius } from './cornerRadius'

// Dialogs and menus can be teleported to body outside the application root.
export function useConsoleCorners(enabled: Ref<boolean>) {
  const app = useAppStore()
  watchEffect(onCleanup => {
    if (!enabled.value) return
    const radius = normalizeConsoleCornerRadius(app.cachedPublicSettings?.console_corner_radius)
    const style = document.body.style
    const sizes = { card: radius, control: Math.round(radius * 0.75), inner: Math.round(radius / 2) }
    for (const [kind, size] of Object.entries(sizes)) {
      style.setProperty(`--console-radius-${kind}`, `${size}px`)
    }
    onCleanup(() => {
      for (const kind of Object.keys(sizes)) style.removeProperty(`--console-radius-${kind}`)
    })
  }, { flush: 'sync' })
}
