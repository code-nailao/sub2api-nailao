import {
  isNavigationFailure,
  NavigationFailureType,
  type NavigationFailure,
  type RouteLocationNormalized,
  type Router,
} from 'vue-router'
import { useNavigationLoadingState } from '@/composables/useNavigationLoading'
import { useRoutePrefetch } from '@/composables/useRoutePrefetch'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { resolveRouteRedirect } from './access'
import { applyDocumentTitle } from './documentTitle'

interface PendingNavigation {
  to: RouteLocationNormalized
  locale?: Promise<void | { error: unknown }>
}

export function installNavigationGuards(
  router: Router,
  ensureRouteLocale: (path: string) => Promise<void>,
): void {
  const navigationLoading = useNavigationLoadingState()
  let pending: PendingNavigation | undefined
  let authInitialized = false
  let routePrefetch: ReturnType<typeof useRoutePrefetch> | null = null

  function finishNavigation(to: RouteLocationNormalized, failure?: NavigationFailure | void) {
    // 重定向回当前地址时，Vue Router 会直接报告重复导航，不会再次执行 beforeEach。
    const duplicate = isNavigationFailure(failure, NavigationFailureType.duplicated)
    if (!pending || (pending.to !== to && !duplicate)) return
    pending = undefined
    navigationLoading.endNavigation()
  }

  router.beforeEach(async (to, _from, next) => {
    pending = { to }
    navigationLoading.startNavigation()
    const authStore = useAuthStore()
    if (!authInitialized) {
      authStore.checkAuth()
      authInitialized = true
    }

    const redirect = await resolveRouteRedirect(to, authStore, useAppStore())
    // 等待设置或合规状态期间若已切页，交给 Vue Router 取消旧导航。
    if (pending?.to !== to) return next()
    if (redirect) {
      next(redirect)
      return
    }

    // 语言与组件并行下载。立即接住失败，避免组件尚未就绪或导航已取消时出现未处理的拒绝。
    pending.locale = ensureRouteLocale(to.path).catch((error: unknown) => ({ error }))
    next()
  })

  router.beforeResolve(async (to) => {
    if (pending?.to !== to) return
    const failure = await pending.locale
    // 只有当前导航的分包失败才交给 onError，旧导航不能触发新页面刷新。
    if (failure && pending?.to === to) throw failure.error
  })

  router.afterEach((to, _from, failure) => {
    finishNavigation(to, failure)
    if (failure) return
    applyDocumentTitle(to)

    if (!routePrefetch) {
      routePrefetch = useRoutePrefetch(router)
    }
    routePrefetch.triggerPrefetch(to)
  })

  router.onError((error, to) => {
    finishNavigation(to)
    handleNavigationError(error)
  })
}

function handleNavigationError(error: Error): void {
  console.error('Router error:', error)

  // Check if this is a dynamic import failure (chunk loading error)
  const isChunkLoadError =
    error.message?.includes('Failed to fetch dynamically imported module') ||
    error.message?.includes('Loading chunk') ||
    error.message?.includes('Loading CSS chunk') ||
    error.name === 'ChunkLoadError'

  if (isChunkLoadError) {
    // Avoid infinite reload loop by checking sessionStorage
    const reloadKey = 'chunk_reload_attempted'
    const lastReload = sessionStorage.getItem(reloadKey)
    const now = Date.now()

    // Allow reload if never attempted or more than 10 seconds ago
    if (!lastReload || now - parseInt(lastReload) > 10000) {
      sessionStorage.setItem(reloadKey, now.toString())
      console.warn('Chunk load error detected, reloading page to fetch latest version...')
      window.location.reload()
    } else {
      console.error('Chunk load error persists after reload. Please clear browser cache.')
    }
  }
}
