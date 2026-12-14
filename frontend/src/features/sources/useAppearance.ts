import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { appearance, type ColorMode } from '../../../../extensions/sources-brand/appearance'

export { appearance } from '../../../../extensions/sources-brand/appearance'
export { palettes, resolvePalette } from '../../../../extensions/sources-brand/tokens.mjs'

export const appearanceSaveFailed = ref(false)

export const appearanceModes = [
  { key: 'light', icon: 'sun', label: 'nav.appearanceLight' },
  { key: 'dark', icon: 'moon', label: 'nav.appearanceDark' },
  { key: 'system', icon: 'monitor', label: 'nav.appearanceSystem' },
] as const

export function useAppearance() {
  const controller = appearance()
  const state = shallowRef(controller.state)
  const unsubscribe = controller.subscribe(value => { state.value = value })
  onScopeDispose(unsubscribe)
  return {
    customizable: computed(() => state.value.customizable !== false),
    hasOverrides: computed(() => state.value.hasOverrides),
    reset: () => controller.reset(),
    color: computed(() => state.value.color),
    mode: computed(() => state.value.mode),
    setMode: (mode: ColorMode) => controller.setMode(mode),
    isDark: computed(() => state.value.isDark),
    storageAvailable: computed(() => state.value.storageAvailable),
    setColor: (key: unknown) => controller.setColor(key),
    toggleTheme: () => controller.toggleDark(),
  }
}
