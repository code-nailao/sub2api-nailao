import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter, isNavigationFailure, NavigationFailureType } from 'vue-router'
import { i18n } from '@/i18n'
import { ensureRouteLocale as loadRouteLocale, routeScopes } from '@/i18n/scopes'
import type { PublicSettings } from '@/types'
import { applyDocumentTitle } from '../documentTitle'
import { installNavigationGuards } from '../guards'
import { routes } from '../records'
import { takeInvitation } from '@/features/sources/teams/invite'

const auth = {
  checkAuth: vi.fn(),
  isAuthenticated: true,
  isAdmin: false,
  isSimpleMode: false,
  hasPendingAuthSession: false,
}
const app = {
  siteName: 'Site',
  backendModeEnabled: false,
  publicSettingsLoaded: true,
  cachedPublicSettings: {} as Partial<PublicSettings>,
  fetchPublicSettings: vi.fn(),
}
const compliance = {
  initialized: true,
  fetchStatus: vi.fn(),
  requireAcknowledgement: vi.fn(),
}
const ensureRouteLocale = vi.fn(loadRouteLocale)
const { triggerPrefetch, useRoutePrefetch, loading } = vi.hoisted(() => {
  const triggerPrefetch = vi.fn()
  return {
    triggerPrefetch,
    useRoutePrefetch: vi.fn(() => ({ triggerPrefetch })),
    loading: { startNavigation: vi.fn(), endNavigation: vi.fn() },
  }
})

vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/adminCompliance', () => ({ useAdminComplianceStore: () => compliance }))
vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({ customMenuItems: [{ id: 'extra', label: 'Admin menu' }] }),
}))
vi.mock('@/composables/useNavigationLoading', () => ({ useNavigationLoadingState: () => loading }))
vi.mock('@/composables/useRoutePrefetch', () => ({ useRoutePrefetch }))

function deferred() {
  let resolve!: () => void
  const promise = new Promise<void>((done) => { resolve = done })
  return { promise, resolve }
}

function delayNextLocale() {
  const delay = deferred()
  ensureRouteLocale.mockImplementationOnce(async (path) => {
    await Promise.all([loadRouteLocale(path), delay.promise])
  })
  return delay
}

function createTestRouter() {
  const router = createRouter({ history: createMemoryHistory(), routes })
  // 复用实际记录与重定向，只替换页面下载，避免执行页面自身的 API 请求。
  const loadView = vi.fn(async (_path: string) => ({}))
  for (const record of router.getRoutes()) {
    if (record.components) record.components.default = () => loadView(record.path)
  }
  installNavigationGuards(router, ensureRouteLocale)
  return { router, loadView }
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.isAuthenticated = true
  auth.isAdmin = false
  app.publicSettingsLoaded = true
  app.cachedPublicSettings = {}
  compliance.initialized = true
  i18n.global.locale.value = 'en'
  ensureRouteLocale.mockImplementation(loadRouteLocale)
  document.title = 'Previous'
})

afterEach(() => {
  vi.restoreAllMocks()
  sessionStorage.removeItem('chunk_reload_attempted')
})

describe('控制台业务导航', () => {
  it('邀请链接只保留内存中的一次性预览，不把邀请码带入登录跳转', async () => {
    const { router } = createTestRouter()
    auth.isAuthenticated = false
    const code = crypto.randomUUID()
    await router.push('/teams#invite=' + code)
    expect(router.currentRoute.value.path).toBe('/login')
    expect(router.currentRoute.value.query.redirect).toBe('/teams')
    expect(router.currentRoute.value.fullPath).not.toContain(code)
    expect(takeInvitation()).toBe(code)
    expect(takeInvitation()).toBe('')
  })

  it('简易模式只为站管保留管理路由', async () => {
    const { router } = createTestRouter()
    auth.isSimpleMode = true
    try {
      await router.push('/teams/7')
      expect(router.currentRoute.value.path).toBe('/dashboard')
      await router.push('/admin/teams/7')
      expect(router.currentRoute.value.path).toBe('/dashboard')
      auth.isAdmin = true
      await router.push('/admin/teams/7')
      expect(router.currentRoute.value.path).toBe('/admin/teams/7')
      await router.push('/teams')
      expect(router.currentRoute.value.path).toBe('/admin/dashboard')
    } finally {
      auth.isSimpleMode = false
    }
  })

  it.each([
    ['/billing', 'BalanceHistory'],
    ['/teams', 'Teams'],
    ['/teams/7', 'Teams'],
    ['/admin/teams', 'AdminTeams'],
    ['/admin/teams/7', 'AdminTeams'],
    ['/admin/connections', 'AdminConnections'],
    ['/tickets', 'Tickets'],
    ['/tickets/new', 'NewTicket'],
    ['/tickets/7', 'TicketDetail'],
    ['/admin/tickets', 'AdminTickets'],
    ['/admin/tickets/7', 'AdminTicketDetail'],
    ['/invoices', 'Invoices'],
    ['/invoices/records', 'InvoiceRecords'],
    ['/invoices/headers', 'InvoiceHeaders'],
    ['/invoices/headers/new', 'NewInvoiceHeader'],
    ['/invoices/headers/7/edit', 'EditInvoiceHeader'],
    ['/admin/orders/invoices', 'AdminInvoices'],
    ['/admin/orders/invoices/credit', 'AdminCreditRegistration'],
  ])('%s 沿用控制台、角色和支付守卫', async (path, name) => {
    const { router, loadView } = createTestRouter()
    const admin = path.startsWith('/admin/')
    const invoice = path.includes('/invoices')
    const target = router.resolve(path)
    expect(target.name).toBe(name)
    expect(target.meta.requiresAuth).toBe(true)
    expect(target.meta.requiresAdmin).toBe(admin)
    expect(!!target.meta.requiresPayment).toBe(invoice)
    expect(routeScopes(path + '/?tab=active')).toContain('console')
    expect(routeScopes(path).includes('admin/shared')).toBe(admin)
    auth.isAuthenticated = false
    await router.push(path)
    expect(router.currentRoute.value.path).toBe('/login')
    expect(router.currentRoute.value.query.redirect).toBe(path)
    auth.isAuthenticated = true
    if (admin) {
      await router.push(path)
      expect(router.currentRoute.value.path).toBe('/dashboard')
      expect(loadView).not.toHaveBeenCalledWith(target.matched[0].path)
      auth.isAdmin = true
    }
    app.cachedPublicSettings = { payment_enabled: false }
    await router.push(path)
    if (invoice) {
      expect(router.currentRoute.value.path).toBe(admin ? '/admin/dashboard' : '/dashboard')
      expect(loadView).not.toHaveBeenCalledWith(target.matched[0].path)
      app.cachedPublicSettings.payment_enabled = true
      await router.push(path)
    }
    expect(router.currentRoute.value.name).toBe(name)
    expect(document.title).not.toContain('nav.')
  })
})

describe('路由导航与页面语言', () => {
  it('首屏并行加载语言和组件，资源就绪后再确认导航、更新标题和预取', async () => {
    const { router, loadView } = createTestRouter()
    const locale = delayNextLocale()
    app.cachedPublicSettings = { subscription_enabled: false }
    const navigation = router.push('/purchase?tab=balance#form')
    await flushPromises()

    expect(ensureRouteLocale.mock.calls).toEqual([['/purchase']])
    expect(loadView).toHaveBeenCalledWith('/purchase')
    expect(ensureRouteLocale.mock.invocationCallOrder[0]).toBeLessThan(loadView.mock.invocationCallOrder[0])
    expect(router.currentRoute.value.matched).toHaveLength(0)
    expect(document.title).toBe('Previous')
    expect(useRoutePrefetch).not.toHaveBeenCalled()
    expect(loading.endNavigation).not.toHaveBeenCalled()

    locale.resolve()
    await navigation
    expect(router.currentRoute.value.fullPath).toBe('/purchase?tab=balance#form')
    expect(document.title).toBe('Recharge - Site')
    expect(useRoutePrefetch).toHaveBeenCalledWith(router)
    expect(triggerPrefetch).toHaveBeenCalledWith(router.currentRoute.value)
    expect(loading.endNavigation).toHaveBeenCalledOnce()

    await router.push('/keys')
    expect(useRoutePrefetch).toHaveBeenCalledOnce()
    expect(triggerPrefetch).toHaveBeenCalledTimes(2)
    expect(auth.checkAuth).toHaveBeenCalledOnce()
  })

  it('管理入口重定向后，在确认导航前就能读取目标页的中文标题和描述', async () => {
    const { router } = createTestRouter()
    auth.isAdmin = true
    i18n.global.locale.value = 'zh'
    router.beforeResolve((to) => {
      expect(to.path).toBe('/admin/channels/pricing')
      expect(i18n.global.te(to.meta.titleKey!)).toBe(true)
      expect(i18n.global.te(to.meta.descriptionKey!)).toBe(true)
    })

    await router.push('/admin/channels')
    expect(ensureRouteLocale.mock.calls).toEqual([['/admin/channels/pricing']])
    expect(document.title).toBe(`${i18n.global.t('admin.channels.title')} - Site`)
  })

  it('旧渠道入口转到需登录的广场，只加载登录页并保留嵌入参数', async () => {
    const { router, loadView } = createTestRouter()
    auth.isAuthenticated = false
    app.cachedPublicSettings = { model_plaza_require_auth: true }
    await router.push('/available-channels')

    expect(router.currentRoute.value.path).toBe('/login')
    expect(router.currentRoute.value.query.redirect).toBe('/model-plaza?embedded=1')
    expect(ensureRouteLocale.mock.calls).toEqual([['/login']])
    expect(loadView.mock.calls).toEqual([['/login']])
    expect(auth.checkAuth).toHaveBeenCalledOnce()
  })

  it('普通用户访问旧管理入口，只加载有权限的仪表盘', async () => {
    const { router, loadView } = createTestRouter()
    await router.push('/custom/sources-upstream-balance')

    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(ensureRouteLocale.mock.calls).toEqual([['/dashboard']])
    expect(loadView.mock.calls).toEqual([['/dashboard']])
    expect(compliance.fetchStatus).not.toHaveBeenCalled()
  })

  it('权限重定向回当前页面时也能结束加载', async () => {
    const { router } = createTestRouter()
    await router.push('/dashboard')
    const result = await router.push('/admin/users')

    expect(isNavigationFailure(result, NavigationFailureType.duplicated)).toBe(true)
    expect(loading.endNavigation).toHaveBeenCalledTimes(2)
    expect(ensureRouteLocale.mock.calls).toEqual([['/dashboard']])
  })

  it('管理员保留合规确认，风控关闭时仅加载设置页', async () => {
    const { router } = createTestRouter()
    auth.isAdmin = true
    compliance.initialized = false
    const metadata = { version: 'sample' }
    compliance.fetchStatus.mockRejectedValueOnce({ status: 423, code: 'ADMIN_COMPLIANCE_ACK_REQUIRED', metadata })
    compliance.requireAcknowledgement.mockImplementationOnce(() => { compliance.initialized = true })
    app.cachedPublicSettings = { risk_control_enabled: false }
    await router.push('/admin/prompt-audit')

    expect(compliance.requireAcknowledgement).toHaveBeenCalledWith(metadata)
    expect(compliance.fetchStatus).toHaveBeenCalledOnce()
    expect(router.currentRoute.value.path).toBe('/admin/settings')
    expect(ensureRouteLocale.mock.calls).toEqual([['/admin/settings']])
  })

  it('前一次导航的语言晚到时不会覆盖当前标题或触发旧页预取', async () => {
    const { router } = createTestRouter()
    const first = deferred()
    ensureRouteLocale.mockReturnValueOnce(first.promise)
    const previous = router.push('/usage')
    await flushPromises()

    await router.push('/dashboard')
    first.resolve()
    expect(isNavigationFailure(await previous, NavigationFailureType.cancelled)).toBe(true)
    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(document.title).toBe('Dashboard - Site')
    expect(triggerPrefetch).toHaveBeenCalledOnce()
    expect(triggerPrefetch).toHaveBeenCalledWith(router.currentRoute.value)
  })

  it('检查功能开关时切去其他页面，迟到的禁用结果不重定向新页面', async () => {
    const { router } = createTestRouter()
    const settings = deferred()
    app.publicSettingsLoaded = false
    app.fetchPublicSettings.mockImplementationOnce(async () => {
      await settings.promise
      app.cachedPublicSettings = { payment_enabled: false }
      app.publicSettingsLoaded = true
    })
    const previous = router.push('/purchase')
    await flushPromises()
    expect(app.fetchPublicSettings).toHaveBeenCalledOnce()

    await router.push('/keys')
    settings.resolve()
    expect(isNavigationFailure(await previous, NavigationFailureType.cancelled)).toBe(true)
    expect(router.currentRoute.value.path).toBe('/keys')
    expect(ensureRouteLocale.mock.calls).toEqual([['/keys']])
  })

  it('旧导航的语言加载失败不触发新页面的错误恢复，也不结束新导航的加载状态', async () => {
    const { router } = createTestRouter()
    const report = vi.spyOn(console, 'error').mockImplementation(() => {})
    const first = deferred()
    ensureRouteLocale.mockReturnValueOnce(first.promise.then(() => { throw new Error('Stale route') }))
    const second = delayNextLocale()
    const previous = router.push('/usage')
    await flushPromises()
    const current = router.push('/keys')
    await flushPromises()
    first.resolve()
    expect(isNavigationFailure(await previous, NavigationFailureType.cancelled)).toBe(true)
    expect(loading.endNavigation).not.toHaveBeenCalled()
    expect(report).not.toHaveBeenCalled()
    second.resolve()
    await current
    expect(router.currentRoute.value.path).toBe('/keys')
    expect(loading.endNavigation).toHaveBeenCalledOnce()
  })

  it('语言分包早于组件失败时交给路由错误处理，短时间内不重复刷新', async () => {
    const { router, loadView } = createTestRouter()
    const report = vi.spyOn(console, 'error').mockImplementation(() => {})
    sessionStorage.setItem('chunk_reload_attempted', String(Date.now()))
    const failure = new Error('Loading chunk failed')
    ensureRouteLocale.mockRejectedValueOnce(failure)
    const view = deferred()
    loadView.mockImplementationOnce(async () => {
      await view.promise
      return {}
    })
    const navigation = router.push('/keys')
    await flushPromises()
    view.resolve()

    await expect(navigation).rejects.toBe(failure)
    expect(report).toHaveBeenCalledWith(expect.stringContaining('Chunk load error persists'))
    expect(loading.endNavigation).toHaveBeenCalledOnce()
    expect(router.currentRoute.value.matched).toHaveLength(0)
    expect(triggerPrefetch).not.toHaveBeenCalled()
    expect(document.title).toBe('Previous')
  })

  it('重新应用首屏标题时只使用当前身份可见的自定义菜单', async () => {
    const { router } = createTestRouter()
    await router.push('/custom/extra')
    expect(document.title).toBe('Custom Page - Site')

    auth.isAdmin = true
    applyDocumentTitle(router.currentRoute.value)
    expect(document.title).toBe('Admin menu - Site')
  })
})
