import { watchEffect, type Ref } from 'vue'
import { useAppStore } from '@/stores/app'
import { consoleCornerSizes } from './cornerRadius'

// Dialogs and menus can be teleported to body outside the application root.
export function useConsoleCorners(enabled: Ref<boolean>) {
  const app = useAppStore()
  watchEffect(onCleanup => {
    if (!enabled.value) return
    const sizes = consoleCornerSizes(app.cachedPublicSettings?.console_corner_radius)
    const style = document.body.style
    for (const [kind, size] of Object.entries(sizes)) {
      style.setProperty(`--console-radius-${kind}`, `${size}px`)
    }
    onCleanup(() => {
      for (const kind of Object.keys(sizes)) style.removeProperty(`--console-radius-${kind}`)
    })
  }, { flush: 'sync' })
}
