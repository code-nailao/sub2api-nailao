import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAppStore } from '@/stores/app'
import { useOnboardingStore } from '@/stores/onboarding'
import { useOnboardingTour } from '../useOnboardingTour'

const auth = vi.hoisted(() => ({ user: { role: 'admin' }, isSimpleMode: false }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/i18n', () => ({ i18n: {} }))
vi.mock('@/api/admin/system', () => ({ checkUpdates: vi.fn() }))
vi.mock('@/api/auth', () => ({ getPublicSettings: vi.fn() }))

function mountLayout(autoStart = false) {
  return mount({
    setup: () => useOnboardingTour({ storageKey: 'test-guide', autoStart }),
    template: '<div />'
  })
}

let layout: ReturnType<typeof mountLayout>
beforeEach(() => {
  vi.useFakeTimers()
  // Drive the real driver.js highlight callbacks with the same clock as the tour.
  vi.spyOn(window, 'requestAnimationFrame').mockImplementation(cb => window.setTimeout(() => cb(Date.now()), 16))
  setActivePinia(createPinia())
  localStorage.clear()
  auth.user.role = 'admin'
  layout = mountLayout()
})
afterEach(() => {
  useOnboardingStore().getDriverInstance()?.destroy()
  layout.unmount()
  document.body.replaceChildren()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('administrator tour navigation', () => {
  it('enables Skip before the first animation finishes and restores the collapsed rail', async () => {
    const app = useAppStore()
    layout.unmount()
    layout = mountLayout(true)
    app.setSidebarCollapsed(true)
    layout.vm.replayTour()
    await nextTick()
    expect(app.sidebarCollapsed).toBe(false)
    const skip = document.querySelector<HTMLButtonElement>('.driver-popover-prev-btn')!
    expect(skip.disabled).toBe(false)
    skip.click()
    await vi.advanceTimersByTimeAsync(1100)
    expect(layout.vm.hasSeen()).toBe(true)
    expect(useOnboardingStore().getDriverInstance()).toBeNull()
    expect(app.sidebarCollapsed).toBe(true)
  })

  it('reopens the drawer only for sidebar steps and restores it after a layout remount', async () => {
    vi.stubGlobal('innerWidth', 320)
    const app = useAppStore()
    app.setSidebarCollapsed(true)
    document.body.innerHTML = `<aside class="sidebar">
      <a id="sidebar-group-manage"></a><a id="sidebar-channel-manage"></a>
      <a data-tour="sidebar-my-keys"></a></aside><button data-tour="groups-create-btn"></button>`
    const scroll = vi.fn()
    document.querySelectorAll('a').forEach(a => { a.scrollIntoView = scroll })
    await layout.vm.startTour()
    const store = useOnboardingStore()
    const driver = store.getDriverInstance()!
    const highlight = async (selector: string) => {
      const index = driver.getConfig().steps!.findIndex(step => step.element === selector)
      driver.moveTo(index)
      await vi.advanceTimersByTimeAsync(450)
      expect(driver.getActiveElement()).toBe(document.querySelector(selector))
    }
    await highlight('#sidebar-group-manage')
    expect(app.mobileOpen).toBe(true)
    layout.unmount()
    layout = mountLayout()
    expect(store.getDriverInstance()).toBe(driver)
    await highlight('[data-tour="groups-create-btn"]')
    expect(app.mobileOpen).toBe(false)
    await highlight('#sidebar-channel-manage')
    expect(app.mobileOpen).toBe(true)
    app.setMobileOpen(false)
    await highlight('[data-tour="sidebar-my-keys"]')
    expect(app.mobileOpen).toBe(true)
    expect(scroll).toHaveBeenCalledWith({ block: 'nearest' })
    driver.destroy()
    expect(app.mobileOpen).toBe(false)
    expect(app.sidebarCollapsed).toBe(true)
  })

  it('leaves the user sidebar and welcome controls unchanged', async () => {
    auth.user.role = 'user'
    const app = useAppStore()
    app.setSidebarCollapsed(true)
    await layout.vm.startTour()
    expect(app.sidebarCollapsed).toBe(true)
    expect(document.querySelector<HTMLButtonElement>('.driver-popover-prev-btn')!.disabled).toBe(true)
    await vi.advanceTimersByTimeAsync(450)
  })
})
