import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import AppSidebar from '../AppSidebar.vue'

const state = vi.hoisted(() => ({
  route: { path: '/admin/dashboard' },
  tour: false,
  app: {
    sidebarCollapsed: false, mobileOpen: false, sidebarScrollTop: 0,
    siteName: 'Sources', siteLogo: '', siteVersion: '1.2.3', publicSettingsLoaded: true,
    backendModeEnabled: false, cachedPublicSettings: { custom_menu_items: [] },
    toggleSidebar: vi.fn(), setMobileOpen: vi.fn(),
  },
  auth: { isAdmin: true, isSimpleMode: true },
  admin: { opsMonitoringEnabled: true, paymentEnabled: false, customMenuItems: [], fetch: vi.fn() },
}))

vi.mock('@/stores', () => ({
  useAppStore: () => state.app,
  useAuthStore: () => state.auth,
  useAdminSettingsStore: () => state.admin,
  useOnboardingStore: () => ({ isCurrentStep: () => false, nextStep: vi.fn(), getDriverInstance: () => state.tour ? {} : null }),
}))
vi.mock('vue-router', () => ({ useRoute: () => state.route, useRouter: () => ({ push: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
vi.mock('@/utils/featureFlags', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/utils/featureFlags')>(),
  makeSidebarFlag: () => () => false,
}))

let wrapper: ReturnType<typeof mount>
function render() {
  wrapper = mount(AppSidebar, {
    global: {
      stubs: { RouterLink: RouterLinkStub, VersionBadge: true, Icon: true },
    },
  })
  return wrapper
}
function operationButton() {
  return wrapper.findAll('button').find((button) => button.text() === 'nav.operations')
}
function imageLinks() {
  return wrapper.findAllComponents(RouterLinkStub).filter((link) => link.props('to') === '/admin/image-tasks')
}

beforeEach(() => {
  state.app.sidebarScrollTop = 0
  state.tour = false
  state.app.sidebarCollapsed = false
  state.admin.paymentEnabled = false
  state.route.path = '/admin/dashboard'
  state.auth.isAdmin = true
  state.auth.isSimpleMode = true
  state.admin.opsMonitoringEnabled = true
})
afterEach(() => { wrapper?.unmount(); vi.clearAllMocks() })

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

describe('image exceptions in operations navigation', () => {
  it('keeps image handling inside the operations group rather than a separate top-level link', async () => {
    render()
    expect(imageLinks()).toHaveLength(0)
    await operationButton()!.trigger('click')
    expect(imageLinks()).toHaveLength(1)
    expect(imageLinks()[0].text()).toBe('nav.imageTaskReview')
    expect(wrapper.findAllComponents(RouterLinkStub).some((link) => link.props('to') === '/admin/ops')).toBe(true)
    await operationButton()!.trigger('click')
    expect(imageLinks()).toHaveLength(0)
  })

  it('retains access to image exceptions when ops monitoring is disabled', async () => {
    state.admin.opsMonitoringEnabled = false
    render()
    await operationButton()!.trigger('click')
    expect(imageLinks()).toHaveLength(1)
    expect(wrapper.findAllComponents(RouterLinkStub).some((link) => link.props('to') === '/admin/ops')).toBe(false)
  })

  it('opens the group for an existing image-task deep link', () => {
    state.route.path = '/admin/image-tasks'
    render()
    expect(imageLinks()).toHaveLength(1)
    expect(imageLinks()[0].classes()).toContain('sidebar-link-active')
  })

  it('does not expose the operations group or image handling to a regular user', () => {
    state.auth.isAdmin = false
    render()
    expect(operationButton()).toBeUndefined()
    expect(imageLinks()).toHaveLength(0)
  })
})


describe('administrator workspace', () => {
  it('indexes only accessible leaf destinations, including children of closed groups', async () => {
    state.admin.opsMonitoringEnabled = false
    render()
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    dialog.showModal = () => { dialog.open = true }
    await wrapper.get('.console-search').trigger('click')
    const list = wrapper.get('[role=listbox]').text()
    expect(list).toContain('nav.imageTaskReview')
    expect(list).not.toContain('nav.ops')
    expect(list).not.toContain('nav.paymentDashboard')
    expect(list).not.toContain('nav.users')
    expect(list).not.toContain('nav.myAccount')
    expect(wrapper.find('.console-balance').exists()).toBe(false)
  })

  it('keeps personal links folded until needed and expands the matching parent on deep links', () => {
    state.auth.isSimpleMode = false
    state.route.path = '/keys'
    render()
    expect(wrapper.get('[data-section=adminPersonal] button').attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('[data-tour=sidebar-my-keys]').classes()).toContain('sidebar-link-active')
    expect(wrapper.find('#sidebar-channel-manage').exists()).toBe(true)
    expect(wrapper.find('#sidebar-group-manage').exists()).toBe(true)
  })

  it('makes the key-management tour target visible on an admin page', () => {
    state.auth.isSimpleMode = false
    state.tour = true
    render()
    expect(wrapper.find('[data-tour=sidebar-my-keys]').exists()).toBe(true)
  })

  it('lets a collapsed parent open the rail and marks its active child route', async () => {
    state.app.sidebarCollapsed = true
    state.route.path = '/admin/image-tasks'
    render()
    const group = operationButton()!
    expect(group.classes()).toContain('sidebar-link-active')
    await group.trigger('click')
    expect(state.app.toggleSidebar).toHaveBeenCalledOnce()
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
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toContain('/usage')
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toContain('/keys')
    expect(wrapper.text()).not.toContain('nav.batchImage')
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    dialog.showModal = () => { dialog.open = true }
    await wrapper.get('.console-search').trigger('click')
    await wrapper.get('[role=combobox]').setValue('batchImage')
    expect(wrapper.get('[role=status]').text()).toBe('nav.noMatches')
    expect(wrapper.get('.sidebar-nav').text()).toContain('nav.apiKeys')
  })
})
