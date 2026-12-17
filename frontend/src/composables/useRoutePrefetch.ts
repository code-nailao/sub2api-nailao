import { supportRedirect } from '@/features/sources/console/supportModes'
import { getActivePinia } from 'pinia'
import { getCurrentScope, onScopeDispose, readonly, ref, watch } from 'vue'
import { START_LOCATION, type RouteLocationNormalized, type RouteMeta, type Router } from 'vue-router'
import { bindRouteIntent, canPrefetch } from '@/features/sources/prefetch/routeIntent'
import { invalidatePublicPlaza, prefetchPublicPlaza } from '@/features/sources/prefetch/publicPlaza'
import { getLocale } from '@/i18n'
import { preloadRouteLocale } from '@/i18n/scopes'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

type ComponentImportFn = () => Promise<unknown>

function isLazyComponent(component: unknown): component is ComponentImportFn {
  return typeof component === 'function' && !('displayName' in component) &&
    !('render' in component) && !('setup' in component) && !('__vccOpts' in component)
}

/**
 * 预加载邻接表：定义每个路由应该预加载哪些相邻路由
 * 只存储路由路径，不存储 import 函数，避免打包问题
 */
const PREFETCH_ADJACENCY: Record<string, string[]> = {
  // Admin routes - 预加载最常访问的相邻页面
  '/admin/dashboard': ['/admin/accounts', '/admin/users'],
  '/admin/accounts': ['/admin/dashboard', '/admin/users'],
  '/admin/users': ['/admin/groups', '/admin/dashboard'],
  '/admin/groups': ['/admin/subscriptions', '/admin/users'],
  '/admin/subscriptions': ['/admin/groups', '/admin/redeem'],
  // User routes
  '/dashboard': ['/keys', '/usage'],
  '/keys': ['/dashboard', '/usage'],
  '/usage': ['/keys', '/redeem'],
  '/redeem': ['/usage', '/profile'],
  '/profile': ['/dashboard', '/keys']
}

/**
 * requestIdleCallback 的返回类型
 */
type IdleCallbackHandle = number | ReturnType<typeof setTimeout>

/**
 * requestIdleCallback polyfill (Safari < 15)
 */
const scheduleIdleCallback = (
  callback: IdleRequestCallback,
  options?: IdleRequestOptions
): IdleCallbackHandle => {
  if (typeof window.requestIdleCallback === 'function') {
    return window.requestIdleCallback(callback, options)
  }
  return setTimeout(() => {
    callback({ didTimeout: false, timeRemaining: () => 50 })
  }, 1000)
}

const cancelScheduledCallback = (handle: IdleCallbackHandle): void => {
  if (typeof window.cancelIdleCallback === 'function' && typeof handle === 'number') {
    window.cancelIdleCallback(handle)
  } else {
    clearTimeout(handle)
  }
}

// Idle and intent share the same loaders. A rejected import can be tried on the next intent.
function createAssetLoader() {
  const assets = new Map<ComponentImportFn | string, Promise<boolean>>()
  async function start(load: ComponentImportFn) {
    await load()
    return true
  }
  return (key: ComponentImportFn | string, load: ComponentImportFn) => {
    const previous = assets.get(key)
    if (previous) return previous
    const result = start(load).catch(() => {
      assets.delete(key)
      return false
    })
    assets.set(key, result)
    return result
  }
}

export function useRoutePrefetch(router?: Router) {
  const pinia = router && getActivePinia()
  const auth = pinia && useAuthStore(pinia)
  const app = pinia && useAppStore(pinia)
  const prefetchedRoutes = ref(new Set<string>())
  let idle: IdleCallbackHandle | undefined
  let loadAsset = createAssetLoader()
  let disposed = false

  // Only consult already available state. Running navigation guards here would also fetch settings.
  function canWarm(path: string, meta: RouteMeta) {
    if (meta.requiresAuth !== false && !auth?.isAuthenticated) return false
    if ((meta.requiresAdmin || app?.backendModeEnabled) && !auth?.isAdmin) return false
    const settings = app?.publicSettingsLoaded ? app.cachedPublicSettings : null
    if (path === '/model-plaza') {
      return settings?.model_plaza_enabled === true &&
        (settings.model_plaza_require_auth === false || !!auth?.isAuthenticated)
    }
    if (supportRedirect(meta, settings)) return false
    if (meta.requiresPayment && settings?.payment_enabled !== true) return false
    if (meta.requiresRiskControl && settings?.risk_control_enabled !== true) return false
    if (meta.requiresSubscription && settings?.subscription_enabled === false) return false
    return !(auth?.isSimpleMode && /^\/(admin\/)?(redeem|subscriptions)$/.test(path))
  }

  function warmRoute(path: string) {
    if (!router || disposed) return false
    let target: ReturnType<Router['resolve']>
    try {
      target = router.resolve(path)
    } catch {
      return false
    }
    const { matched, meta } = target
    const record = matched[matched.length - 1]
    if (!record || record.name === 'NotFound' || record.redirect || !canWarm(record.path, meta)) return false

    for (const route of matched) {
      const component = route.components?.default
      if (isLazyComponent(component)) void loadAsset(component, component)
    }
    // The route pattern bounds the number of cached keys for dynamic routes.
    void loadAsset(getLocale() + record.path, () => preloadRouteLocale(path))
    return true
  }

  function getPrefetchConfig(route: RouteLocationNormalized): ComponentImportFn[] {
    if (!router) return []
    const routes = router.getRoutes()
    const importers: ComponentImportFn[] = []
    for (const path of PREFETCH_ADJACENCY[route.path] ?? []) {
      const record = routes.find(item => item.path === path)
      const component = record?.components?.default
      if (isLazyComponent(component) && (!record?.meta || canWarm(path, record.meta))) importers.push(component)
    }
    return importers
  }

  function cancelPendingPrefetch() {
    intent?.cancelHover()
    if (idle !== undefined) cancelScheduledCallback(idle)
    idle = undefined
  }

  // afterEach cancels queued work, but a page about to mount can still join its in-flight GET.
  function triggerPrefetch(route: RouteLocationNormalized) {
    cancelPendingPrefetch()
    if (disposed || !router || !canPrefetch() || !PREFETCH_ADJACENCY[route.path]) return
    const completed = prefetchedRoutes.value
    if (completed.has(route.path)) return
    idle = scheduleIdleCallback(() => {
      idle = undefined
      if (disposed || !canPrefetch()) return
      const tasks = getPrefetchConfig(route).map(load => loadAsset(load, load))
      if (tasks.length) {
        void Promise.all(tasks).then(results => {
          if (results.every(Boolean)) completed.add(route.path)
        })
      }
    }, { timeout: 2000 })
  }

  function invalidate(reason: 'pause' | 'reset' = 'reset') {
    cancelPendingPrefetch()
    if (pinia) invalidatePublicPlaza(pinia, reason)
  }

  function resetPrefetchState() {
    invalidate()
    prefetchedRoutes.value = new Set()
    loadAsset = createAssetLoader()
  }

  function dispose() {
    if (disposed) return
    disposed = true
    intent?.dispose()
    stopSession?.()
    stopRouter?.()
    resetPrefetchState()
  }

  // afterEach also runs outside component setup. Tie listeners to the router's lifetime.
  const intent = router?.currentRoute && typeof document !== 'undefined'
    ? bindRouteIntent(router, { warmRoute, warmPlaza: () => pinia && prefetchPublicPlaza(pinia), invalidate, dispose })
    : undefined
  const stopSession = intent && auth && app && watch([
    () => auth.isAuthenticated, () => !!auth.token, () => auth.user?.id, () => auth.hasPendingAuthSession,
    () => app.publicSettingsLoaded, () => app.backendModeEnabled,
    () => app.cachedPublicSettings?.model_plaza_enabled, () => app.cachedPublicSettings?.model_plaza_require_auth,
    getLocale,
  ], () => invalidate(), { flush: 'sync' })
  const stopRouter = intent && router && watch(router.currentRoute, route => {
    if (route === START_LOCATION) dispose()
  }, { flush: 'sync' })
  if (getCurrentScope()) onScopeDispose(dispose)
  if (intent) import.meta.hot?.dispose(dispose)

  return {
    prefetchedRoutes: readonly(prefetchedRoutes),
    triggerPrefetch,
    cancelPendingPrefetch,
    resetPrefetchState,
    dispose,
    _getPrefetchConfig: getPrefetchConfig,
    _isAdminRoute: (path: string) => path.startsWith('/admin')
  }
}

// 兼容旧测试的导出
export const _adminPrefetchMap = PREFETCH_ADJACENCY
export const _userPrefetchMap = PREFETCH_ADJACENCY
