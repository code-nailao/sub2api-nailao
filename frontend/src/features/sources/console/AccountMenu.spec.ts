import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick, reactive } from 'vue'
import { flushPromises, mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import AppHeader from '@/components/layout/AppHeader.vue'
import { disposeAppearance } from '../../../../../extensions/sources-brand/appearance'

const state = vi.hoisted(() => ({
  auth: {
    user: { id: 1, role: 'user', username: 'Example', email: '', avatar_url: '', balance: 1, frozen_balance: 0 },
    get isAdmin() { return this.user.role === 'admin' },
    isSimpleMode: false,
    logout: vi.fn(),
  },
  app: {
    backendModeEnabled: false, sidebarCollapsed: false, docUrl: '', contactInfo: '',
    mobileOpen: false,
    toggleMobileSidebar() { this.mobileOpen = !this.mobileOpen },
    setMobileOpen(open: boolean) { this.mobileOpen = open },
    cachedPublicSettings: { payment_enabled: true, payment_balance_disabled: false, model_plaza_enabled: false },
  },
  replay: vi.fn(),
  push: vi.fn(),
}))
vi.mock('@/stores', () => ({
  useAppStore: () => reactive(state.app),
  useAuthStore: () => state.auth,
  useOnboardingStore: () => ({ replay: state.replay }),
}))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({ customMenuItems: [] }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/keys', meta: {} }), useRouter: () => ({ push: state.push }) }))
vi.mock('@/router/title', () => ({ resolveRouteMetaKeys: () => ({}) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => state.app }))
vi.mock('@/utils/siteBillingMode', () => ({ resolveSiteBillingMode: () => 'recharge_only' }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

let wrapper: VueWrapper
function render(role: 'user' | 'admin' = 'user', collapsed = false) {
  state.auth.user.role = role
  state.app.sidebarCollapsed = collapsed
  wrapper = mount(defineComponent({
    components: { AppHeader },
    template: '<div><aside id="console-sidebar" tabindex="-1"><div id="console-account-slot" /></aside><AppHeader /></div>',
  }), {
    attachTo: document.body,
    global: {
      mocks: { $t: (key: string) => key },
      stubs: {
        transition: true,
        RouterLink: RouterLinkStub,
        SidebarThemePicker: true,
        AnnouncementBell: true,
        LocaleSwitcher: true,
        SubscriptionProgressMini: true,
      },
    },
  })
  return wrapper
}

function menuAction(label: string) {
  const button = wrapper.findAll<HTMLButtonElement>('.account-popover button').find(item => item.text() === label)
  if (!button) throw new Error(`Missing menu action ${label}`)
  return button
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
  state.app.backendModeEnabled = false
  state.app.mobileOpen = false
  state.app.docUrl = ''
  state.app.cachedPublicSettings = { payment_enabled: true, payment_balance_disabled: false, model_plaza_enabled: false }
  document.body.innerHTML = ''
  vi.clearAllMocks()
  vi.restoreAllMocks()
})

describe.each(['user', 'admin'] as const)('%s account menu', (role) => {
  it.each([false, true])('mounts one usable footer menu on first render (collapsed=%s)', async (collapsed) => {
    state.app.cachedPublicSettings.model_plaza_enabled = true
    const w = render(role, collapsed)
    await nextTick()
    const trigger = w.get('#console-account-slot .account-trigger')
    expect(w.findAll('.account-trigger')).toHaveLength(1)
    expect(w.findAll('header .console-mode')).toHaveLength(1)
    expect(w.findAll('header .console-wallet')).toHaveLength(1)
    expect(w.findAll('header .console-wallet .balance-halo')).toHaveLength(1)
    expect(w.findAll('header .console-wallet .balance-trail')).toHaveLength(1)
    const icon = w.get('header .wallet-icon')
    expect(icon.attributes('stroke-width')).toBe('1.5')
    expect(icon.get('path').attributes('d')).toMatch(/^M2\.25 18\.75a60\.07 /)
    expect(w.find('header a.console-wallet').exists()).toBe(role === 'user')
    expect(w.findAll('announcement-bell-stub')).toHaveLength(1)
    expect(w.get('header [aria-label="nav.modelPlaza"]').classes().includes('lg:hidden')).toBe(!collapsed)
    expect(trigger.attributes('title')).toBe('Example')
    expect(trigger.text().includes('Example')).toBe(!collapsed)
    await trigger.trigger('click')
    const menu = w.get('#console-account-slot .account-popover')
    expect(menu.text()).toContain('nav.profile')
    expect(menu.text()).toContain('nav.apiKeys')
    expect(menu.text()).toContain('nav.logout')
    expect(menu.text().includes('onboarding.restartTour')).toBe(role === 'admin')
    expect(menu.find('a[href*="github.com"]').exists()).toBe(false)
    expect(menu.findAll('sidebar-theme-picker-stub')).toHaveLength(1)
    expect(menu.findAll('locale-switcher-stub')).toHaveLength(1)
    const action = menuAction('nav.logout')
    action.element.focus()
    await action.trigger('keydown', { key: 'Escape' })
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger.element)
  })

  it('keeps one account in the drawer, even after collapsing the desktop rail', async () => {
    const viewport = Object.assign(new EventTarget(), { media: '(min-width: 1024px)', matches: false })
    const matchMedia = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query =>
      query === viewport.media ? viewport as MediaQueryList : matchMedia(query))
    state.auth.user.frozen_balance = 2
    const w = render(role, true)
    await nextTick()
    const trigger = w.get('#console-account-slot .account-trigger')
    const drawer = w.get('header [aria-label="common.toggleMenu"]')
    expect(w.find('header .account-trigger').exists()).toBe(false)
    expect(w.findAll('.account-trigger')).toHaveLength(1)
    expect(w.findAll('header .console-mode')).toHaveLength(1)
    expect(w.findAll('header .console-wallet')).toHaveLength(1)
    expect(w.findAll('announcement-bell-stub')).toHaveLength(1)
    await drawer.trigger('click')
    expect(drawer.attributes('aria-expanded')).toBe('true')
    expect(document.activeElement).toBe(w.get('aside').element)
    expect(trigger.text()).toContain('Example')
    await trigger.trigger('click')
    expect(state.app.mobileOpen).toBe(true)
    const menu = w.get('#console-account-slot .account-popover')
    expect(menu.text()).toContain('nav.logout')
    expect(menu.text()).toContain('common.frozenBalance $2.00')
    expect(menu.find('sidebar-theme-picker-stub').exists()).toBe(true)
    expect(menu.find('locale-switcher-stub').exists()).toBe(true)
    await menu.trigger('keydown', { key: 'Escape' })
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(state.app.mobileOpen).toBe(true)
    expect(document.activeElement).toBe(trigger.element)
    await trigger.trigger('click')
    await w.get('.account-popover .dropdown-item').trigger('click')
    expect(state.app.mobileOpen).toBe(false)
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(drawer.element)

    await drawer.trigger('click')
    await trigger.trigger('click')
    reactive(state.app).setMobileOpen(false)
    await nextTick()
    expect(w.find('.account-popover').exists()).toBe(false)
    await drawer.trigger('click')
    await trigger.trigger('click')
    viewport.matches = true
    viewport.dispatchEvent(Object.assign(new Event('change'), { matches: true }))
    await nextTick()
    expect(w.get('#console-account-slot .account-trigger').element).toBe(trigger.element)
    expect(trigger.text()).not.toContain('Example')
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(w.find('.account-popover').exists()).toBe(false)
  })

  it('toggles the shared mode while keeping the current palette', async () => {
    localStorage.setItem('theme-color', 'teal')
    localStorage.setItem('theme', 'light')
    const w = render(role)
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
})

describe('administrator controls', () => {
  it('keeps the configured links, guide and logout usable with the sidebar collapsed', async () => {
    state.app.docUrl = 'https://docs.example.test/'
    state.app.cachedPublicSettings.model_plaza_enabled = true
    const w = render('admin', true)
    await nextTick()
    expect(w.get('header a[target="_blank"]').attributes('href')).toBe(state.app.docUrl)
    const plaza = w.getComponent(RouterLinkStub)
    expect(plaza.props('to')).toEqual({ path: '/model-plaza', query: { embedded: '1' } })
    const trigger = w.get('#console-account-slot .account-trigger')
    await trigger.trigger('click')
    await menuAction('onboarding.restartTour').trigger('click')
    expect(state.replay).toHaveBeenCalledOnce()
    expect(trigger.attributes('aria-expanded')).toBe('false')
    await trigger.trigger('click')
    await menuAction('nav.logout').trigger('click')
    await flushPromises()
    expect(state.auth.logout).toHaveBeenCalledOnce()
    expect(state.push).toHaveBeenCalledWith('/login')
  })

  it('omits the guide in simple mode and retains the plaza outside the sidebar', async () => {
    state.auth.isSimpleMode = true
    state.app.cachedPublicSettings.model_plaza_enabled = true
    const w = render('admin')
    await nextTick()
    expect(w.get('header [aria-label="nav.modelPlaza"]').classes()).not.toContain('lg:hidden')
    await w.get('#console-account-slot .account-trigger').trigger('click')
    expect(w.get('.account-popover').text()).not.toContain('onboarding.restartTour')
    expect(w.get('.account-popover').text()).toContain('nav.logout')
  })
})

describe('header wallet permissions', () => {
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

  it.each(['standard', 'backend', 'simple'])('keeps the %s admin wallet read-only with focusable hold details', async mode => {
    state.app.backendModeEnabled = mode === 'backend'
    state.auth.isSimpleMode = mode === 'simple'
    state.auth.user.frozen_balance = 2
    const w = render('admin')
    await nextTick()
    const wallet = w.get<HTMLSpanElement>('header span.console-wallet')
    expect(wallet.classes()).toContain('console-wallet-lit')
    expect(wallet.get('.balance-trail').attributes('aria-hidden')).toBe('true')
    expect(wallet.get('.balance-halo').attributes('aria-hidden')).toBe('true')
    expect(wallet.attributes('tabindex')).toBe('0')
    wallet.element.focus()
    expect(document.activeElement).toBe(wallet.element)
    expect(wallet.attributes('aria-label')).toContain('common.frozenBalance $2.00')
    expect(wallet.attributes('aria-label')).not.toContain('nav.recharge')
    await wallet.trigger('click')
    expect(state.push).not.toHaveBeenCalled()
    await w.get('#console-account-slot .account-trigger').trigger('click')
    expect(w.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual(['/profile', '/keys'])
  })

  it('keeps logout but no personal routes or recharge for a regular user in backend mode', async () => {
    state.app.backendModeEnabled = true
    state.app.cachedPublicSettings.model_plaza_enabled = true
    const w = render()
    await nextTick()
    await w.get('header .account-trigger').trigger('click')
    expect(w.get('.account-popover').text()).toContain('nav.logout')
    expect(w.get('header span.console-wallet').attributes('aria-label')).not.toContain('nav.recharge')
    expect(w.find('subscription-progress-mini-stub').exists()).toBe(false)
    expect(w.findAllComponents(RouterLinkStub)).toHaveLength(0)
  })

  it.each(['simple', 'disabled', 'subscription-only'])('keeps a static user wallet under %s settings', restriction => {
    state.auth.isSimpleMode = restriction === 'simple'
    state.app.cachedPublicSettings.payment_enabled = restriction !== 'disabled'
    state.app.cachedPublicSettings.payment_balance_disabled = restriction === 'subscription-only'
    const w = render()
    expect(w.get('.console-wallet').element.tagName).toBe('SPAN')
    expect(w.get('.console-wallet').classes()).not.toContain('console-wallet-lit')
    expect(w.find('.balance-halo').exists()).toBe(false)
    expect(w.find('.balance-trail').exists()).toBe(false)
    expect(w.get('.console-wallet').attributes('aria-label')).not.toContain('nav.recharge')
  })
})
