import { supportRedirect } from '@/features/sources/console/supportModes'
import { rememberInvitation } from '@/features/sources/teams/invite'
import type { RouteLocationNormalized, RouteLocationRaw } from 'vue-router'
import { getSetupStatus } from '@/api/setup'
import { useAdminComplianceStore } from '@/stores/adminCompliance'
import type { useAppStore } from '@/stores/app'
import type { useAuthStore } from '@/stores/auth'
import { resolveCompletedSetupRedirectPath } from './setupRedirect'

type Target = Pick<RouteLocationNormalized, 'path' | 'fullPath' | 'meta'>
type Auth = Pick<
  ReturnType<typeof useAuthStore>,
  'isAuthenticated' | 'isAdmin' | 'isSimpleMode' | 'hasPendingAuthSession'
>
type Settings = Pick<
  ReturnType<typeof useAppStore>,
  'backendModeEnabled' | 'publicSettingsLoaded' | 'cachedPublicSettings' | 'fetchPublicSettings'
>

const BACKEND_MODE_ALLOWED_PATHS = ['/login', '/key-usage', '/setup', '/payment/result', '/payment/airwallex', '/legal']
const BACKEND_MODE_CALLBACK_PATHS = [
  '/auth/callback',
  '/auth/linuxdo/callback',
  '/auth/dingtalk/callback',
  '/auth/dingtalk/email-completion',
  '/auth/oidc/callback',
  '/auth/wechat/callback',
  '/auth/wechat/payment/callback',
]
const BACKEND_MODE_PENDING_AUTH_PATHS = ['/register', '/email-verify']
const SIMPLE_MODE_RESTRICTED_PATHS = ['/admin/subscriptions', '/admin/redeem', '/subscriptions', '/redeem', '/billing']

function isBackendModePublicRouteAllowed(path: string, hasPendingAuthSession: boolean): boolean {
  return (
    BACKEND_MODE_ALLOWED_PATHS.some((prefix) => path.startsWith(prefix)) ||
    BACKEND_MODE_CALLBACK_PATHS.includes(path) ||
    (hasPendingAuthSession && BACKEND_MODE_PENDING_AUTH_PATHS.includes(path))
  )
}

async function loadPublicSettings(app: Settings): Promise<void> {
  if (app.publicSettingsLoaded) return
  try {
    await app.fetchPublicSettings()
  } catch (error) {
    console.warn('Failed to load public settings in route guard', error)
  }
}

async function checkAdminCompliance(): Promise<void> {
  const compliance = useAdminComplianceStore()
  if (compliance.initialized) return

  try {
    await compliance.fetchStatus()
  } catch (error) {
    const err = error as { status?: number; code?: string; metadata?: Record<string, string> }
    if (err.status === 423 && err.code === 'ADMIN_COMPLIANCE_ACK_REQUIRED') {
      compliance.requireAcknowledgement(err.metadata)
    }
  }
}

function loginRedirect(to: Target) {
  return { path: '/login', query: { redirect: to.fullPath } }
}

async function resolvePublicRedirect(
  to: Target,
  auth: Auth,
  app: Settings,
): Promise<RouteLocationRaw | undefined> {
  if (auth.isAuthenticated && (to.path === '/login' || to.path === '/register')) {
    // 后台模式下普通用户不能进仪表盘，保留登录页以免循环重定向。
    if (app.backendModeEnabled && !auth.isAdmin) return
    return auth.isAdmin ? '/admin/dashboard' : '/dashboard'
  }

  if (to.path === '/model-plaza') {
    await loadPublicSettings(app)
    const settings = app.cachedPublicSettings
    if (app.publicSettingsLoaded && settings?.model_plaza_enabled === false) {
      if (!auth.isAuthenticated) return '/home'
      return auth.isAdmin ? '/admin/dashboard' : '/dashboard'
    }
    if (settings?.model_plaza_require_auth === true && !auth.isAuthenticated) {
      return loginRedirect(to)
    }
    if (app.backendModeEnabled && auth.isAuthenticated && !auth.isAdmin) return '/login'
  }

  if (
    app.backendModeEnabled &&
    !auth.isAuthenticated &&
    !isBackendModePublicRouteAllowed(to.path, auth.hasPendingAuthSession)
  ) {
    return '/login'
  }
}

/** 返回重定向目标，只有通过全部检查的页面才开始加载组件和语言。 */
export async function resolveRouteRedirect(
  to: Target,
  auth: Auth,
  app: Settings,
): Promise<RouteLocationRaw | undefined> {
  if (to.path === '/setup') {
    try {
      const status = await getSetupStatus()
      if (!status.needs_setup) {
        return resolveCompletedSetupRedirectPath(auth.isAuthenticated, auth.isAdmin)
      }
    } catch {
      // 状态未知时，仍允许打开安装页。
    }
  }

  if (to.meta.requiresAuth === false) return resolvePublicRedirect(to, auth, app)
  if (to.path === '/teams' && to.fullPath.includes('#invite=')) {
    rememberInvitation(to.fullPath)
    return auth.isAuthenticated ? '/teams' : { path: '/login', query: { redirect: '/teams' } }
  }
  if (!auth.isAuthenticated) return loginRedirect(to)
  if (to.meta.requiresAdmin === true) {
    if (!auth.isAdmin) return '/dashboard'
    await checkAdminCompliance()
  }

  // 首次导航可能早于 App 挂载。只在成功加载后按显式 false 拦截，加载失败仍视为未知。
  const { requiresPayment, requiresRiskControl, requiresSubscription } = to.meta
  if (requiresPayment || requiresRiskControl || requiresSubscription || to.meta.supportMode) {
    await loadPublicSettings(app)
  }

  const dashboard = auth.isAdmin ? '/admin/dashboard' : '/dashboard'
  if (auth.isSimpleMode && /^\/teams(?:\/|$)/i.test(to.path)) return dashboard
  const settings = app.publicSettingsLoaded ? app.cachedPublicSettings : null
  if (requiresPayment && settings?.payment_enabled === false) return dashboard
  const supportTarget = supportRedirect(to.meta, settings, dashboard)
  if (supportTarget) return supportTarget
  if (requiresRiskControl && settings?.risk_control_enabled === false) {
    return auth.isAdmin ? '/admin/settings' : '/dashboard'
  }
  if (requiresSubscription && settings?.subscription_enabled === false) return dashboard

  if (auth.isSimpleMode && SIMPLE_MODE_RESTRICTED_PATHS.some((prefix) => to.path.startsWith(prefix))) {
    return dashboard
  }
  if (
    app.backendModeEnabled &&
    !(auth.isAuthenticated && auth.isAdmin) &&
    !isBackendModePublicRouteAllowed(to.path, auth.hasPendingAuthSession)
  ) {
    return '/login'
  }
}
