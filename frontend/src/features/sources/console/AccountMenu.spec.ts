import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick } from 'vue'
import { mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import AppHeader from '@/components/layout/AppHeader.vue'

const state = vi.hoisted(() => ({
  auth: { user: { id: 1, role: 'user', username: 'Example', email: '', avatar_url: '' }, isAdmin: false, isSimpleMode: false },
  app: { backendModeEnabled: false, sidebarCollapsed: false, docUrl: '', contactInfo: '' },
}))
vi.mock('@/stores', () => ({
  useAppStore: () => state.app,
  useAuthStore: () => state.auth,
  useOnboardingStore: () => ({ replay: vi.fn() }),
}))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({ customMenuItems: [] }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/keys', meta: {} }), useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/router/title', () => ({ resolveRouteMetaKeys: () => ({}) }))
vi.mock('@/utils/featureFlags', () => ({ FeatureFlags: {}, isFeatureFlagEnabled: () => false }))
vi.mock('@/utils/siteBillingMode', () => ({ resolveSiteBillingMode: () => 'recharge_only' }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

let wrapper: VueWrapper
function render(admin = false, collapsed = false) {
  state.auth.isAdmin = admin
  state.auth.user.role = admin ? 'admin' : 'user'
  state.app.sidebarCollapsed = collapsed
  wrapper = mount(defineComponent({
    components: { AppHeader },
    template: '<div><aside><div id="console-account-slot" /></aside><AppHeader /></div>',
  }), {
    attachTo: document.body,
    global: {
      mocks: { $t: (key: string) => key },
      stubs: { RouterLink: RouterLinkStub, SidebarThemePicker: true, AnnouncementBell: true, LocaleSwitcher: true, SubscriptionProgressMini: true },
    },
  })
  return wrapper
}
afterEach(() => {
  wrapper?.unmount()
  document.body.innerHTML = ''
  vi.restoreAllMocks()
})

describe('account menu placement', () => {
  it.each([false, true])('mounts one usable footer menu on first render (collapsed=%s)', async (collapsed) => {
    const w = render(false, collapsed)
    await nextTick()
    const trigger = w.get('aside .account-trigger')
    expect(w.find('header .account-trigger').exists()).toBe(false)
    expect(trigger.text().includes('Example')).toBe(!collapsed)
    await trigger.trigger('click')
    expect(w.get('aside .account-popover').text()).toContain('nav.profile')
    expect(w.find('aside sidebar-theme-picker-stub').exists()).toBe(true)
    expect(w.find('aside locale-switcher-stub').exists()).toBe(true)
    await trigger.trigger('keydown', { key: 'Escape' })
    expect(w.get('.account-trigger').attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger.element)
  })

  it('keeps the admin guide and account links in the header without an upstream repository link', async () => {
    const w = render(true)
    await nextTick()
    await w.get('header .account-trigger').trigger('click')
    const menu = w.get('header .account-popover')
    expect(menu.text()).toContain('onboarding.restartTour')
    expect(menu.text()).toContain('nav.logout')
    expect(menu.find('a[href*="github.com"]').exists()).toBe(false)
    expect(menu.find('sidebar-theme-picker-stub').exists()).toBe(true)
    document.body.click()
    await nextTick()
    expect(w.get('.account-trigger').attributes('aria-expanded')).toBe('false')
  })
})
