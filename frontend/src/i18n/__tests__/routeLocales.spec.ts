import { describe, expect, it, vi } from 'vitest'
import { routes } from '@/router/records'
import en from '../locales/en'
import zh from '../locales/zh'

const sharedKeys: Record<string, string[]> = {
  '/login': ['auth.signIn', 'profile.totp.loginTitle', 'profile.totp.loginHint', 'profile.totp.loginFailed'],
  '/auth/oauth/callback': ['auth.oauthCallbackPageTitle'],
  '/auth/oidc/callback': ['profile.authBindings.bindSuccess'],
  '/setup': ['setup.title'],
  '/key-usage': ['keyUsage.title', 'keys.status.expired'],
  '/model-plaza': ['modelPlaza.title', 'keys.groupScope.recommendedDefault', 'keys.groupScope.aria'],
  '/dashboard': ['admin.dashboard.tokenUsageTrend', 'usage.cacheHitRate'],
  '/keys': ['admin.users.daysRemaining', 'admin.groups.rateLabel', 'usage.statsUnavailable'],
  '/usage': ['pendingCharges.title', 'admin.usage.billingModeVideo', 'admin.usage.userDeletedBadge', 'admin.users.columnSettings', 'admin.redeem.userPrefix'],
  '/monitor': ['channelMonitorV2.cards.loadFailedRetry', 'admin.accounts.usageWindow.estimatedTotalCost'],
  '/purchase': ['admin.settings.payment.helpImage', 'admin.settings.payment.field_certSerial', 'purchase.subscriptionDescription'],
  '/orders': ['payment.orders.title', 'redeem.title'],
  '/docs/batch-image': ['batchImage.columns.taskName'],
  '/admin/accounts': ['admin.errorPassthrough.title', 'admin.settings.customMenu.moveDown', 'admin.proxies.testFailed', 'sourcesBalance.configLoadFailed', 'admin.dashboard.accountCost'],
  '/admin/upstream-balances': ['sourcesBalance.configLoadFailed', 'admin.groups.usageToday', 'usage.accountBilled'],
  '/admin/groups': ['admin.channels.form.inputPrice', 'admin.accounts.status.active'],
  '/admin/usage': ['admin.ops.errorLog.time', 'admin.users.balanceHistoryTitle', 'usage.cacheHitRate'],
  '/admin/audit-logs': ['admin.ops.timeRange.custom'],
  '/admin/orders/plans': ['payment.admin.tabs.plans', 'payment.methods.stripe'],
  '/admin/channels/monitor': ['monitorCommon.status.operational', 'admin.settings.tabs.features'],
  '/admin/settings': ['adminAccessKeys.title', 'admin.backup.title', 'admin.accounts.noProxy', 'modelPlaza.title'],
  '/admin/risk-control': ['admin.accounts.syncUpstreamModels', 'admin.proxies.searchProxies']
}

async function fresh(locale: 'zh' | 'en') {
  vi.resetModules()
  localStorage.setItem('sub2api_locale', locale)
  const api = await import('../index')
  return { ...api, ...await import('../scopes') }
}

describe.each(['zh', 'en'] as const)('route dictionaries (%s)', locale => {
  it('has the title, description, layout and shared controls on direct entry to each route and alias', async () => {
    for (const route of routes) {
      if (route.redirect) continue
      for (const path of [route.path, ...[route.alias ?? []].flat()]) {
        const { ensureRouteLocale, i18n } = await fresh(locale)
        await ensureRouteLocale(path)
        const keys = ['common.loading', 'errors.pageNotFound', ...(sharedKeys[path] ?? [])]
        for (const key of [route.meta?.titleKey, route.meta?.descriptionKey]) {
          if (typeof key === 'string') keys.push(key)
        }
        if (route.meta?.requiresAuth || path === '/model-plaza') {
          keys.push('nav.dashboard', 'mcp.title', 'keys.usage', 'admin.users.roles.user',
            'admin.users.roles.admin', 'admin.dashboard.todayTokens', 'onboarding.admin.welcome.title')
        }
        expect(keys.filter(key => !i18n.global.te(key, locale)), path).toEqual([])
        if (!path.startsWith('/admin/')) {
          for (const key of ['admin.accounts.title', 'admin.settings.title', 'admin.ops.title', 'admin.groups.title', 'admin.users.title', 'payment.admin.tabs.orders']) {
            expect(i18n.global.te(key, locale), path + ' includes ' + key).toBe(false)
          }
        }
      }
    }
  })

  it('assembles every message from just the pages without a full dictionary fallback', async () => {
    const { initI18n, i18n, ensureRouteLocale } = await fresh(locale)
    await Promise.all([initI18n(), ...routes.filter(route => !route.redirect).map(route => ensureRouteLocale(route.path))])
    expect(i18n.global.getLocaleMessage(locale)).toEqual(locale === 'en' ? en : zh)
  })

  it('retains the explicit full dictionary API for standalone components', async () => {
    const { i18n, loadLocaleMessages } = await fresh(locale)
    await loadLocaleMessages(locale)
    expect(i18n.global.getLocaleMessage(locale)).toEqual(locale === 'en' ? en : zh)
  })

  it('keeps boot public and merges domains without pulling unrelated pages into the session', async () => {
    const { initI18n, i18n, ensureRouteLocale } = await fresh(locale)
    await Promise.all([initI18n(), ensureRouteLocale('/login?redirect=/admin/settings')])
    expect(document.documentElement.lang).toBe(locale)
    expect(i18n.global.te('auth.signIn')).toBe(true)
    for (const key of ['admin', 'payment', 'dashboard', 'setup', 'usage', 'onboarding', 'modelPlaza', 'channelMonitorV2']) {
      expect(i18n.global.getLocaleMessage(locale)).not.toHaveProperty(key)
    }
    await ensureRouteLocale('/KEYS/?tab=active#view')
    expect(i18n.global.te('keys.title')).toBe(true)
    expect(i18n.global.te('dashboard.title')).toBe(false)
    expect(i18n.global.te('payment.orders.title')).toBe(false)
    await ensureRouteLocale('/admin/groups')
    expect(i18n.global.te('admin.groups.title')).toBe(true)
    expect(i18n.global.te('admin.accounts.title')).toBe(false)
    expect(i18n.global.te('admin.settings.title')).toBe(false)
    expect(i18n.global.te('admin.ops.title')).toBe(false)
    expect(i18n.global.te('keys.title')).toBe(true)
  })
})
