import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'
import type { CustomMenuItem, SidebarOrder } from '@/types'
import { sidebarDraft } from '@/features/sources/console/sidebarOrder'
import apiClient from '@/api/client'
import AppSidebar from '../AppSidebar.vue'

const customMenuItems: CustomMenuItem[] = [
  { id: 'studio', label: 'Studio', url: window.location.origin + '/studio', visibility: 'user', icon_svg: '', sort_order: 0 },
  { id: 'help', label: 'Help', url: 'https://example.org/help', visibility: 'admin', icon_svg: '', sort_order: 1 },
]
const state = reactive({
  teams: { enabled: false },
  route: { path: '/admin/dashboard' },
  tour: { isCurrentStep: vi.fn(() => true), nextStep: vi.fn() },
  app: {
    sidebarCollapsed: false, mobileOpen: false, sidebarScrollTop: 0,
    siteName: 'Sources', siteLogo: '', siteVersion: '1.2.3', publicSettingsLoaded: true,
    backendModeEnabled: false,
    cachedPublicSettings: {
      custom_menu_items: customMenuItems, billing_menu_order: ['orders', 'redeem', 'purchase'],
      user_sidebar_order: {} as SidebarOrder,
      model_plaza_enabled: false, channel_monitor_enabled: true, plugin_management_enabled: false,
      risk_control_enabled: false, mcp_enabled: true, affiliate_enabled: true, payment_enabled: true,
    },
    toggleSidebar() { this.sidebarCollapsed = !this.sidebarCollapsed }, setMobileOpen: vi.fn(),
  },
  auth: { token: null as string | null, isAdmin: true, isSimpleMode: true, user: null as { id: number } | null },
  admin: { opsMonitoringEnabled: true, paymentEnabled: false, adminSidebarOrder: {} as SidebarOrder, customMenuItems, fetch: vi.fn() },
})

vi.mock('@/features/sources/teams/state', () => ({ useTeams: () => state.teams }))
vi.mock('@/stores', () => ({
  useAppStore: () => state.app,
  useAuthStore: () => state.auth,
  useAdminSettingsStore: () => state.admin,
  useOnboardingStore: () => state.tour,
}))
vi.mock('vue-router', () => ({ useRoute: () => state.route, useRouter: () => ({ push: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => state.app }))

let wrapper: ReturnType<typeof mount>
function render() {
  wrapper = mount(AppSidebar, {
    global: {
      stubs: { RouterLink: RouterLinkStub, VersionBadge: true, Icon: true, AdminSidebarMetrics: true, SidebarBalance: true },
    },
  })
  return wrapper
}
function paths(section?: string) {
  if (state.auth.isAdmin && section && !section.startsWith('admin')) {
    return wrapper.get('[data-module=adminPersonal]').findAllComponents(RouterLinkStub)
      .filter(link => link.attributes('data-personal-section') === section)
      .map(link => String(link.props('to')))
  }
  return wrapper.get(section ? `[data-section=${section}]` : '.sidebar-nav')
    .findAllComponents(RouterLinkStub).map(link => String(link.props('to')))
}
function moduleButton(name: string) {
  return wrapper.get(`button[aria-label="nav.sections.${name}"]`)
}
async function expand(name: string) {
  const button = moduleButton(name)
  if (button.attributes('aria-expanded') === 'false') await button.trigger('click')
}
function modulePaths(name: string) {
  return wrapper.get(`[data-module=${name}]`).findAllComponents(RouterLinkStub).map(link => String(link.props('to')))
}
async function openSearch() {
  const dialog = wrapper.get('dialog').element as HTMLDialogElement
  dialog.showModal = () => { dialog.open = true }
  await wrapper.get('.console-search').trigger('click')
}

beforeEach(() => {
  state.teams.enabled = false
  state.app.cachedPublicSettings.custom_menu_items = customMenuItems
  state.app.sidebarScrollTop = 0
  state.app.cachedPublicSettings.risk_control_enabled = false
  state.app.cachedPublicSettings.payment_enabled = true
  state.app.cachedPublicSettings.model_plaza_enabled = false
  state.app.cachedPublicSettings.channel_monitor_enabled = true
  state.app.cachedPublicSettings.plugin_management_enabled = false
  state.app.cachedPublicSettings.user_sidebar_order = {}
  state.admin.adminSidebarOrder = {}
  state.admin.customMenuItems = customMenuItems
  state.app.sidebarCollapsed = false
  state.app.mobileOpen = false
  state.admin.paymentEnabled = false
  state.route.path = '/admin/dashboard'
  state.auth.user = null
  state.auth.isAdmin = true
  state.auth.isSimpleMode = true
  state.admin.opsMonitoringEnabled = true
})
afterEach(() => { wrapper?.unmount(); vi.clearAllMocks(); vi.restoreAllMocks() })

describe('private console link', () => {
  const url = 'https://console.example.test/tools/'
  const selector = 'a[aria-label="nav.privateConsole"]'

  function signIn(id: number) {
    state.auth.user = { id }
    state.auth.token = crypto.randomUUID()
    localStorage.setItem('auth_token', state.auth.token)
    localStorage.setItem('auth_user', JSON.stringify(state.auth.user))
  }

  beforeEach(() => signIn(1))
  afterEach(() => {
    vi.useRealTimers()
    state.auth.token = null
    localStorage.removeItem('auth_token')
    localStorage.removeItem('auth_user')
  })

  it.each([url, 'https://console.example.test:443/tools/', 'https://127.0.0.1:1024/', 'https://127.0.0.1:65535/'])(
    'opens the exact authorized link without credentials, opener or referrer (%s)', async url => {
      const get = vi.spyOn(apiClient, 'get').mockResolvedValue({ data: { url } })
      render()
      await flushPromises()
      expect(get).toHaveBeenCalledWith('/auth/private-console-link', { signal: expect.any(AbortSignal) })
      const link = wrapper.get(selector)
      expect(link.attributes()).toMatchObject({
        href: url, target: '_blank', rel: 'noopener noreferrer', referrerpolicy: 'no-referrer',
      })
      expect(localStorage.getItem('auth_user')).not.toContain(url)
      state.app.sidebarCollapsed = true
      await nextTick()
      expect(link.attributes('title')).toBe('nav.privateConsole')
      expect(link.classes()).toContain('sidebar-link-collapsed')
      state.auth.isAdmin = false
      await nextTick()
      expect(wrapper.find(selector).exists()).toBe(false)
    })

  it('never asks for a link for a regular user', async () => {
    state.auth.isAdmin = false
    const get = vi.spyOn(apiClient, 'get').mockResolvedValue({ data: { url } })
    render()
    await flushPromises()
    expect(get).not.toHaveBeenCalled()
    expect(wrapper.find(selector).exists()).toBe(false)
  })

  it.each([undefined, 'javascript:void(0)', 'http://console.test', 'https://user@console.test',
    url + '?secret', url + '#fragment', url + '%0a', url + '../', '//console.test', 'https://bad..test', 'https://console.localhost'])(
    'hides an absent or unsafe response (%s)', async value => {
      vi.spyOn(apiClient, 'get').mockResolvedValue({ data: { url: value } })
      render()
      await flushPromises()
      expect(wrapper.find(selector).exists()).toBe(false)
    })

  it.each([
    'https://127.0.0.1/', 'https://127.0.0.1:443/', 'https://127.0.0.1:1023/',
    'https://127.0.0.1:65536/', 'https://127.0.0.1:01024/', 'https://127.0.0.1:1024',
    'http://127.0.0.1:1024/', 'HTTPS://127.0.0.1:1024/', 'https://user@127.0.0.1:1024/',
    'https://127.0.0.2:1024/', 'https://[::1]:1024/', 'https://192.0.2.1:1024/',
    'https://127.1:1024/', 'https://0177.0.0.1:1024/', 'https://127.0.0.1.:1024/',
    'https://0x7f000001:1024/', 'https://2130706433:1024/', 'https://localhost:1024/',
    ...['/', 'tools', './', '%2f', '?', '?next=other', '#', '#fragment'].map(suffix => 'https://127.0.0.1:1024/' + suffix),
  ])('rejects noncanonical or unsafe local destinations (%s)', async value => {
    vi.spyOn(apiClient, 'get').mockResolvedValue({ data: { url: value } })
    render()
    await flushPromises()
    expect(wrapper.find(selector).exists()).toBe(false)
  })

  it('drops a late response after switching to another admin', async () => {
    let finish!: () => void
    const get = vi.spyOn(apiClient, 'get')
      .mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve({ data: { url } }) }))
      .mockResolvedValue({ data: {} })
    render()
    signIn(2)
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(2)
    expect(get.mock.calls[0][1]?.signal?.aborted).toBe(true)
    finish()
    await flushPromises()
    expect(wrapper.find(selector).exists()).toBe(false)
  })

  it.each(['auth_token', 'auth_user'])('removes the link when another tab clears %s', async key => {
    vi.spyOn(apiClient, 'get').mockResolvedValue({ data: { url } })
    render()
    await flushPromises()
    expect(wrapper.find(selector).exists()).toBe(true)
    localStorage.removeItem(key)
    window.dispatchEvent(new StorageEvent('storage', { key }))
    await nextTick()
    expect(wrapper.find(selector).exists()).toBe(false)
  })

  it.each(['revoked', 'unavailable'])('clears the visible link if the next check is %s', async result => {
    vi.useFakeTimers()
    const get = vi.spyOn(apiClient, 'get').mockResolvedValueOnce({ data: { url } })
    if (result === 'revoked') get.mockResolvedValueOnce({ data: {} })
    else get.mockRejectedValueOnce(new Error('unavailable'))
    render()
    await flushPromises()
    expect(wrapper.find(selector).exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(wrapper.find(selector).exists()).toBe(false)
  })
})

describe('mobile drawer', () => {
  it('keeps the hidden drawer inert and the open drawer full width without changing the desktop preference', async () => {
    const viewport = Object.assign(new EventTarget(), { media: '(min-width: 1024px)', matches: false })
    const matchMedia = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query =>
      query === viewport.media ? viewport as MediaQueryList : matchMedia(query))
    state.app.sidebarCollapsed = true
    render()
    const sidebar = wrapper.get('aside')
    expect(sidebar.attributes('inert')).toBeDefined()
    state.app.mobileOpen = true
    await nextTick()
    expect(sidebar.attributes('inert')).toBeUndefined()
    expect(sidebar.classes()).toContain('w-64')
    expect(sidebar.get('.sidebar-tools #console-account-slot').exists()).toBe(true)
    await openSearch()
    await wrapper.get('[role=combobox]').trigger('keydown', { key: 'Escape' })
    expect(state.app.setMobileOpen).not.toHaveBeenCalled()
    await sidebar.trigger('keydown', { key: 'Escape' })
    expect(state.app.setMobileOpen).toHaveBeenCalledWith(false)
    await sidebar.get('.sidebar-tools button[aria-label="common.close"]').trigger('click')
    expect(state.app.setMobileOpen).toHaveBeenCalledTimes(2)
    expect(state.app.sidebarCollapsed).toBe(true)
    viewport.matches = true
    viewport.dispatchEvent(Object.assign(new Event('change'), { matches: true }))
    await nextTick()
    expect(sidebar.classes()).toContain('w-[72px]')
    expect(state.app.setMobileOpen).toHaveBeenCalledTimes(3)
  })
})

describe('sidebar brand', () => {
  it.each([true, false])('renders the version badge only for administrators (admin=%s)', admin => {
    state.auth.isAdmin = admin
    render()
    const brand = wrapper.get('.sidebar-brand')
    expect(brand.get('.sidebar-brand-title').text()).toBe(state.app.siteName)
    expect(brand.find('version-badge-stub').exists()).toBe(admin)
    if (admin) expect(brand.get('version-badge-stub').attributes('version')).toBe(state.app.siteVersion)
  })
})

describe('administrator navigation', () => {
  it('only mounts the admin counters in an expanded rail or open drawer, never alongside a user balance', async () => {
    const viewport = Object.assign(new EventTarget(), { media: '(min-width: 1024px)', matches: true })
    const matchMedia = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query =>
      query === viewport.media ? viewport as MediaQueryList : matchMedia(query))
    state.auth.user = { id: 1 }
    render()
    await nextTick()
    const metrics = () => wrapper.find('admin-sidebar-metrics-stub').exists()
    expect(metrics()).toBe(true)
    expect(wrapper.find('sidebar-balance-stub').exists()).toBe(false)
    state.app.sidebarCollapsed = true
    await nextTick()
    expect(metrics()).toBe(false)
    viewport.matches = false
    viewport.dispatchEvent(Object.assign(new Event('change'), { matches: false }))
    await nextTick()
    expect(metrics()).toBe(false)
    state.app.mobileOpen = true
    await nextTick()
    expect(metrics()).toBe(true)
    state.auth.isAdmin = false
    await nextTick()
    expect(metrics()).toBe(false)
    expect(wrapper.find('sidebar-balance-stub').exists()).toBe(true)
  })

  it('keeps team administration accessible when collaboration is off, with no extra billing link', async () => {
    state.auth.isSimpleMode = false
    state.admin.paymentEnabled = true
    render()
    expect(paths('adminCore')).toEqual(['/admin/dashboard', '/admin/users', '/admin/teams', '/admin/groups', '/admin/accounts', '/admin/usage', '/admin/tickets', '/admin/settings'])
    expect(wrapper.findAll('.console-section-title').map(el => el.text())).toEqual(['nav.sections.adminCore', 'nav.sections.adminModules'])
    expect(wrapper.findAll('button[aria-expanded].sidebar-link').map(el => el.text())).toEqual(
      ['adminResources', 'adminBusiness', 'adminSystem', 'adminPersonal'].map(name => 'nav.sections.' + name))
    expect(paths('adminModules')).toEqual([])
    await expand('adminBusiness')
    expect(wrapper.findAll('[data-module=adminBusiness] h3').map(el => el.text())).toEqual([
      'nav.moduleGroups.payments', 'nav.moduleGroups.marketing', 'nav.affiliateManagement',
    ])
    state.route.path = '/admin/connections'
    await nextTick()
    expect(modulePaths('adminResources')).toContain('/admin/ops')
    expect(wrapper.get('[data-module=adminResources] .sidebar-link-active').text()).toBe('nav.requestDiagnostics')
    expect(wrapper.get('[data-module=adminResources]').text()).toContain('nav.moduleGroups.diagnostics')
  })

  it('keeps image review and keys in simple mode when ops monitoring is off', async () => {
    state.admin.opsMonitoringEnabled = false
    state.teams.enabled = true
    render()
    expect(paths('adminCore')).toContain('/admin/teams')
    expect(paths()).not.toContain('/teams')
    expect(paths()).not.toContain('/admin/ops')
    await expand('adminResources')
    expect(modulePaths('adminResources')).toContain('/admin/image-tasks')
    expect(paths('adminCore')).toContain('/keys')
    expect(wrapper.find('[data-section=adminPersonal]').exists()).toBe(false)
    expect(wrapper.find('.console-balance').exists()).toBe(false)
    await openSearch()
    const list = wrapper.get('[role=listbox]').text()
    expect(list).toContain('nav.imageTaskReview')
    expect(list).toContain('nav.adminTeams')
    expect(list).not.toMatch(/nav\.(ops|paymentDashboard|users|myAccount)/)
  })

  it('keeps admin links out of regular user navigation and search even with risk control enabled', async () => {
    state.auth.isAdmin = false
    state.auth.isSimpleMode = false
    state.app.cachedPublicSettings.risk_control_enabled = true
    render()
    expect(paths().some(path => path.startsWith('/admin/'))).toBe(false)
    expect(paths()).not.toContain('/custom/help')
    await openSearch()
    expect(wrapper.get('[role=listbox]').text()).not.toMatch(/nav\.(ops|imageTaskReview|contentModeration|promptAudit)/)
  })
})

describe('security audit', () => {
  const audit = 'button[aria-label="nav.sections.adminSystem"]'

  it('hides the group and its search results with risk control disabled', async () => {
    state.auth.isSimpleMode = false
    render()
    await expand('adminSystem')
    expect(modulePaths('adminSystem')).not.toContain('/admin/risk-control')
    await openSearch()
    expect(wrapper.get('[role=listbox]').text()).not.toMatch(/nav\.(securityAudit|contentModeration|promptAudit)/)
  })

  it('finds the audit tools and audit log inside the closed security module', async () => {
    state.auth.isSimpleMode = false
    state.app.cachedPublicSettings.risk_control_enabled = true
    render()
    expect(wrapper.get(audit).attributes('aria-expanded')).toBe('false')
    await openSearch()
    await wrapper.get('[role=combobox]').setValue('nav.securityAudit')
    expect(wrapper.findAll('[role=option] .truncate').map(el => el.text())).toEqual(['nav.contentModeration', 'nav.promptAudit', 'nav.auditLogs'])
  })

  it.each(['/admin/dashboard', '/admin/prompt-audit'])('expands audit from the collapsed rail on %s', async path => {
    state.app.cachedPublicSettings.risk_control_enabled = true
    state.app.sidebarCollapsed = true
    state.route.path = path
    render()
    const group = wrapper.get(audit)
    const active = path === '/admin/prompt-audit'
    expect(group.classes('sidebar-link-active')).toBe(active)
    expect(group.attributes('aria-expanded')).toBe('false')
    await group.trigger('click')
    expect(group.attributes('aria-expanded')).toBe('true')
    expect(modulePaths('adminSystem')).toEqual(expect.arrayContaining(['/admin/risk-control', '/admin/prompt-audit']))
    if (active) expect(wrapper.get('.admin-children .sidebar-link-active').text()).toBe('nav.promptAudit')
  })
})

describe('personal navigation', () => {
  it.each([true, false])('keeps user section and billing order under flat headings (admin=%s)', async admin => {
    state.auth.isAdmin = admin
    state.auth.isSimpleMode = false
    render()
    if (admin) await expand('adminPersonal')
    const workspace = 'workspace'
    expect(wrapper.findAll(admin ? '[data-module=adminPersonal] h3' : '.console-section-title').slice(-4).map(el => el.text())).toEqual([
      `nav.sections.${workspace}`, 'nav.sections.tools', 'nav.sections.billing', 'nav.sections.personal',
    ])
    expect(wrapper.find(`[data-section=${workspace}] button`).exists()).toBe(false)
    expect(paths(workspace)).toEqual([...(admin ? [] : ['/dashboard']), '/keys', '/usage', '/settings/mcp', '/monitor'])
    expect(paths('tools')).toEqual(['/custom/studio'])
    expect(paths('billing')).toEqual(['/orders', '/invoices', '/redeem', '/purchase', '/subscriptions'])
    expect(paths('personal')).toEqual(['/affiliate', '/profile', '/tickets'])
    if (admin) {
      await expand('adminSystem')
      expect(modulePaths('adminSystem')).toContain('/custom/help')
    }
  })

  it('keeps admin tour targets visible and advances from the active keys link', async () => {
    state.auth.isSimpleMode = false
    state.route.path = '/keys'
    render()
    expect(wrapper.find('#sidebar-channel-manage').exists()).toBe(true)
    expect(wrapper.find('#sidebar-group-manage').exists()).toBe(true)
    const keys = wrapper.get('[data-tour="sidebar-my-keys"]')
    expect(keys.classes()).toContain('sidebar-link-active')
    await keys.trigger('click')
    expect(state.tour.isCurrentStep).toHaveBeenCalledWith('[data-tour="sidebar-my-keys"]')
    expect(state.tour.nextStep).toHaveBeenCalledOnce()
  })
})

describe('user navigation destinations', () => {
  it('keeps a deep-linked item clear of the account footer without scrolling the document', async () => {
    state.auth.isAdmin = false
    state.route.path = '/profile'
    render()
    const nav = wrapper.get('.sidebar-nav').element
    const active = wrapper.get('.sidebar-link-active').element
    Object.defineProperties(nav, { scrollHeight: { value: 600 }, clientHeight: { value: 400 } })
    nav.getBoundingClientRect = () => new DOMRect(0, 100, 200, 400)
    active.getBoundingClientRect = () => new DOMRect(0, 480, 200, 40)
    await flushPromises()
    expect(nav.scrollTop).toBe(40)
  })

  it('keeps batch image jobs out of the sidebar and search without hiding the two main destinations', async () => {
    state.auth.isAdmin = false
    state.auth.isSimpleMode = false
    render()
    expect(wrapper.findAll('.console-section-title').map(el => el.text())).toContain('nav.sections.workspace')
    expect(paths()).toEqual(expect.arrayContaining(['/usage', '/keys']))
    expect(wrapper.text()).not.toContain('nav.batchImage')
    await openSearch()
    await wrapper.get('[role=combobox]').setValue('batchImage')
    expect(wrapper.get('[role=status]').text()).toBe('nav.noMatches')
    expect(wrapper.get('.sidebar-nav').text()).toContain('nav.apiKeys')
  })
})

describe('invoices and tickets', () => {
  it('keeps one current order link in the sidebar and search throughout registration', async () => {
    state.auth.isSimpleMode = false
    state.admin.paymentEnabled = true
    state.route.path = '/admin/orders'
    render()
    const active = () => wrapper.findAll('.sidebar-link-active').map(item => item.text())
    const group = wrapper.get('.admin-children').element
    expect(active()).toEqual(['nav.orderManagement'])
    for (const path of ['/admin/orders/invoices', '/admin/orders/invoices/credit/']) {
      state.route.path = path
      await nextTick()
      expect(wrapper.get('.admin-children').element).toBe(group)
      expect(active()).toEqual(['nav.invoiceManagement'])
    }
    await openSearch()
    await wrapper.get('[role=combobox]').setValue('/admin/orders')
    expect(wrapper.findAll('[role=option] .current')).toHaveLength(1)
    await wrapper.get('[role=combobox]').setValue('登记充值')
    expect(wrapper.get('[role=option] .truncate').text()).toBe('nav.invoiceManagement')
    state.admin.paymentEnabled = false
    await nextTick()
    expect(wrapper.findAll('[role=option]')).toHaveLength(0)
  })

  it('keeps support independent of payment and restricts search to visible links', async () => {
    state.auth.isSimpleMode = false
    state.auth.isAdmin = false
    state.route.path = '/invoices/headers/7/edit'
    render()
    expect(wrapper.get('.sidebar-link-active').text()).toBe('nav.myInvoices')
    await openSearch()
    const results = () => wrapper.findAll('[role=option] .truncate').map(item => item.text())
    await wrapper.get('[role=combobox]').setValue('抬头')
    expect(results()).toEqual(['nav.myInvoices'])
    state.app.cachedPublicSettings.payment_enabled = false
    await nextTick()
    expect(paths()).not.toContain('/invoices')
    expect(paths()).not.toContain('/billing')
    expect(paths()).not.toContain('/admin/connections')
    expect(results()).toEqual([])
    await wrapper.get('[role=combobox]').setValue('客服')
    expect(results()).toEqual(['nav.myTickets'])
    state.route.path = '/tickets/new'
    await nextTick()
    expect(wrapper.get('.sidebar-link-active').text()).toBe('nav.myTickets')
    state.auth.isAdmin = true
    state.route.path = '/admin/tickets/7'
    await nextTick()
    expect(wrapper.get('[data-section=adminCore] .sidebar-link-active').text()).toBe('nav.ticketInbox')
    expect(results()).toEqual(['nav.ticketInbox', 'nav.myTickets'])
  })
})

describe('sidebar artwork', () => {
  it.each([true, false])('keeps the familiar personal icons and uses the same artwork in search (admin=%s)', async admin => {
    state.auth.isAdmin = admin
    state.auth.isSimpleMode = false
    state.app.cachedPublicSettings.model_plaza_enabled = true
    state.app.cachedPublicSettings.custom_menu_items = [
      ...customMenuItems,
      { id: 'canvas', label: 'Canvas', url: window.location.origin + '/canvas', visibility: 'user', icon_svg: ' ', sort_order: 1 },
    ]
    render()
    if (admin) await expand('adminPersonal')
    const link = (path: string) => wrapper.findAllComponents(RouterLinkStub).find(item => item.props('to') === path)!
    expect(link('/keys').get('icon-stub').attributes('name')).toBe('key')
    expect(link('/usage').get('icon-stub').attributes('name')).toBe('chart')
    expect(link('/model-plaza?embedded=1').get('path').attributes('d')).toMatch(/^M9\.568 3H5\.25/)
    expect(link('/monitor').get('path').attributes('d')).toMatch(/^M9\.348 14\.651/)
    const studio = link('/custom/studio').get('path').attributes('d')
    const canvas = link('/custom/canvas').get('path').attributes('d')
    expect(studio).toMatch(/^M12 4H6a2/)
    expect(link('/custom/studio').findAll('circle')).toHaveLength(1)
    expect(canvas).toMatch(/^M32 8L58 54/)
    expect(link('/custom/canvas').get('svg').attributes('viewBox')).toBe('0 0 64 64')
    state.app.sidebarCollapsed = true
    await nextTick()
    if (admin) {
      expect(moduleButton('adminPersonal').attributes('aria-expanded')).toBe('false')
      expect(wrapper.find('[data-module=adminPersonal]').exists()).toBe(false)
    } else {
      expect(link('/custom/studio').get('path').attributes('d')).toBe(studio)
    }
    await openSearch()
    await wrapper.get('[role=combobox]').setValue('Canvas')
    expect(wrapper.get('[role=listbox] svg path').attributes('d')).toBe(canvas)
  })

  it('keeps the circuit icon for intelligence in the rail and search unless the site supplies artwork', async () => {
    state.auth.isAdmin = false
    state.route.path = '/custom/intelligence'
    state.app.cachedPublicSettings.custom_menu_items = [
      { id: 'intelligence', label: '智商在线', url: window.location.origin + '/intelligence-tests', visibility: 'user', icon_svg: '', sort_order: 0 },
    ]
    render()
    const glyph = wrapper.get('.sidebar-link-active svg')
    expect(glyph.attributes('stroke')).toBe('currentColor')
    expect(glyph.attributes('stroke-width')).toBe('1.7')
    expect(glyph.findAll('circle')).toHaveLength(3)
    const outline = glyph.get('path').attributes('d')
    expect(outline).toMatch(/^M12 5a3 3 0 0 0-5\.7/)
    state.app.sidebarCollapsed = true
    await nextTick()
    expect(wrapper.get('.sidebar-link-active path').attributes('d')).toBe(outline)
    await openSearch()
    await wrapper.get('[role=combobox]').setValue('智商在线')
    expect(wrapper.get('[role=option] svg path').attributes('d')).toBe(outline)

    state.app.cachedPublicSettings.custom_menu_items[0].icon_svg = '<svg><circle r="8"/></svg>'
    await nextTick()
    expect(wrapper.get('.sidebar-link-active circle').attributes('r')).toBe('8')
    expect(wrapper.get('[role=option] circle').attributes('r')).toBe('8')
  })

  it('matches extension artwork by destination while unrelated links keep the generic fallback', async () => {
    state.auth.isSimpleMode = false
    state.app.cachedPublicSettings.custom_menu_items = [
      { ...customMenuItems[0], id: 'gifts', label: 'Gifts', url: 'https://example.org/me/main-entry' },
      { ...customMenuItems[0], id: 'shop', label: '兑换码购买', url: 'https://example.org/shop' },
      { ...customMenuItems[0], id: 'external', label: 'External', url: 'https://example.org/intelligence-tests' },
    ]
    state.admin.customMenuItems = [
      { ...customMenuItems[1], id: 'editor', label: 'Editor', url: window.location.origin + '/admin/home?lang=zh' },
      { ...customMenuItems[1], id: 'other', label: 'Other', url: 'https://example.org/admin/home' },
    ]
    render()
    await expand('adminSystem')
    await expand('adminPersonal')
    expect(wrapper.get('[aria-label="Gifts"] path').attributes('d')).toMatch(/^M4 5h16/)
    expect(wrapper.get('[aria-label="兑换码购买"] path').attributes('d')).toMatch(/^M3 9l1\.5-5/)
    expect(wrapper.get('[aria-label="Editor"] icon-stub').attributes('name')).toBe('home')
    for (const name of ['External', 'Other']) {
      expect(wrapper.get(`[aria-label="${name}"] icon-stub`).attributes('name')).toBe('link')
    }
  })

  it('reuses the established artwork on admin entries and nested links', async () => {
    state.auth.isSimpleMode = false
    state.admin.paymentEnabled = true
    state.app.cachedPublicSettings.model_plaza_enabled = true
    render()
    const link = (path: string) => wrapper.findAllComponents(RouterLinkStub).find(item => item.props('to') === path)!
    for (const button of wrapper.findAll('button[aria-expanded="false"].sidebar-link')) await button.trigger('click')
    const sameAs = (a: string, b: string) => expect(link(a).get('path').attributes('d')).toBe(link(b).get('path').attributes('d'))
    sameAs('/admin/users', '/affiliate')
    sameAs('/admin/channels/pricing', '/model-plaza?embedded=1')
    sameAs('/admin/channels/monitor', '/monitor')
    sameAs('/admin/affiliates/invites', '/affiliate')
    sameAs('/admin/affiliates/rebates', '/admin/orders')
    for (const path of ['/admin/orders/dashboard', '/admin/usage']) {
      expect(link(path).get('icon-stub').attributes('name')).toBe('chart')
    }
    for (const path of ['/admin/subscriptions', '/admin/orders/plans', '/admin/affiliates/transfers']) {
      expect(link(path).get('icon-stub').attributes('name')).toBe('creditCard')
    }
    expect(link('/admin/promo-codes').get('icon-stub').attributes('name')).toBe('gift')
  })

  it('gives the configured icon priority and keeps the link fallback for unrelated sites', () => {
    state.auth.isAdmin = false
    state.auth.isSimpleMode = false
    state.app.cachedPublicSettings.custom_menu_items = [
      { ...customMenuItems[0], icon_svg: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/></svg>' },
      { ...customMenuItems[0], id: 'other', label: 'Other', url: 'https://example.org/studio' },
    ]
    render()
    expect(wrapper.get('[aria-label="Studio"] .sidebar-svg-icon circle').attributes('r')).toBe('9')
    expect(wrapper.get('[aria-label="Other"] icon-stub').attributes('name')).toBe('link')
  })
})

describe('configured sidebar order', () => {
  it.each([true, false])('applies the user order to personal links and live search results (admin=%s)', async admin => {
    state.auth.isAdmin = admin
    state.auth.isSimpleMode = false
    const settings = state.app.cachedPublicSettings
    settings.user_sidebar_order = {
      sections: ['personal', 'workspace', 'tools'],
      items: {
        personal: ['/dashboard', '/custom/studio', '/custom/help', '/orders', '/admin/ops'],
        tools: ['/model-plaza', '/usage'],
      },
    }
    render()
    if (admin) await expand('adminPersonal')
    const workspace = 'workspace'
    expect(wrapper.findAll(admin ? '[data-module=adminPersonal] h3' : '[data-section]').slice(-4).map(el => admin ? el.text().split('.').at(-1) : el.attributes('data-section')))
      .toEqual(['personal', workspace, 'tools', 'billing'])
    expect(paths('personal')).toEqual([...(admin ? [] : ['/dashboard']), '/custom/studio', '/orders', '/affiliate', '/profile', '/tickets'])
    expect(paths('tools')).toEqual(['/usage'])
    expect(paths('billing')).toEqual(['/invoices', '/redeem', '/purchase', '/subscriptions'])
    expect(paths(workspace)).toEqual(['/keys', '/settings/mcp', '/monitor'])
    await openSearch()
    await wrapper.get('[role=combobox]').setValue('/model-plaza')
    expect(wrapper.findAll('[role=option]')).toHaveLength(0)
    settings.model_plaza_enabled = true
    await nextTick()
    expect(paths('tools')).toEqual(['/model-plaza?embedded=1', '/usage'])
    expect(wrapper.get('[role=option]').text()).toContain('nav.modelPlaza')
    settings.user_sidebar_order = { items: { tools: ['/usage', '/model-plaza'] } }
    await nextTick()
    expect(paths('tools')).toEqual(['/usage', '/model-plaza?embedded=1', '/custom/studio'])
  })

  it('reorders closed parent results, preserves active children and never reintroduces hidden links', async () => {
    state.auth.isSimpleMode = false
    state.route.path = '/admin/orders/plans'
    state.admin.paymentEnabled = true
    state.app.cachedPublicSettings.channel_monitor_enabled = false
    state.admin.adminSidebarOrder = {
      sections: ['adminMore', 'adminSystem'],
      items: { adminMore: ['/custom/help', '/admin/orders', '/admin/security-audit', '/keys', '/custom/studio'] },
      children: {
        '/admin/orders': ['/admin/orders/plans', '/admin/orders', '/admin/channels/pricing'],
        '/admin/channels': ['/admin/channels/monitor', '/admin/orders'],
      },
    }
    render()
    expect(modulePaths('adminSystem').slice(0, 5)).toEqual(['/custom/help', '/admin/orders/plans', '/admin/orders', '/admin/orders/dashboard', '/admin/orders/invoices'])
    expect(wrapper.get('[data-module=adminSystem] .sidebar-link-active').text()).toBe('nav.paymentPlans')
    await moduleButton('adminSystem').trigger('click')
    expect(wrapper.find('[data-module=adminSystem]').exists()).toBe(false)
    await openSearch()
    const results = () => wrapper.findAll('[role=option] .truncate').map(el => el.text())
    expect(results().slice(results().indexOf('Help'), results().indexOf('Help') + 4))
      .toEqual(['Help', 'nav.paymentPlans', 'nav.orderManagement', 'nav.paymentDashboard'])
    expect(results()).not.toContain('nav.channelMonitor')
    expect(results()).not.toContain('nav.promptAudit')
    state.admin.adminSidebarOrder = { children: { '/admin/orders': ['/admin/orders'] } }
    await wrapper.get('[role=combobox]').setValue('nav.orderManagement')
    expect(results()).toEqual(['nav.orderManagement', 'nav.paymentDashboard', 'nav.invoiceManagement', 'nav.paymentPlans'])
    state.admin.paymentEnabled = false
    await nextTick()
    expect(results()).toEqual([])
  })

  it('only orders permitted simple-mode keys in the admin area and hides empty sections', async () => {
    state.admin.adminSidebarOrder = { items: {
      adminSystem: ['/settings/mcp', '/keys', '/admin/users', '/custom/studio'], adminCore: ['/admin/announcements', '/admin/tickets'],
    } }
    state.app.cachedPublicSettings.user_sidebar_order = { items: { personal: ['/keys', '/settings/mcp'] } }
    render()
    await expand('adminSystem')
    expect(modulePaths('adminSystem').slice(0, 2)).toEqual(['/settings/mcp', '/keys'])
    expect(paths('adminCore')[0]).toBe('/admin/announcements')
    expect(wrapper.find('[data-section=personal]').exists()).toBe(false)
    expect(wrapper.find('button[aria-label="nav.sections.adminBusiness"]').exists()).toBe(false)
    expect(paths().filter(path => path === '/keys')).toHaveLength(1)
  })

  it('keeps the editor inventory in sync with all sidebar links, including simple-mode exceptions', async () => {
    state.teams.enabled = true
    state.admin.paymentEnabled = true
    state.auth.isSimpleMode = false
    Object.assign(state.app.cachedPublicSettings, { model_plaza_enabled: true, risk_control_enabled: true, plugin_management_enabled: true })
    render()
    const editor = (role: 'admin' | 'user') => sidebarDraft(role, customMenuItems, window.location.origin)
      .flatMap(group => group.items).filter(item => !item.simpleOnly)
    const admin = editor('admin')
    for (const key of ['adminResources', 'adminBusiness', 'adminSystem']) await expand(key)
    const management = [...paths('adminCore'), ...paths('adminModules')]
    expect(management.sort()).toEqual(admin.flatMap(item => item.children?.map(child => child.path) ?? [item.path]).sort())
    state.auth.isAdmin = false
    await nextTick()
    expect(paths().map(path => path.split('?')[0]).sort()).toEqual(editor('user').map(item => item.path).sort())
  })
})
