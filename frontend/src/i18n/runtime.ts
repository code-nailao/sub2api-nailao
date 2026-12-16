import { createI18n } from 'vue-i18n'

export type LocaleCode = 'en' | 'zh'

export const LOCALE_KEY = 'sub2api_locale'
const DEFAULT_LOCALE: LocaleCode = 'en'

export function isLocaleCode(value: string): value is LocaleCode {
  return value === 'en' || value === 'zh'
}

function getDefaultLocale(): LocaleCode {
  const saved = localStorage.getItem(LOCALE_KEY)
  if (saved && isLocaleCode(saved)) {
    return saved
  }

  const browserLang = navigator.language.toLowerCase()
  if (browserLang.startsWith('zh')) {
    return 'zh'
  }

  return DEFAULT_LOCALE
}

export const i18n = createI18n({
  legacy: false,
  locale: getDefaultLocale(),
  fallbackLocale: DEFAULT_LOCALE,
  messages: {},
  // 禁用 HTML 消息警告 - 引导步骤使用富文本内容（driver.js 支持 HTML）
  // 这些内容是内部定义的，不存在 XSS 风险
  warnHtmlMessage: false
})

export function getLocale(): LocaleCode {
  const current = i18n.global.locale.value
  return isLocaleCode(current) ? current : DEFAULT_LOCALE
}

type Messages = Record<string, unknown>
type Loader = () => Promise<{ default: Messages }>

// Explicit entry points keep the typed, complete locale indexes out of the app graph.
const modules = {
  core: { en: () => import('./locales/en/core'), zh: () => import('./locales/zh/core') },
  publicTools: { en: () => import('./locales/en/publicTools'), zh: () => import('./locales/zh/publicTools') },
  console: { en: () => import('./locales/en/console'), zh: () => import('./locales/zh/console') },
  metrics: { en: () => import('./locales/en/metrics'), zh: () => import('./locales/zh/metrics') },
  keys: { en: () => import('./locales/en/keys'), zh: () => import('./locales/zh/keys') },
  pricing: { en: () => import('./locales/en/pricing'), zh: () => import('./locales/zh/pricing') },
  catalog: { en: () => import('./locales/en/catalog'), zh: () => import('./locales/zh/catalog') },
  personal: { en: () => import('./locales/en/personal'), zh: () => import('./locales/zh/personal') },
  monitor: { en: () => import('./locales/en/monitor'), zh: () => import('./locales/zh/monitor') },
  billing: { en: () => import('./locales/en/billing'), zh: () => import('./locales/zh/billing') },
  orderManagement: { en: () => import('./locales/en/orderManagement'), zh: () => import('./locales/zh/orderManagement') },
  batchImage: { en: () => import('./locales/en/batchImage'), zh: () => import('./locales/zh/batchImage') },
  pendingCharges: { en: () => import('./locales/en/pendingCharges'), zh: () => import('./locales/zh/pendingCharges') },
  sourcesBalance: { en: () => import('./locales/en/sourcesBalance'), zh: () => import('./locales/zh/sourcesBalance') },
  upstreamBalances: { en: () => import('./locales/en/upstreamBalances'), zh: () => import('./locales/zh/upstreamBalances') },
  adminAccessKeys: { en: () => import('./locales/en/adminAccessKeys'), zh: () => import('./locales/zh/adminAccessKeys') },
  'admin/shared': { en: () => import('./locales/en/admin/shared'), zh: () => import('./locales/zh/admin/shared') },
  'admin/users': { en: () => import('./locales/en/admin/users'), zh: () => import('./locales/zh/admin/users') },
  'admin/groups': { en: () => import('./locales/en/admin/groups'), zh: () => import('./locales/zh/admin/groups') },
  'admin/channelPricing': { en: () => import('./locales/en/admin/channelPricing'), zh: () => import('./locales/zh/admin/channelPricing') },
  'admin/channelMonitor': { en: () => import('./locales/en/admin/channelMonitor'), zh: () => import('./locales/zh/admin/channelMonitor') },
  'admin/riskControl': { en: () => import('./locales/en/admin/riskControl'), zh: () => import('./locales/zh/admin/riskControl') },
  'admin/accounts': { en: () => import('./locales/en/admin/accounts'), zh: () => import('./locales/zh/admin/accounts') },
  'admin/accountPolicies': { en: () => import('./locales/en/admin/accountPolicies'), zh: () => import('./locales/zh/admin/accountPolicies') },
  'admin/connections': { en: () => import('./locales/en/admin/connections'), zh: () => import('./locales/zh/admin/connections') },
  'admin/business': { en: () => import('./locales/en/admin/business'), zh: () => import('./locales/zh/admin/business') },
  'admin/settings': { en: () => import('./locales/en/admin/settings'), zh: () => import('./locales/zh/admin/settings') },
  'admin/backup': { en: () => import('./locales/en/admin/backup'), zh: () => import('./locales/zh/admin/backup') },
  'admin/ops': { en: () => import('./locales/en/admin/ops'), zh: () => import('./locales/zh/admin/ops') },
  'admin/errorLogs': { en: () => import('./locales/en/admin/errorLogs'), zh: () => import('./locales/zh/admin/errorLogs') },
  'admin/audit': { en: () => import('./locales/en/admin/audit'), zh: () => import('./locales/zh/admin/audit') },
  'admin/promptAudit': { en: () => import('./locales/en/admin/promptAudit'), zh: () => import('./locales/zh/admin/promptAudit') },
  'admin/plugins': { en: () => import('./locales/en/admin/plugins'), zh: () => import('./locales/zh/admin/plugins') }
} satisfies Record<string, Record<LocaleCode, Loader>>

export type LocaleScope = keyof typeof modules

const imports = new Map<string, Promise<Messages>>()
const installed = new Set<string>()

function fetchMessages(locale: LocaleCode, scope: LocaleScope): Promise<Messages> {
  const key = `${locale}:${scope}`
  const pending = imports.get(key)
  if (pending) return pending

  const load: Loader = modules[scope][locale]
  const task = load().then(({ default: messages }) => {
    if (scope.startsWith('admin/')) return { admin: messages }
    if (scope === 'adminAccessKeys') return { adminAccessKeys: messages }
    return messages
  }).catch(error => {
    imports.delete(key)
    throw error
  })
  imports.set(key, task)
  return task
}

export async function preloadScopes(locale: LocaleCode, scopes: readonly LocaleScope[]): Promise<void> {
  await Promise.all(scopes.map(scope => fetchMessages(locale, scope)))
}

export async function loadScopes(locale: LocaleCode, scopes: readonly LocaleScope[]): Promise<void> {
  await Promise.all(scopes.map(async scope => {
    const key = `${locale}:${scope}`
    if (installed.has(key)) return
    const messages = await fetchMessages(locale, scope)
    // A guard and bootstrap may have awaited the same module.
    if (installed.has(key)) return
    i18n.global.mergeLocaleMessage(locale, messages)
    installed.add(key)
  }))
}

// Explicit full-dictionary API for standalone consumers such as isolated component tests.
export function loadLocaleMessages(locale: LocaleCode): Promise<void> {
  return loadScopes(locale, Object.keys(modules) as LocaleScope[])
}
