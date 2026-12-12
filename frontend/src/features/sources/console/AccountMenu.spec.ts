import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick } from 'vue'
import { mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import AppHeader from '@/components/layout/AppHeader.vue'
import { disposeAppearance } from '../../../../../extensions/sources-brand/appearance'

const state = vi.hoisted(() => ({
  auth: { user: { id: 1, role: 'user', username: 'Example', email: '', avatar_url: '', balance: 1, frozen_balance: 0 }, isAdmin: false, isSimpleMode: false },
  app: { backendModeEnabled: false, sidebarCollapsed: false, docUrl: '', contactInfo: '',
    cachedPublicSettings: { payment_enabled: true, payment_balance_disabled: false } },
}))
vi.mock('@/stores', () => ({
  useAppStore: () => state.app,
  useAuthStore: () => state.auth,
  useOnboardingStore: () => ({ replay: vi.fn() }),
}))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({ customMenuItems: [] }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/keys', meta: {} }), useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/router/title', () => ({ resolveRouteMetaKeys: () => ({}) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => state.app }))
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
  disposeAppearance()
  document.documentElement.classList.remove('dark')
  document.documentElement.removeAttribute('style')
  delete document.documentElement.dataset.themeColor
  localStorage.clear()
  state.auth.isSimpleMode = false
  state.auth.user.frozen_balance = 0
  state.app.cachedPublicSettings = { payment_enabled: true, payment_balance_disabled: false }
  document.body.innerHTML = ''
  vi.restoreAllMocks()
})

describe('account menu placement', () => {
  it.each([false, true])('mounts one usable footer menu on first render (collapsed=%s)', async (collapsed) => {
    const w = render(false, collapsed)
    await nextTick()
    const trigger = w.get('aside .account-trigger')
    expect(w.find('header .account-trigger').exists()).toBe(false)
    expect(w.findAll('header .console-wallet')).toHaveLength(1)
    expect(w.findAll('announcement-bell-stub')).toHaveLength(1)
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
    expect(w.find('.console-header-actions').exists()).toBe(false)
    expect(w.findAll('announcement-bell-stub')).toHaveLength(1)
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

describe('user header actions', () => {
  it('toggles the shared mode while keeping the current palette', async () => {
    localStorage.setItem('theme-color', 'teal')
    localStorage.setItem('theme', 'light')
    const w = render()
    const button = w.get('button.console-mode')
    expect(button.attributes('aria-label')).toBe('home.switchToDark')
    await button.trigger('click')
    expect(button.attributes('aria-label')).toBe('home.switchToLight')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(localStorage.getItem('theme')).toBe('dark')
    await button.trigger('click')
    expect(localStorage.getItem('theme')).toBe('light')
    expect(localStorage.getItem('theme-color')).toBe('teal')
  })

  it('links to recharge with the available amount and discloses holds separately', () => {
    state.auth.user.frozen_balance = 2
    const w = render()
    const link = w.getComponent(RouterLinkStub)
    expect(link.props('to')).toBe('/purchase')
    expect(link.get('.wallet-amount').text()).toBe('$1.00')
    expect(link.find('.balance-trail').exists()).toBe(true)
    expect(link.get('.wallet-breakdown').text()).toContain('$3.00')
    expect(link.attributes('aria-label')).toContain('common.frozenBalance $2.00')
  })

  it.each(['simple', 'disabled', 'subscription-only'])('keeps a static wallet under %s settings', restriction => {
    state.auth.isSimpleMode = restriction === 'simple'
    state.app.cachedPublicSettings.payment_enabled = restriction !== 'disabled'
    state.app.cachedPublicSettings.payment_balance_disabled = restriction === 'subscription-only'
    const w = render()
    expect(w.get('.console-wallet').element.tagName).toBe('SPAN')
    expect(w.find('.balance-trail').exists()).toBe(false)
    expect(w.get('.console-wallet').attributes('aria-label')).not.toContain('nav.recharge')
  })
})
