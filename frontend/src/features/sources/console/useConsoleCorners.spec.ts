import { effectScope, reactive, ref } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { useConsoleCorners } from './useConsoleCorners'

const settings = reactive<{ console_corner_radius?: number }>({})
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: settings }) }))

describe('console corners', () => {
  it('follows saved settings in the layout and teleported dialogs and clears them outside the console', () => {
    const enabled = ref(true)
    const scope = effectScope()
    const sizes = () => ['card', 'action', 'control', 'inner'].map(key => document.body.style.getPropertyValue(`--console-radius-${key}`))
    try {
      scope.run(() => useConsoleCorners(enabled))
      expect(sizes()).toEqual(['8px', '7px', '6px', '4px'])
      settings.console_corner_radius = 0
      expect(sizes()).toEqual(['0px', '0px', '0px', '0px'])
      settings.console_corner_radius = 13
      expect(sizes()).toEqual(['13px', '11px', '10px', '7px'])
      enabled.value = false
      expect(sizes()).toEqual(['', '', '', ''])
      enabled.value = true
      expect(sizes()).toEqual(['13px', '11px', '10px', '7px'])
    } finally {
      scope.stop()
    }
    expect(sizes()).toEqual(['', '', '', ''])
  })
})
