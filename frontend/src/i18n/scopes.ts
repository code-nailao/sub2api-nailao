import { getLocale, loadScopes, preloadScopes, type LocaleScope } from './runtime'

const orderScopes = ['billing', 'orderManagement'] as const
const affiliateScopes = ['admin/users', 'billing'] as const

// A personal page can show either sidebar, including the role-specific tour.
// Both sets of labels live in console, so no auth store is needed at bootstrap.
const pages: Record<string, readonly LocaleScope[]> = {
  '/dashboard': ['metrics'],
  '/teams': [],
  '/admin/teams': [],
  '/keys': ['keys', 'pricing'],
  '/usage': ['metrics', 'pricing', 'pendingCharges'],
  '/redeem': ['personal'],
  '/affiliate': ['personal'],
  '/profile': ['personal'],
  '/tickets': [],
  '/batch-image': ['batchImage'],
  '/docs/batch-image': ['batchImage'],
  '/model-plaza': ['catalog', 'pricing'],
  '/available-channels': ['catalog', 'pricing'],
  '/monitor': ['monitor'],
  '/settings/mcp': [],
  '/oauth/mcp/authorize': [],
  '/subscriptions': ['billing'],
  '/purchase': ['billing'],
  '/billing': ['billing', 'personal'],
  '/orders': ['billing', 'personal'],
  '/invoices': [],
  '/invoices/records': [],
  '/invoices/headers': [],
  '/invoices/headers/new': [],
  '/payment/qrcode': ['billing'],
  '/payment/stripe': ['billing'],
  '/payment/airwallex': ['billing'],
  '/admin/dashboard': ['metrics'],
  '/admin/ops': ['admin/ops', 'metrics'],
  '/admin/audit-logs': ['admin/audit'],
  '/admin/users': ['admin/users', 'personal'],
  '/admin/groups': ['admin/groups', 'admin/channelPricing', 'pricing'],
  '/admin/channels/pricing': ['admin/channelPricing'],
  '/admin/channels/monitor': ['admin/channelMonitor', 'admin/channelPricing', 'monitor'],
  '/admin/subscriptions': ['admin/business'],
  '/admin/accounts': ['admin/accounts', 'admin/accountPolicies', 'admin/connections', 'metrics', 'pricing', 'sourcesBalance'],
  '/admin/upstream-monitor': ['upstreamBalances', 'sourcesBalance'],
  '/admin/account-ops': [],
  '/admin/account-ops/channels': [],
  '/admin/account-ops/rules': [],
  '/admin/account-ops/records': [],
  '/admin/ops-automation': [],
  '/admin/credential-guard': [],
  '/admin/upstream-balances': ['upstreamBalances', 'sourcesBalance'],
  '/admin/image-tasks': [],
  '/admin/plugins': ['admin/plugins'],
  '/admin/announcements': ['admin/business'],
  '/admin/tickets': [],
  '/admin/proxies': ['admin/connections'],
  '/admin/redeem': ['admin/business'],
  '/admin/promo-codes': ['admin/business', 'metrics'],
  '/admin/settings': ['admin/settings', 'admin/backup', 'adminAccessKeys', 'metrics', 'billing', 'catalog'],
  '/admin/risk-control': ['admin/riskControl', 'pricing'],
  '/admin/prompt-audit': ['admin/promptAudit'],
  '/admin/connections': [],
  '/admin/usage': ['metrics', 'pricing', 'personal', 'admin/errorLogs'],
  '/admin/affiliates/invites': affiliateScopes,
  '/admin/affiliates/rebates': affiliateScopes,
  '/admin/affiliates/transfers': affiliateScopes,
  '/admin/orders': orderScopes,
  '/admin/orders/dashboard': orderScopes,
  '/admin/orders/invoices': [],
  '/admin/orders/invoices/credit': [],
  '/admin/orders/invoices/settings': [],
  '/admin/orders/plans': orderScopes
}

export function routeScopes(path: string): LocaleScope[] {
  const page = path.split(/[?#]/, 1)[0].replace(/\/+$/, '').toLowerCase()
  if (page === '/setup' || page === '/key-usage') return ['core', 'publicTools']
  if (page === '/payment/result' || page === '/payment/stripe-popup') return ['core', 'billing']
  if (page.startsWith('/custom/')) return ['core', 'console']

  // Detail and form views use local messages and the same shell as their list.
  const scopePath = page
    .replace(/^(\/(?:admin\/)?teams)\/[^/]+$/, '$1')
    .replace(/^(\/(?:admin\/)?tickets)\/[^/]+$/, '$1')
    .replace(/^\/invoices\/headers\/[^/]+\/edit$/, '/invoices/headers')
  const scopes = pages[scopePath]
  if (!scopes) return ['core']
  return page.startsWith('/admin/')
    ? ['core', 'console', 'admin/shared', ...scopes]
    : ['core', 'console', ...scopes]
}

let navigation = 0
let readyScopes: readonly LocaleScope[] = ['core']

// The guard can finish before Vue Router commits the component. A language
// change during that gap must cover both the visible page and the ready one.
export function getReadyScopes(): readonly LocaleScope[] {
  return readyScopes
}

export async function ensureRouteLocale(path: string): Promise<void> {
  const request = ++navigation
  const scopes = routeScopes(path)
  let locale
  do {
    locale = getLocale()
    await loadScopes(locale, scopes)
  } while (request === navigation && locale !== getLocale())
  if (request === navigation) readyScopes = scopes
}

export function preloadRouteLocale(path: string): Promise<void> {
  return preloadScopes(getLocale(), routeScopes(path))
}
