import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick, reactive } from 'vue'
import { flushPromises, mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import AppHeader from '@/components/layout/AppHeader.vue'
import { appearance, disposeAppearance } from '../../../../../extensions/sources-brand/appearance'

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
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh' } }),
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
        AnnouncementBell: true,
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
  vi.useRealTimers()
  vi.unstubAllGlobals()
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
  state.app.contactInfo = ''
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
    const plaza = w.get('header [aria-label="nav.modelPlaza"]')
    expect(plaza.classes().some(name => name === 'hidden' || name.endsWith(':hidden'))).toBe(false)
    expect(plaza.get('span').text()).toBe('nav.modelPlaza')
    expect(plaza.get('span').classes()).toEqual(expect.arrayContaining(['hidden', 'sm:inline']))
    expect(trigger.attributes('title')).toBe('Example')
    expect(trigger.text().includes('Example')).toBe(!collapsed)
    await trigger.trigger('click')
    const menu = w.get('#console-account-slot .account-popover')
    expect(menu.text()).toContain('nav.profile')
    expect(menu.text()).toContain('nav.apiKeys')
    expect(menu.text()).toContain('nav.logout')
    expect(menu.text().includes('onboarding.restartTour')).toBe(role === 'admin')
    expect(menu.find('a[href*="github.com"]').exists()).toBe(false)
    expect(menu.findAll('[data-entry]').map(item => item.text())).toEqual(['nav.appearance', 'nav.accountLanguage'])
    expect(menu.find('.account-submenu').exists()).toBe(false)
    expect(menu.find('input, [aria-pressed]').exists()).toBe(false)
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
    const settings = menu.get('[data-entry="appearance"]')
    const main = menu.get('.account-main')
    main.element.scrollTop = 42
    await settings.trigger('click')
    expect(main.attributes('inert')).toBeDefined()
    expect(menu.findAll('input[name="account-mode"]')).toHaveLength(3)
    await menu.get('.account-back button').trigger('click')
    expect(document.activeElement).toBe(settings.element)
    expect(main.element.scrollTop).toBe(42)
    expect(main.attributes('inert')).toBeUndefined()
    const language = menu.get('[data-entry="language"]')
    await language.trigger('click')
    expect(menu.find('.account-appearance').exists()).toBe(false)
    expect(menu.findAll('.account-language button')).toHaveLength(2)
    await menu.get('.account-submenu').trigger('keydown', { key: 'Escape' })
    expect(document.activeElement).toBe(language.element)
    expect(trigger.attributes('aria-expanded')).toBe('true')
    expect(state.app.mobileOpen).toBe(true)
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

describe('account submenus', () => {
  it('enters the current mode from the keyboard, applies edits and restores both defaults', async () => {
    appearance().configure({ console_theme_color: 'ink', console_theme_mode: 'light' })
    const change = vi.fn()
    appearance().onChange(change)
    const w = render()
    const trigger = w.get('.account-trigger')
    await trigger.trigger('keydown', { key: 'ArrowUp' })
    expect(document.activeElement).toBe(menuAction('nav.logout').element)
    const settings = w.get('[data-entry="appearance"]')
    await settings.trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    const menu = w.get('.account-submenu')
    expect(menu.attributes('id')).toBe(settings.attributes('aria-controls'))
    expect(menu.findAll('legend').map(item => item.text())).toEqual(['nav.displayMode', expect.stringContaining('nav.themeColor')])
    expect(menu.findAll('[name="account-mode"]').map(input => input.attributes('value'))).toEqual(['system', 'light', 'dark'])
    expect(menu.findAll('[name="account-palette"]')).toHaveLength(10)
    expect(document.activeElement).toBe(menu.get('input[value="light"]').element)
    expect(change).not.toHaveBeenCalled()
    await menu.get('input[value="dark"]').setValue()
    await menu.get('input[value="teal"]').setValue()
    expect(change.mock.calls).toEqual([[{ mode: 'dark' }], [{ color: 'teal' }]])
    expect(w.get('.console-mode').attributes('aria-label')).toBe('home.switchToLight')
    expect(w.get('.account-submenu').element).toBe(menu.element)
    await menu.get('legend button').trigger('click')
    expect(change).toHaveBeenLastCalledWith({ color: '', mode: '' })
    expect(document.activeElement).toBe(menu.get('input[value="light"]').element)
    expect(appearance().state).toMatchObject({ color: 'ink', mode: 'light', hasOverrides: false })
    await menu.trigger('keydown', { key: 'ArrowLeft' })
    expect(w.find('.account-submenu').exists()).toBe(false)
    expect(document.activeElement).toBe(settings.element)
    await settings.trigger('keydown', { key: 'ArrowDown' })
    const language = w.get('[data-entry="language"]')
    expect(document.activeElement).toBe(language.element)
    await language.trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    expect(document.activeElement).toBe(w.get('.account-language button[aria-pressed="true"]').element)
    await w.get('.account-submenu').trigger('keydown', { key: 'Escape' })
    expect(document.activeElement).toBe(language.element)
    await language.trigger('keydown', { key: 'Escape' })
    expect(document.activeElement).toBe(trigger.element)
  })

  it.each(['left', 'right'])('delays hover, keeps the crossing clickable and fits on the %s', async side => {
    vi.useFakeTimers()
    state.app.backendModeEnabled = side === 'left'
    const w = render()
    await w.get('.account-trigger').trigger('click')
    const menu = w.get('.account-popover')
    const settings = menu.get('[data-entry="appearance"]')
    const left = side === 'left' ? window.innerWidth - 272 : 16
    vi.spyOn(menu.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(left, 300, 256, 400))
    vi.spyOn(settings.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(left, 690, 256, 36))
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(260)
    await settings.trigger('pointerenter', { pointerType: 'mouse' })
    expect(menu.find('.account-submenu').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(150)
    const panel = menu.get<HTMLElement>('.account-submenu')
    expect(parseFloat(panel.element.style.left)).toBe(side === 'left' ? -264 : 264)
    expect(parseFloat(panel.element.style.top) + 300 + 260).toBeLessThan(window.innerHeight)
    expect(menu.find('.account-back').exists()).toBe(false)
    await settings.trigger('pointerleave')
    await vi.advanceTimersByTimeAsync(120)
    await panel.trigger('pointerenter')
    await vi.advanceTimersByTimeAsync(300)
    await panel.get('input[value="teal"]').setValue()
    expect(appearance().state.color).toBe('teal')
    await panel.trigger('pointerleave')
    await vi.advanceTimersByTimeAsync(300)
    expect(menu.find('.account-submenu').exists()).toBe(false)
    await settings.trigger('pointerenter')
    await settings.trigger('pointerleave')
    await vi.advanceTimersByTimeAsync(300)
    expect(menu.find('.account-submenu').exists()).toBe(false)
  })

  it('ignores touch hover and preserves keyboard access when switching by pointer', async () => {
    vi.useFakeTimers()
    const w = render()
    await w.get('.account-trigger').trigger('click')
    const settings = w.get('[data-entry="appearance"]')
    const language = w.get('[data-entry="language"]')
    await settings.trigger('pointerenter', { pointerType: 'touch' })
    await vi.advanceTimersByTimeAsync(300)
    expect(w.find('.account-submenu').exists()).toBe(false)
    await settings.trigger('click')
    expect(document.activeElement).toBe(w.get('input[name="account-mode"]:checked').element)
    await settings.trigger('pointerleave')
    await language.trigger('pointerenter')
    await vi.advanceTimersByTimeAsync(100)
    expect(w.find('.account-appearance').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(150)
    expect(w.find('.account-appearance').exists()).toBe(false)
    expect(w.findAll('.account-language button').map(item => item.attributes('aria-pressed'))).toEqual(['false', 'true'])
    expect(document.activeElement).toBe(language.element)
    await language.trigger('keydown', { key: 'Escape' })
    expect(w.find('.account-submenu').exists()).toBe(false)
    expect(w.find('.account-popover').exists()).toBe(true)
  })

  it('uses one panel when neither side fits and repositions it on resize', async () => {
    vi.useFakeTimers()
    vi.stubGlobal('innerWidth', 680)
    const w = render()
    await w.get('.account-trigger').trigger('click')
    const menu = w.get('.account-popover')
    vi.spyOn(menu.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(190, 100, 256, 280))
    const settings = menu.get('[data-entry="appearance"]')
    await settings.trigger('pointerenter')
    await vi.advanceTimersByTimeAsync(300)
    expect(menu.find('.account-submenu').exists()).toBe(false)
    await settings.trigger('click')
    expect(menu.find('.account-back').exists()).toBe(true)
    const panel = menu.get('.account-submenu').element
    vi.stubGlobal('innerWidth', 1100)
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(menu.find('.account-back').exists()).toBe(false)
    expect(menu.get('.account-submenu').element).toBe(panel)
    vi.stubGlobal('innerHeight', 480)
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(menu.find('.account-back').exists()).toBe(true)
    document.body.click()
    await nextTick()
    expect(w.find('.account-popover').exists()).toBe(false)
  })

  it('hides personal appearance immediately when disabled but retains language and admin access', async () => {
    const w = render()
    await w.get('.account-trigger').trigger('click')
    await w.get('[data-entry="appearance"]').trigger('click')
    const settings = { console_theme_customizable: false }
    appearance().configure(settings)
    await flushPromises()
    expect(w.find('.account-submenu, [data-entry="appearance"], .console-mode').exists()).toBe(false)
    expect(document.activeElement).toBe(w.get('[data-entry="language"]').element)
    appearance().configure(settings, true)
    await nextTick()
    expect(w.find('[data-entry="appearance"]').exists()).toBe(true)
  })
})

describe('administrator controls', () => {
  it('keeps the plaza available before documentation with the sidebar open and a frozen wallet', async () => {
    state.app.docUrl = 'https://docs.example.test/'
    state.app.cachedPublicSettings.model_plaza_enabled = true
    state.auth.user.frozen_balance = 2
    const w = render('admin')
    await nextTick()
    const plaza = w.get('header [aria-label="nav.modelPlaza"]')
    expect(plaza.classes().some(name => name.endsWith(':hidden'))).toBe(false)
    expect(plaza.element.nextElementSibling).toBe(w.get('header a[target="_blank"]').element)
    expect(w.getComponent(RouterLinkStub).props('to')).toEqual({ path: '/model-plaza', query: { embedded: '1' } })
    expect(w.get('header .console-wallet').attributes('aria-label')).toContain('common.frozenBalance')
  })

  it('honors the model plaza feature flag even with the sidebar collapsed', async () => {
    const w = render('admin', true)
    await nextTick()
    expect(w.find('header [aria-label="nav.modelPlaza"]').exists()).toBe(false)
  })

  it('keeps the configured links, guide and logout usable with the sidebar collapsed', async () => {
    state.app.contactInfo = 'support'
    state.app.docUrl = 'https://docs.example.test/'
    state.app.cachedPublicSettings.model_plaza_enabled = true
    const w = render('admin', true)
    await nextTick()
    expect(w.get('header a[target="_blank"]').attributes('href')).toBe(state.app.docUrl)
    const plaza = w.getComponent(RouterLinkStub)
    expect(plaza.props('to')).toEqual({ path: '/model-plaza', query: { embedded: '1' } })
    const trigger = w.get('#console-account-slot .account-trigger')
    await trigger.trigger('click')
    expect(w.get('.account-popover a[target="_blank"]').attributes('href')).toBe(state.app.docUrl)
    expect(w.get('.account-popover').text()).toContain(state.app.contactInfo)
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
    expect(w.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual([
      '/profile', '/profile?tab=notifications', '/keys',
    ])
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
