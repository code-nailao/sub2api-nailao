import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { disposeAppearance } from '../../../../../extensions/sources-brand/appearance'
import { spyOnStorage } from './storageSpy'
import SidebarThemePicker from '../SidebarThemePicker.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

beforeEach(() => { disposeAppearance(); localStorage.clear() })
afterEach(() => {
  disposeAppearance()
  vi.restoreAllMocks()
  document.documentElement.classList.remove('dark')
  document.documentElement.removeAttribute('style')
  delete document.documentElement.dataset.themeColor
})

describe('appearance inside the account menu', () => {
  it('shows every palette and the three modes without nested menus', async () => {
    const w = mount(SidebarThemePicker)
    expect(w.findAll('[name="account-palette"]')).toHaveLength(10)
    expect(w.findAll('[name="account-mode"]')).toHaveLength(3)
    expect(w.get('input[name="account-palette"]:checked').attributes('value')).toBe('tide-blue')
    expect(w.get('input[name="account-mode"]:checked').attributes('value')).toBe('system')
    await w.get('input[aria-label="nav.themeInk"]').setValue()
    expect(document.documentElement.dataset.themeColor).toBe('ink')
    expect(localStorage.getItem('theme-color')).toBe('ink')
    await w.get('input[value="teal"]').setValue()
    await w.get('input[value="dark"]').setValue()
    expect(localStorage.getItem('theme-color')).toBe('teal')
    expect(localStorage.getItem('theme')).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    await w.get('input[value="light"]').setValue()
    expect(document.documentElement.classList.contains('dark')).toBe(false)
    await w.get('input[value="system"]').setValue()
    expect(localStorage.getItem('theme')).toBeNull()
    expect(localStorage.getItem('theme-color')).toBe('teal')
    w.unmount()
  })

  it('prevents intermediate sidebar focus when pressing a swatch or mode, leaving label activation intact', async () => {
    const w = mount(SidebarThemePicker, { attachTo: document.body })
    for (const [key, field] of [['teal', 'theme-color'], ['dark', 'theme']]) {
      const label = w.get(`input[value="${key}"]`).element.closest('label')!
      const event = new MouseEvent('mousedown', { bubbles: true, cancelable: true })
      label.querySelector('span')!.dispatchEvent(event)
      expect(event.defaultPrevented).toBe(true)
      label.click()
      expect(localStorage.getItem(field)).toBe(key)
    }
    w.unmount()
  })

  it('keeps temporary selections visible and reports unavailable storage', async () => {
    const w = mount(SidebarThemePicker)
    spyOnStorage('setItem').mockImplementation(() => { throw new Error('blocked') })
    await w.get('input[value="red"]').setValue()
    expect(document.documentElement.dataset.themeColor).toBe('red')
    expect(w.get('[role="status"]').text()).toBe('nav.themeColorTemporary')
    w.unmount()
  })
})
