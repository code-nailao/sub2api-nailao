import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import * as authAPI from '@/api/auth'
import { apiClient } from '@/api/client'
import { getModelPlaza } from '@/api/modelPlaza'
import * as urls from '@/api/url'
import { i18n } from '@/i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { PublicSettings, User } from '@/types'
import { invalidatePublicPlaza, prefetchPublicPlaza } from './publicPlaza'

const catalog = { description: 'Public catalog', groups: [] }
const fresh = { description: 'Page read', groups: [] }
const response = (data = catalog) => Response.json({ code: 0, data })
const request = vi.fn<typeof fetch>()
const initialLocale = i18n.global.locale.value
let pinia: ReturnType<typeof createPinia>

beforeEach(() => {
  vi.useFakeTimers()
  pinia = createPinia()
  setActivePinia(pinia)
  const app = useAppStore(pinia)
  app.publicSettingsLoaded = true
  app.cachedPublicSettings = {
    model_plaza_enabled: true, model_plaza_require_auth: false, backend_mode_enabled: false,
  } as PublicSettings
  i18n.global.locale.value = 'zh'
  vi.stubGlobal('fetch', request.mockReset().mockImplementation(async () => response()))
  vi.spyOn(apiClient, 'get').mockResolvedValue({ data: fresh })
})

afterEach(() => {
  invalidatePublicPlaza(pinia)
  i18n.global.locale.value = initialLocale
  setActivePinia(undefined)
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('anonymous model plaza GET', () => {
  it('joins a pending read, reuses it briefly and expires it without extending on hits', async () => {
    let finish!: (result: Response) => void
    request.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    prefetchPublicPlaza(pinia)
    prefetchPublicPlaza(pinia)
    const page = getModelPlaza()
    expect(request).toHaveBeenCalledOnce()
    expect(request).toHaveBeenCalledWith(urls.buildApiUrl('/model-plaza'), expect.objectContaining({
      method: 'GET', credentials: 'omit', cache: 'no-store', mode: 'same-origin', redirect: 'error',
      referrerPolicy: 'no-referrer', headers: { 'Accept-Language': 'zh' },
    }))
    finish(response())
    expect(await page).toEqual(catalog)
    vi.advanceTimersByTime(4_999)
    expect(await getModelPlaza()).toEqual(catalog)
    expect(apiClient.get).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(await getModelPlaza()).toEqual(fresh)
    expect(apiClient.get).toHaveBeenCalledOnce()
  })

  it('keeps explicitly cancellable reads independent', async () => {
    prefetchPublicPlaza(pinia)
    const { signal } = new AbortController()
    expect(await getModelPlaza({ signal })).toEqual(fresh)
    expect(apiClient.get).toHaveBeenCalledWith('/model-plaza', { signal })
  })

  it('leaves a separately hosted API to the regular page client', async () => {
    vi.spyOn(urls, 'buildApiUrl').mockReturnValue('https://api.invalid/model-plaza')
    prefetchPublicPlaza(pinia)
    expect(await getModelPlaza()).toEqual(fresh)
    expect(request).not.toHaveBeenCalled()
    expect(apiClient.get).toHaveBeenCalledOnce()
  })

  it.each([
    { model_plaza_enabled: false }, { model_plaza_require_auth: true },
    { model_plaza_require_auth: undefined }, { backend_mode_enabled: true },
  ])('requires explicit anonymous access %o without loading settings', changes => {
    const app = useAppStore()
    const settings = vi.spyOn(app, 'fetchPublicSettings')
    Object.assign(app.cachedPublicSettings!, changes)
    prefetchPublicPlaza(pinia)
    expect(settings).not.toHaveBeenCalled()
    expect(request).not.toHaveBeenCalled()
  })

  it('skips unknown settings, partial sign-in, a stored session and unavailable storage', () => {
    const app = useAppStore()
    const auth = useAuthStore()
    app.publicSettingsLoaded = false
    prefetchPublicPlaza(pinia)
    app.publicSettingsLoaded = true
    auth.user = { role: 'user' } as User
    prefetchPublicPlaza(pinia)
    auth.user = null
    const stored = vi.spyOn(authAPI, 'isAuthenticated').mockReturnValue(true)
    prefetchPublicPlaza(pinia)
    stored.mockImplementation(() => { throw new Error('Storage unavailable') })
    prefetchPublicPlaza(pinia)
    expect(request).not.toHaveBeenCalled()
    expect(apiClient.get).not.toHaveBeenCalled()
  })

  it('partitions app instances and invalidates the public result on locale or sign-in changes', async () => {
    prefetchPublicPlaza(pinia)
    expect(await getModelPlaza()).toEqual(catalog)
    setActivePinia(createPinia())
    expect(await getModelPlaza()).toEqual(fresh)
    setActivePinia(pinia)
    i18n.global.locale.value = 'en'
    expect(await getModelPlaza()).toEqual(fresh)
    prefetchPublicPlaza(pinia)
    expect(request.mock.lastCall?.[1]?.headers).toEqual({ 'Accept-Language': 'en' })
    vi.spyOn(authAPI, 'isAuthenticated').mockReturnValue(true)
    expect(await getModelPlaza()).toEqual(fresh)
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(true)
  })

  it('ignores a late response after invalidation without discarding its replacement', async () => {
    let finish!: (result: Response) => void
    request.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    prefetchPublicPlaza(pinia)
    const pending = getModelPlaza()
    invalidatePublicPlaza(pinia)
    expect(request.mock.calls[0][1]?.signal?.aborted).toBe(true)
    prefetchPublicPlaza(pinia)
    finish(response({ description: 'Expired', groups: [] }))
    expect(await pending).toEqual(fresh)
    expect(await getModelPlaza()).toEqual(catalog)
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('does not turn a pending guest read into an authenticated request after a session change', async () => {
    prefetchPublicPlaza(pinia)
    const pending = getModelPlaza()
    vi.spyOn(authAPI, 'isAuthenticated').mockReturnValue(true)
    await expect(pending).rejects.toMatchObject({ name: 'AbortError' })
    expect(apiClient.get).not.toHaveBeenCalled()
    expect((await getModelPlaza()).description).toBe(fresh.description)
  })

  it.each([
    () => Promise.reject(new Error('Unavailable')),
    async () => new Response(null, { status: 401 }),
    async () => Response.json({ code: 1, data: catalog }),
    async () => Response.json({ code: 0, data: {} }),
    async () => Response.json({ code: 0, data: { ...catalog, groups: [{ is_exclusive: true }] } }),
    async () => Response.json({ code: 0, data: { ...catalog, groups: [{ is_exclusive: false, user_rate_multiplier: 1 }] } }),
  ])('discards failed or non-public results and only falls back on an actual page read (%#)', async fail => {
    request.mockImplementationOnce(fail)
    prefetchPublicPlaza(pinia)
    expect(apiClient.get).not.toHaveBeenCalled()
    expect(await getModelPlaza()).toEqual(fresh)
    expect(apiClient.get).toHaveBeenCalledOnce()
    prefetchPublicPlaza(pinia)
    expect(await getModelPlaza()).toEqual(catalog)
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('cancels slow speculation and preserves real page errors without replaying them', async () => {
    request.mockImplementationOnce((_url, options) => new Promise((_resolve, reject) => {
      options?.signal?.addEventListener('abort', () => reject(new Error('Timeout')))
    }))
    prefetchPublicPlaza(pinia)
    vi.advanceTimersByTime(5_000)
    expect(request.mock.calls[0][1]?.signal?.aborted).toBe(true)
    expect(apiClient.get).not.toHaveBeenCalled()
    vi.mocked(apiClient.get).mockRejectedValueOnce(new Error('Page failed'))
    await expect(getModelPlaza()).rejects.toThrow('Page failed')
    expect(apiClient.get).toHaveBeenCalledOnce()
    expect(request).toHaveBeenCalledOnce()
  })
})
