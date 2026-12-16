import { getLocale, i18n, isLocaleCode, loadScopes, LOCALE_KEY } from './runtime'
import { getReadyScopes, routeScopes } from './scopes'

export { getLocale, i18n, loadLocaleMessages } from './runtime'

export async function initI18n(): Promise<void> {
  await loadScopes(getLocale(), ['core'])
  document.documentElement.lang = getLocale()
}

let languageRequest = 0

export async function setLocale(locale: string): Promise<void> {
  if (!isLocaleCode(locale)) return
  const request = ++languageRequest
  const [{ default: router }, { applyDocumentTitle }] = await Promise.all([
    import('@/router'),
    import('@/router/documentTitle'),
    loadScopes(locale, getReadyScopes())
  ])

  // Read the committed route again if navigation completed during an import.
  while (request === languageRequest) {
    const path = router.currentRoute.value.path
    const ready = getReadyScopes()
    const scopes = new Set([...routeScopes(path), ...ready])
    await loadScopes(locale, [...scopes])
    if (request !== languageRequest) return
    const route = router.currentRoute.value
    if (path !== route.path || ready !== getReadyScopes()) continue

    i18n.global.locale.value = locale
    localStorage.setItem(LOCALE_KEY, locale)
    document.documentElement.lang = locale
    applyDocumentTitle(route)
    return
  }
}

export const availableLocales = [
  { code: 'en', name: 'English', flag: '🇺🇸' },
  { code: 'zh', name: '中文', flag: '🇨🇳' }
] as const

export default i18n
