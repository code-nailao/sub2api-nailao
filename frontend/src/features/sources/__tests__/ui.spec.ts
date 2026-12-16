import { describe, expect, it } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import UApp from '@nuxt/ui/components/App.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { iconLoaded } from '@iconify/vue'
import icons from '@nuxt/ui/runtime/vue/plugins/icons.js'
import { presets } from '../../../../../extensions/sources-brand/presets'
import { resolveNeutral } from '../../../../../extensions/sources-brand/neutrals'
import { isThemeColor } from '../../../../../extensions/sources-brand/tokens.mjs'

describe('shared UI integration', () => {
  it('keeps five distinct presets on existing site preference fields', () => {
    expect(presets.every(preset => isThemeColor(preset.color))).toBe(true)
    expect(new Set(presets.map(p => [p.color, resolveNeutral(p.neutral, p.color)].join('/'))).size).toBe(5)
  })

  it('ships the local navigation icons and applies the real primary action recipe without a second toast queue', async () => {
    const root = document.createElement('div')
    const app = createApp({
      render: () => h(UApp, { toaster: null }, {
        default: () => h(UButton, { icon: 'i-lucide-plus', label: 'Create' }),
      }),
    })
    app.use(createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { render: () => null } }] }))
    // Exercise the actual Vite icon bundle. The color plugin injects CSS
    // layers (not parsed by jsdom); its rendered styles are checked in Chrome.
    app.use(icons)
    app.mount(root)
    try {
      await nextTick()
      // The rest of the rail uses Sources' built-in SVG paths.
      for (const icon of [
        'tags', 'store', 'chart-spline', 'badge-check', 'badge-percent', 'tickets',
        'hand-coins', 'arrow-left-right', 'file-chart-column', 'list-ordered', 'package-open',
      ]) {
        expect(iconLoaded('lucide:' + icon), icon).toBe(true)
      }
      const button = root.querySelector('button')!
      expect(button.classList.contains('su-button-solid')).toBe(true)
      expect(button.classList.contains('min-h-9')).toBe(true)
      expect(button.querySelector('svg')).not.toBeNull()
      expect(root.querySelectorAll('[data-reka-toast-viewport]')).toHaveLength(0)
    } finally {
      app.unmount()
    }
  })
})
