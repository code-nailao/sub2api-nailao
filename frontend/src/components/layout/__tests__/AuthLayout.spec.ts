import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'
import AuthLayout from '../AuthLayout.vue'

const store = vi.hoisted(() => ({
  siteLogo: '', siteName: 'Sources', publicSettingsLoaded: false, fetchPublicSettings: vi.fn(),
  cachedPublicSettings: { site_subtitle: 'Workspace', console_corner_radius: 8 },
}))
vi.mock('@/stores', () => ({ useAppStore: () => reactive(store) }))
enableAutoUnmount(afterEach)

describe('authentication shell', () => {
  it('retains the form and footer while branding loads and respects site corners', async () => {
    const settings = reactive(store)
    const view = mount(AuthLayout, {
      slots: { default: '<form><input /></form>', footer: '<a href="/register">Register</a>' },
    })
    const input = view.get('input').element
    expect(view.get('.auth-identity').attributes('aria-busy')).toBe('true')
    expect(view.find('h1').exists()).toBe(false)
    expect(view.get('a').attributes('href')).toBe('/register')
    expect(view.element.style.getPropertyValue('--su-panel-radius')).toBe('8px')
    settings.publicSettingsLoaded = true
    settings.cachedPublicSettings.console_corner_radius = 0
    await nextTick()
    expect(view.get('input').element).toBe(input)
    expect(view.get('h1').text()).toBe('Sources')
    expect(view.get('.auth-identity').text()).toContain('Workspace')
    expect(view.get('img').attributes('src')).toBe('/logo.svg')
    expect(view.element.style.getPropertyValue('--su-panel-radius')).toBe('0px')
    expect(view.element.style.getPropertyValue('--su-control-radius')).toBe('0px')
  })
})
