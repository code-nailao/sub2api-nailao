import { getActivePinia, type Pinia } from 'pinia'
import { isAuthenticated as hasStoredSession } from '@/api/auth'
import type { ModelPlazaResponse } from '@/api/modelPlaza'
import { buildApiUrl } from '@/api/url'
import { getLocale } from '@/i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { ApiResponse } from '@/types'

// Only one anonymous catalog per app. The deadline also bounds a slow speculative GET.
const TTL_MS = 5_000
interface Catalog {
  locale: string
  expires: number
  controller: AbortController
  timer: ReturnType<typeof setTimeout>
  result: Promise<ModelPlazaResponse | undefined>
  claimed?: boolean
}
const catalogs = new WeakMap<Pinia, Catalog>()

function publicLocale(pinia: Pinia) {
  const app = useAppStore(pinia)
  const auth = useAuthStore(pinia)
  const settings = app.cachedPublicSettings
  if (!app.publicSettingsLoaded || settings?.model_plaza_enabled !== true ||
      settings.model_plaza_require_auth !== false || settings.backend_mode_enabled !== false ||
      auth.isAuthenticated || auth.user || auth.token || auth.hasPendingAuthSession) return
  try {
    // A different tab may have signed in before the storage event reached us.
    if (!hasStoredSession()) return getLocale()
  } catch {
    // Unavailable storage cannot establish an anonymous session.
  }
}

async function fetchPublicCatalog(locale: string, signal: AbortSignal) {
  const url = buildApiUrl('/model-plaza')
  if (new URL(url, window.location.href).origin !== window.location.origin) return
  // apiClient attaches credentials and can refresh the session on 401. A hover must do neither.
  const response = await fetch(url, {
    method: 'GET', mode: 'same-origin', credentials: 'omit', redirect: 'error',
    cache: 'no-store', referrerPolicy: 'no-referrer', headers: { 'Accept-Language': locale }, signal,
  })
  if (!response.ok) return
  const { code, data }: ApiResponse<ModelPlazaResponse> = await response.json()
  if (code !== 0 || typeof data?.description !== 'string' || !Array.isArray(data.groups) ||
      data.groups.some(group => group.is_exclusive !== false || group.user_rate_multiplier != null)) return
  return data
}

export function invalidatePublicPlaza(pinia: Pinia, reason: 'pause' | 'reset' = 'reset') {
  const entry = catalogs.get(pinia)
  // Once the mounted view has joined, cancelling on tab hide would force a second GET.
  if (!entry || (reason === 'pause' && entry.claimed)) return
  catalogs.delete(pinia)
  clearTimeout(entry.timer)
  entry.controller.abort()
}

function current(pinia: Pinia) {
  const entry = catalogs.get(pinia)
  if (!entry) return
  if (entry.expires > Date.now() && publicLocale(pinia) === entry.locale) return entry
  invalidatePublicPlaza(pinia)
}

export function prefetchPublicPlaza(pinia: Pinia) {
  if (current(pinia)) return
  const locale = publicLocale(pinia)
  if (!locale) return

  const controller = new AbortController()
  const entry: Catalog = {
    locale, controller, expires: Date.now() + TTL_MS,
    timer: setTimeout(() => invalidatePublicPlaza(pinia), TTL_MS),
    result: fetchPublicCatalog(locale, controller.signal).catch(() => undefined),
  }
  catalogs.set(pinia, entry)
  void entry.result.then(data => {
    if (!data && catalogs.get(pinia) === entry) invalidatePublicPlaza(pinia)
  })
}

/** A miss leaves the page's regular authenticated request and error handling intact. */
export function readPrefetchedPlaza() {
  const pinia = getActivePinia()
  if (!pinia) return
  const entry = current(pinia)
  if (!entry) return
  entry.claimed = true
  return entry.result.then(data => {
    if (current(pinia) === entry) return data
    // A pending guest view must not initiate a fallback request in a different session.
    if (!publicLocale(pinia)) throw new DOMException('Catalog access changed', 'AbortError')
  })
}
