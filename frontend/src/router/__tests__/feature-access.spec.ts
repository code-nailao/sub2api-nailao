import { routes } from '@/router/records'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

type NavigationGuard = (
  to: Record<string, any>,
  from: Record<string, any>,
  next: ReturnType<typeof vi.fn>
) => Promise<void>

const routerHarness = vi.hoisted(() => ({
  guard: null as NavigationGuard | null,
  ensureRouteLocale: vi.fn(async (_path: string) => {}),
}))

const authStore = vi.hoisted(() => ({
  checkAuth: vi.fn(),
  isAuthenticated: true,
  isAdmin: false,
  isSimpleMode: false,
  hasPendingAuthSession: false,
}))

const appStore = vi.hoisted(() => ({
  siteName: 'Sub2API',
  backendModeEnabled: false,
  publicSettingsLoaded: false,
  cachedPublicSettings: null as null | {
    invoice_mode?: string
    ticket_mode?: string
    payment_enabled?: boolean
    risk_control_enabled?: boolean
    subscription_enabled?: boolean
    custom_menu_items?: []
  },
  fetchPublicSettings: vi.fn(),
}))

vi.mock('vue-router', () => ({
  createWebHistory: vi.fn(() => ({})),
  createRouter: vi.fn(() => ({
    beforeEach: vi.fn((guard: NavigationGuard) => {
      routerHarness.guard = guard
    }),
    beforeResolve: vi.fn(),
    afterEach: vi.fn(),
    onError: vi.fn(),
  })),
}))

vi.mock('@/i18n/scopes', () => ({
  ensureRouteLocale: routerHarness.ensureRouteLocale,
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authStore,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => appStore,
}))

vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({ customMenuItems: [] }),
}))

vi.mock('@/stores/adminCompliance', () => ({
  useAdminComplianceStore: () => ({
    initialized: true,
    fetchStatus: vi.fn(),
    requireAcknowledgement: vi.fn(),
  }),
}))

vi.mock('@/composables/useNavigationLoading', () => ({
  useNavigationLoadingState: () => ({
    startNavigation: vi.fn(),
    endNavigation: vi.fn(),
    isLoading: { value: false },
  }),
}))

vi.mock('@/composables/useRoutePrefetch', () => ({
  useRoutePrefetch: () => ({
    triggerPrefetch: vi.fn(),
    cancelPendingPrefetch: vi.fn(),
    resetPrefetchState: vi.fn(),
  }),
}))

function createDeferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise
  })
  return { promise, resolve }
}

function runGuard(meta: Record<string, unknown>, path: string) {
  if (!routerHarness.guard) {
    throw new Error('router guard was not registered')
  }

  const next = vi.fn()
  const navigation = routerHarness.guard(
    {
      path,
      fullPath: path,
      name: 'FeatureRoute',
      params: {},
      meta: { requiresAuth: true, ...meta },
    },
    {},
    next
  )
  return { navigation, next }
}

beforeAll(async () => {
  await import('@/router')
})

describe('feature route guard', () => {
  beforeEach(() => {
    routerHarness.ensureRouteLocale.mockClear()
    authStore.isAuthenticated = true
    authStore.isAdmin = false
    authStore.isSimpleMode = false
    appStore.publicSettingsLoaded = false
    appStore.cachedPublicSettings = null
    appStore.fetchPublicSettings.mockReset()
  })

  it('waits for the first public-settings request before deciding payment access', async () => {
    const deferred = createDeferred<{ payment_enabled: boolean }>()
    appStore.fetchPublicSettings.mockImplementation(async () => {
      const settings = await deferred.promise
      appStore.cachedPublicSettings = settings
      appStore.publicSettingsLoaded = true
      return settings
    })

    const { navigation, next } = runGuard({ requiresPayment: true }, '/purchase')

    await vi.waitFor(() => expect(appStore.fetchPublicSettings).toHaveBeenCalledTimes(1))
    expect(next).not.toHaveBeenCalled()
    expect(routerHarness.ensureRouteLocale).not.toHaveBeenCalled()

    deferred.resolve({ payment_enabled: true })
    await navigation
    expect(routerHarness.ensureRouteLocale).toHaveBeenCalledWith('/purchase')
    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith()
  })

  it.each([
    ['payment', { requiresPayment: true }, '/purchase'],
    ['risk control', { requiresRiskControl: true }, '/admin/risk-control'],
    ['subscription', { requiresSubscription: true }, '/subscriptions'],
  ])('does not treat a failed %s settings load as explicitly disabled', async (_name, meta, path) => {
    authStore.isAdmin = meta.requiresRiskControl === true
    appStore.fetchPublicSettings.mockResolvedValue(null)

    const { navigation, next } = runGuard(meta, path)
    await navigation

    expect(appStore.publicSettingsLoaded).toBe(false)
    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith()
  })

  it.each([
    ['payment', { requiresPayment: true }, { payment_enabled: false }, '/dashboard'],
    [
      'risk control',
      { requiresRiskControl: true },
      { risk_control_enabled: false },
      '/admin/settings',
    ],
    ['subscription', { requiresSubscription: true }, { subscription_enabled: false }, '/dashboard'],
  ])('redirects when loaded settings explicitly disable %s', async (_name, meta, settings, target) => {
    authStore.isAdmin = meta.requiresRiskControl === true
    appStore.cachedPublicSettings = settings
    appStore.publicSettingsLoaded = true

    const { navigation, next } = runGuard(meta, '/feature')
    await navigation

    expect(appStore.fetchPublicSettings).not.toHaveBeenCalled()
    expect(routerHarness.ensureRouteLocale).not.toHaveBeenCalled()
    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith(target)
  })
})

describe('subscription route guard (opt-out flag)', () => {
  beforeEach(() => {
    authStore.isAdmin = false
    authStore.isSimpleMode = false
    appStore.publicSettingsLoaded = true
    appStore.fetchPublicSettings.mockReset()
  })

  it.each([
    ['missing key', {}],
    ['explicit true', { subscription_enabled: true }],
  ])('lets /subscriptions through when the flag is %s', async (_name, settings) => {
    appStore.cachedPublicSettings = settings

    const { navigation, next } = runGuard({ requiresSubscription: true }, '/subscriptions')
    await navigation

    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith()
  })

  it('sends admins to the admin dashboard when subscriptions are disabled', async () => {
    authStore.isAdmin = true
    appStore.cachedPublicSettings = { subscription_enabled: false }

    const { navigation, next } = runGuard({ requiresSubscription: true }, '/subscriptions')
    await navigation

    expect(next).toHaveBeenCalledWith('/admin/dashboard')
  })
})

describe('support route settings', () => {
  async function navigate(path: string, ticket: string | undefined, invoice: string | undefined, admin = false) {
    const route = routes.find(record => record.path === path)
    if (!route?.meta) throw new Error('Missing route ' + path)
    authStore.isAuthenticated = true
    authStore.isAdmin = admin
    authStore.isSimpleMode = false
    appStore.publicSettingsLoaded = true
    appStore.cachedPublicSettings = { payment_enabled: true, ticket_mode: ticket, invoice_mode: invoice }
    const { navigation, next } = runGuard(route.meta, path)
    await navigation
    return next.mock.calls[0]?.[0]
  }

  it('honours independent switches even for personal links opened by administrators', async () => {
    for (const path of ['/tickets', '/tickets/new', '/tickets/:id']) {
      expect(await navigate(path, 'disabled', 'enabled')).toBe('/dashboard')
      expect(await navigate(path, 'enabled', 'disabled')).toBeUndefined()
    }
    for (const path of ['/invoices', '/invoices/records', '/invoices/headers', '/invoices/headers/new', '/invoices/headers/:id/edit']) {
      expect(await navigate(path, 'enabled', 'disabled')).toBe('/dashboard')
      expect(await navigate(path, 'disabled', 'enabled')).toBeUndefined()
    }
    expect(await navigate('/invoices', 'enabled', 'disabled', true)).toBe('/admin/dashboard')
    expect(await navigate('/admin/tickets', 'disabled', 'disabled', true)).toBeUndefined()
    expect(await navigate('/admin/orders/invoices', 'disabled', 'disabled', true)).toBeUndefined()
    expect(await navigate('/orders', 'disabled', 'disabled')).toBeUndefined()
  })

  it('preserves old configurations and sends paused intake to existing records', async () => {
    expect(await navigate('/tickets/new', undefined, undefined)).toBeUndefined()
    expect(await navigate('/invoices', undefined, undefined)).toBeUndefined()
    expect(await navigate('/tickets/new', 'paused', 'paused')).toBe('/tickets')
    expect(await navigate('/tickets/:id', 'paused', 'paused')).toBeUndefined()
    expect(await navigate('/invoices', 'paused', 'paused')).toBe('/invoices/records')
    expect(await navigate('/invoices/headers/new', 'paused', 'paused')).toBe('/invoices/records')
    expect(await navigate('/invoices/records', 'paused', 'paused')).toBeUndefined()
  })
})
