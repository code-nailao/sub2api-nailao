import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, inject, nextTick, onMounted, provide, reactive, ref } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter, useRoute } from 'vue-router'
import { adminOverviewKey } from '@/features/sources/console/adminMetrics'
import { consolePageKey } from '@/features/sources/console/consoleShell'
import { settingsReaderKey } from '@/features/sources/console/settingsRead'
import App from '@/App.vue'
import AppLayout from '../AppLayout.vue'

enableAutoUnmount(afterEach)

const api = vi.hoisted(() => ({
  getSettings: vi.fn(async () => ({})),
  getStats: vi.fn(async () => ({ total_actual_cost: 0 })),
  tour: vi.fn(() => ({ replayTour: vi.fn() })),
}))
vi.mock('@/api', () => ({ adminAPI: { settings: api } }))
vi.mock('@/api/setup', () => ({ getSetupStatus: async () => ({ needs_setup: false }) }))
vi.mock('@/api/usage', () => ({ usageAPI: api }))
vi.mock('@/composables/useOnboardingTour', () => ({ useOnboardingTour: api.tour }))
vi.mock('@/i18n', () => ({ i18n: { global: { locale: { value: 'en' }, t: (key: string) => key } } }))
vi.mock('vue-i18n', async original => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
vi.mock('@nuxt/ui/components/App.vue', () => ({ default: { inheritAttrs: false, template: '<slot />' } }))
vi.mock('@/components/admin/AdminComplianceDialog.vue', () => ({ __esModule: true, default: { template: '<dialog open />' } }))
vi.mock('@/components/common/AnnouncementPopup.vue', () => ({
  __esModule: true,
  default: {
    template: '<div id="popup" />',
    mounted() { document.body.style.overflow = 'hidden' },
  },
}))

function session() {
  return reactive({
    auth: {
      user: { id: 1, role: 'user', username: 'Example' } as { id: number; role: string; username: string } | null,
      get isAuthenticated() { return !!this.user },
      get isAdmin() { return this.user?.role === 'admin' },
      isSimpleMode: false,
    },
    app: {
      cachedPublicSettings: { model_plaza_enabled: true, subscription_enabled: false, risk_control_enabled: true },
      siteName: 'Example', siteLogo: '', docUrl: '', publicSettingsLoaded: true,
      fetchPublicSettings: vi.fn(), sidebarCollapsed: false, sidebarScrollTop: 0, mobileOpen: false,
      setMobileOpen(open: boolean) { this.mobileOpen = open },
      toggleMobileSidebar() { this.mobileOpen = !this.mobileOpen },
    },
    admin: {
      customMenuItems: [], reset: vi.fn(), loaded: false,
      fetch: vi.fn(async (_force, read) => {
        await read()
        state.admin.loaded = true
      }),
    },
    guide: { setReplayCallback: vi.fn(), getDriverInstance: vi.fn(), isCurrentStep: () => false },
    compliance: { initialized: true, loading: false, shouldShow: false, fetchStatus: vi.fn(), reset: vi.fn() },
    announcements: { currentPopup: null as object | null, fetchAnnouncements: vi.fn(), reset: vi.fn() },
    subscriptions: { clear: vi.fn(), stopPolling: vi.fn(), startPolling: vi.fn(), fetchActiveSubscriptions: vi.fn(async () => []) },
  })
}
let state: ReturnType<typeof session>
vi.mock('@/stores', () => ({
  useAppStore: () => state.app,
  useAuthStore: () => state.auth,
  useAdminSettingsStore: () => state.admin,
  useOnboardingStore: () => state.guide,
  useAdminComplianceStore: () => state.compliance,
  useSubscriptionStore: () => state.subscriptions,
  useAnnouncementStore: () => state.announcements,
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => state.auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => state.app }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => state.guide }))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => state.admin }))

const mountedPage = vi.fn()
const overview = { stats: ref({ today_tokens: 0, rpm: 0 }), refresh: vi.fn() }
const Metrics = defineComponent({
  setup() {
    const page = inject(consolePageKey)!
    return () => h('div', { id: 'indicators' }, String(page.value?.overview === overview))
  },
})

function view(path: string) {
  return defineComponent({
    setup() {
      const route = useRoute()
      mountedPage(path)
      if (path === '/admin/dashboard') provide(adminOverviewKey, overview)
      if (path === '/admin/settings') onMounted(inject(settingsReaderKey)!)
      return () => {
        const content = () => h('input', { 'data-page': path })
        if (path === '/admin/ops' && route.query.fullscreen) return content()
        if (path === '/custom/:id') {
          const standalone = route.query.studio_view === 'standalone'
          return h(AppLayout, {
            mode: standalone ? 'studio-standalone' : 'studio',
            class: { 'sources-console': standalone },
          }, content)
        }
        if (path === '/model-plaza' && !(route.query.embedded === '1' && state.auth.isAuthenticated)) return content()
        return h(AppLayout, { style: { maxWidth: route.query.width } }, content)
      }
    },
  })
}

async function render(path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      ...['/dashboard', '/keys', '/usage', '/custom/:id', '/admin/accounts', '/admin/dashboard', '/admin/settings',
        '/admin/risk-control', '/admin/prompt-audit', '/admin/ops'].map(path => ({
        path, name: path, meta: { requiresAuth: true, requiresAdmin: path.startsWith('/admin/'), title: path },
        component: view(path),
      })),
      { path: '/model-plaza', name: 'ModelPlaza', meta: { requiresAuth: false }, component: view('/model-plaza') },
      { path: '/home', meta: { requiresAuth: false }, component: { template: '<article>Home</article>' } },
      { path: '/oauth/mcp/authorize', name: 'MCPOAuthAuthorize', meta: { requiresAuth: true }, component: { template: '<article>Consent</article>' } },
      { path: '/:pathMatch(.*)*', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  const wrapper = mount(App, {
    attachTo: document.body,
    global: {
      plugins: [router],
      mocks: { $t: (key: string) => key },
      stubs: {
        Toast: true, Icon: true, VersionBadge: true, AnnouncementBell: true, SidebarThemePicker: true,
        LocaleSwitcher: true, AdminSidebarMetrics: Metrics, SubscriptionProgressMini: true,
      },
    },
  })
  await flushPromises()
  await vi.dynamicImportSettled()
  return { wrapper, router }
}

beforeEach(() => {
  state = session()
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.clearAllMocks()
  document.body.innerHTML = ''
  document.body.style.overflow = ''
})

describe('persistent console', () => {
  it('leaves public pages alone, loads popups on demand and cancels delayed work on sign-out', async () => {
    state.auth.user = null
    const { wrapper } = await render('/home')
    expect(wrapper.get('article').text()).toBe('Home')
    expect(wrapper.find('aside, header, dialog, #popup').exists()).toBe(false)
    expect(api.tour).not.toHaveBeenCalled()
    expect(state.announcements.fetchAnnouncements).not.toHaveBeenCalled()
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    state.auth.user = { id: 1, role: 'user', username: 'Example' }
    await nextTick()
    document.body.style.overflow = 'auto'
    state.announcements.currentPopup = {}
    await flushPromises()
    await vi.dynamicImportSettled()
    expect(wrapper.find('#popup').exists()).toBe(true)
    expect(document.body.style.overflow).toBe('hidden')
    state.announcements.currentPopup = null
    await nextTick()
    expect(document.body.style.overflow).toBe('auto')
    state.auth.user = null
    await nextTick()
    expect(wrapper.find('#popup').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(3100)
    document.dispatchEvent(new Event('visibilitychange'))
    expect(state.announcements.fetchAnnouncements).not.toHaveBeenCalled()
  })

  it('does not revive the shell or its shortcut when leaving during the first async mount', async () => {
    const { wrapper, router } = await render('/home')
    await router.push('/keys')
    await router.push('/home')
    await vi.dynamicImportSettled()
    expect(wrapper.get('article').text()).toBe('Home')
    expect(wrapper.find('aside, header, .console-search').exists()).toBe(false)
    const event = new KeyboardEvent('keydown', { key: 'k', metaKey: true, cancelable: true })
    window.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(false)
    await router.push('/keys')
    await vi.dynamicImportSettled()
    expect(wrapper.findAll('#console-sidebar')).toHaveLength(1)
    expect(wrapper.findAll('#console-account-slot .account-trigger')).toHaveLength(1)
  })

  it('keeps one shell across user pages and embedded plaza, preserving query edits and footer teleport', async () => {
    state.auth.user!.id = 2
    const { wrapper, router } = await render('/keys')
    const selectors = ['header', '#console-sidebar', '.console-search', '.console-wallet', '.console-balance', '#console-account-slot .account-trigger']
    const original = selectors.map(selector => wrapper.get(selector).element)
    const nav = wrapper.get('.sidebar-nav').element
    nav.scrollTop = 45
    const input = wrapper.get('main > input')
    await input.setValue('draft')
    await router.replace('/keys?filter=active')
    expect(wrapper.get('main > input').element).toBe(input.element)
    expect(mountedPage).toHaveBeenCalledOnce()
    await wrapper.get('.account-trigger').trigger('click')
    await router.push('/usage')
    expect(wrapper.find('.account-popover').exists()).toBe(false)
    expect(wrapper.get('header h1').text()).toBe('/usage')
    expect(wrapper.get('.sidebar-link-active').attributes('href')).toBe('/usage')
    await router.push('/model-plaza?embedded=1')
    expect(wrapper.get('.sidebar-link-active').attributes('href')).toBe('/model-plaza?embedded=1')
    selectors.forEach((selector, index) => expect(wrapper.get(selector).element).toBe(original[index]))
    expect(nav.scrollTop).toBe(45)
    expect(api.tour).toHaveBeenCalledOnce()
    expect(api.getStats).toHaveBeenCalledOnce()
    await router.push('/model-plaza')
    expect(wrapper.find('#console-sidebar').exists()).toBe(false)
    expect(wrapper.find('header').exists()).toBe(false)
    expect(state.app.sidebarScrollTop).toBe(45)
    await router.push('/keys')
    expect(wrapper.get('.sidebar-nav').element.scrollTop).toBe(45)
    await router.push('/oauth/mcp/authorize')
    expect(wrapper.find('main').exists()).toBe(false)
    expect(wrapper.get('article').text()).toBe('Consent')
  })

  it('releases search before history scrolling, retaining one shortcut handler only in the console', async () => {
    const { wrapper, router } = await render('/keys')
    const dialog = wrapper.get<HTMLDialogElement>('dialog.nav-search').element
    dialog.showModal = vi.fn(() => { dialog.open = true })
    dialog.close = vi.fn(() => { dialog.open = false })
    const shortcut = () => {
      const event = new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }
    await router.push('/usage')
    expect(shortcut()).toBe(true)
    await nextTick()
    expect(dialog.open).toBe(true)
    expect(document.activeElement).toBe(wrapper.get('[role="combobox"]').element)
    const returned = new Promise<void>(resolve => {
      const off = router.afterEach(() => { off(); resolve() })
    })
    router.back()
    await returned
    await nextTick()
    expect(router.currentRoute.value.path).toBe('/keys')
    expect(dialog.open).toBe(false)
    expect(document.body.style.getPropertyValue('--console-search-padding')).toBe('')
    expect(wrapper.get('dialog.nav-search').element).toBe(dialog)
    expect(shortcut()).toBe(true)
    expect(dialog.showModal).toHaveBeenCalledTimes(2)
    await router.push('/home')
    expect(shortcut()).toBe(false)
    expect(document.body.style.getPropertyValue('--console-search-padding')).toBe('')
  })

  it('keeps mobile spending reads behind the drawer while the header wallet stays mounted', async () => {
    const matchMedia = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query =>
      query === '(min-width: 1024px)' ? { ...matchMedia(query), matches: false } : matchMedia(query))
    state.app.sidebarCollapsed = true
    state.auth.user!.id = 3
    const { wrapper, router } = await render('/keys')
    const wallet = wrapper.get('.console-wallet').element
    const toggle = wrapper.get('header [aria-controls="console-sidebar"]')
    expect(api.getStats).not.toHaveBeenCalled()
    expect(wrapper.get('aside').attributes('inert')).toBeDefined()
    await toggle.trigger('click')
    expect(api.getStats).toHaveBeenCalledOnce()
    expect(wrapper.get('aside').classes()).toContain('w-64')
    await router.push('/usage')
    expect(state.app.mobileOpen).toBe(false)
    expect(state.app.sidebarCollapsed).toBe(true)
    expect(document.activeElement).toBe(toggle.element)
    expect(wrapper.get('.console-wallet').element).toBe(wallet)
    expect(wrapper.find('.console-balance').exists()).toBe(false)
  })

  it('retains the workspace on mode changes and forwards only the current page’s styles', async () => {
    const { wrapper, router } = await render('/custom/test?studio_view=standalone')
    const workspace = wrapper.get('main > input').element
    expect(wrapper.get('.sources-console main').classes()).toContain('h-full')
    expect(wrapper.find('header, aside').exists()).toBe(false)
    expect(api.getStats).not.toHaveBeenCalled()
    await router.replace('/custom/test')
    expect(wrapper.get('main > input').element).toBe(workspace)
    const header = wrapper.get('header')
    expect(header.get('h1').element.parentElement?.classList.contains('sr-only')).toBe(true)
    await router.push('/keys')
    expect(wrapper.get('header').element).toBe(header.element)
    expect(header.get('h1').element.parentElement?.classList.contains('sr-only')).toBe(false)
    await router.replace('/keys?width=90vw')
    expect(wrapper.get<HTMLElement>('.sources-console').element.style.maxWidth).toBe('90vw')
    await router.push('/usage')
    expect(wrapper.get<HTMLElement>('.sources-console').element.style.maxWidth).toBe('')
  })

  it.each(['/keys', '/usage', '/model-plaza?embedded=1'])('defers privileged chrome on direct personal entry to %s', async path => {
    state.auth.user!.role = 'admin'
    Object.assign(state.compliance, { initialized: false, loading: true })
    const { wrapper } = await render(path)
    expect(wrapper.find('header, aside, main').exists()).toBe(false)
    Object.assign(state.compliance, { initialized: true, loading: false, shouldShow: true })
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(wrapper.find('dialog[open]').exists()).toBe(true)
    expect(wrapper.find('header, aside, main').exists()).toBe(false)
    expect(api.getSettings).not.toHaveBeenCalled()
    state.compliance.shouldShow = false
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(wrapper.findAll('#console-sidebar')).toHaveLength(1)
    expect(api.getSettings).toHaveBeenCalledOnce()
  })

  it('gates both the page and sidebar, shares the cold settings read and preserves late-challenged drafts', async () => {
    state.auth.user!.role = 'admin'
    state.compliance.initialized = false
    state.compliance.loading = true
    const { wrapper, router } = await render('/admin/settings')
    expect(wrapper.find('header, aside, main, dialog').exists()).toBe(false)
    expect(mountedPage).not.toHaveBeenCalled()
    Object.assign(state.compliance, { initialized: true, loading: false, shouldShow: true })
    await nextTick()
    await vi.dynamicImportSettled()
    expect(wrapper.get('dialog[open]')).toBeTruthy()
    expect(wrapper.find('header, aside').exists()).toBe(false)
    expect(mountedPage).not.toHaveBeenCalled()
    expect(api.getSettings).not.toHaveBeenCalled()
    expect(state.compliance.fetchStatus).not.toHaveBeenCalled()
    state.compliance.shouldShow = false
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(api.getSettings).toHaveBeenCalledOnce()
    expect(wrapper.findAll('header')).toHaveLength(1)
    const input = wrapper.get<HTMLInputElement>('main > input')
    await input.setValue('draft')
    state.compliance.shouldShow = true
    await nextTick()
    expect(wrapper.get<HTMLInputElement>('main > input').element.value).toBe('draft')
    await router.push('/admin/accounts')
    expect(wrapper.find('header, aside, main').exists()).toBe(false)
    expect(mountedPage).toHaveBeenCalledOnce()
  })

  it('passes the active dashboard overview through the persistent sidebar and keeps fullscreen query changes local', async () => {
    state.auth.user!.role = 'admin'
    const { wrapper, router } = await render('/admin/dashboard')
    const sidebar = wrapper.get('aside').element
    const indicators = wrapper.get('#indicators')
    expect(indicators.text()).toBe('true')
    await router.push('/keys')
    expect(wrapper.get('aside').element).toBe(sidebar)
    expect(indicators.text()).toBe('false')
    await router.push('/admin/dashboard')
    expect(indicators.text()).toBe('true')
    expect(wrapper.get('#indicators').element).toBe(indicators.element)
    expect(wrapper.get('header .console-wallet').element.tagName).toBe('SPAN')
    await router.push('/admin/ops')
    await router.replace('/admin/ops?fullscreen=1')
    expect(wrapper.find('header, aside').exists()).toBe(false)
    expect(wrapper.get('main').classes()).toContain('contents')
    await router.replace('/admin/ops')
    expect(wrapper.findAll('header')).toHaveLength(1)
    expect(mountedPage.mock.calls.filter(([path]) => path === '/admin/ops')).toHaveLength(1)
    expect(api.getSettings).toHaveBeenCalledOnce()
  })

  it('reveals a newly active link when navigating into a previously collapsed admin group', async () => {
    state.auth.user!.role = 'admin'
    const { wrapper, router } = await render('/admin/prompt-audit')
    const button = wrapper.get('[aria-label="nav.sections.adminSystem"]')
    await button.trigger('click')
    expect(button.attributes('aria-expanded')).toBe('false')
    const nav = wrapper.get('.sidebar-nav').element
    Object.defineProperties(nav, { scrollHeight: { value: 600 }, clientHeight: { value: 400 } })
    nav.getBoundingClientRect = () => new DOMRect(0, 100, 200, 400)
    vi.spyOn(HTMLAnchorElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 480, 200, 40))
    await router.push('/admin/risk-control')
    expect(button.attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('.admin-children .sidebar-link-active').attributes('href')).toBe('/admin/risk-control')
    expect(nav.scrollTop).toBe(40)
  })

  it('drops stale session UI and never mounts an unwrapped protected page on logout or role loss', async () => {
    state.auth.user!.role = 'admin'
    const { wrapper, router } = await render('/admin/accounts')
    const sidebar = wrapper.get('aside').element
    wrapper.get('.sidebar-nav').element.scrollTop = 78
    state.app.mobileOpen = true
    await nextTick()
    state.auth.user!.id++
    await nextTick()
    expect(wrapper.get('aside').element).not.toBe(sidebar)
    expect(state.app.sidebarScrollTop).toBe(0)
    expect(state.app.mobileOpen).toBe(false)
    expect(state.admin.reset).toHaveBeenCalledOnce()
    expect(state.announcements.reset).toHaveBeenCalledOnce()
    expect(state.subscriptions.clear).toHaveBeenCalledOnce()
    expect(state.compliance.reset).toHaveBeenCalledOnce()
    state.auth.user!.role = 'user'
    await nextTick()
    expect(wrapper.find('header, aside, main, input').exists()).toBe(false)
    expect(mountedPage).toHaveBeenCalledTimes(2)
    await router.push('/keys')
    state.auth.user = null
    await nextTick()
    expect(wrapper.find('header, aside, main, input').exists()).toBe(false)
    expect(mountedPage).toHaveBeenCalledTimes(3)
    await router.push('/model-plaza?embedded=1')
    expect(wrapper.find('aside').exists()).toBe(false)
    expect(wrapper.get('input').attributes('data-page')).toBe('/model-plaza')
  })
})
