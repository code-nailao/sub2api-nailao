import { computed, onScopeDispose, shallowRef } from 'vue'
import { useMounted, usePreferredReducedMotion } from '@vueuse/core'
import { appearance, resolvePalette } from '@/features/sources/useAppearance'

// Canvas needs resolved colors. The console's neutral palette can change
// independently of the user's accent and light/dark preference.
export function useChartTheme() {
  const controller = appearance()
  const state = shallowRef(controller.state)
  onScopeDispose(controller.subscribe(value => { state.value = value }))
  const mounted = useMounted()
  const motion = usePreferredReducedMotion()

  return computed(() => {
    const { color, isDark } = state.value
    const styles = mounted.value
      ? getComputedStyle(document.querySelector('.sources-console') ?? document.body)
      : undefined
    const read = (name: string) => styles?.getPropertyValue(name).trim()
    const text = read('--console-text') || (isDark ? '#c5ccd6' : '#404957')
    const grid = read('--console-line') || (isDark ? '#282d35' : '#e1e5eb')
    const surface = read('--console-surface') || (isDark ? '#111418' : '#ffffff')
    const strong = read('--console-strong') || (isDark ? '#edf0f5' : '#1c212b')
    const accent = read('--console-active-icon') || resolvePalette(color).colors[isDark ? 400 : 700]

    return {
      isDark,
      text,
      grid,
      surface,
      accent,
      // Draw at final coordinates while keeping native hover transitions.
      animation: motion.value === 'reduce' ? false as const : { duration: 0 },
      tooltip: {
        backgroundColor: surface,
        borderColor: accent,
        borderWidth: 1,
        titleColor: strong,
        bodyColor: text,
        footerColor: strong,
        multiKeyBackground: surface,
        cornerRadius: parseFloat(read('--su-control-radius') || read('--console-radius-control') || '6'),
        padding: 8,
        boxWidth: 9,
        boxHeight: 9,
        boxPadding: 4,
        bodySpacing: 4
      }
    }
  })
}
