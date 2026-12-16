import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { apiClient } from '@/api/client'
import { getModelPlaza } from '@/api/modelPlaza'
import { i18n } from '@/i18n'
import { ensureRouteLocale, preloadRouteLocale } from '@/i18n/scopes'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { PublicSettings, User } from '@/types'
import { useRoutePrefetch } from '../useRoutePrefetch'

vi.mock('@/i18n/scopes', async importOriginal => {
  const scopes = await importOriginal<typeof import('@/i18n/scopes')>()
  return { ...scopes, preloadRouteLocale: vi.fn(scopes.preloadRouteLocale) }
})
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<slot />' } }))

const initialLocale = i18n.global.locale.value
const request = vi.fn<typeof fetch>()
const catalog = { description: 'Public catalog', groups: [] }
const page = { render: () => null }
const loader = () => vi.fn(async () => page)
let prefetch: ReturnType<typeof useRoutePrefetch>
let pinia: ReturnType<typeof createPinia>

async function start(base = '', realView = false) {
  const plaza = loader()
  const keys = loader()
  const usage = loader()
  const admin = loader()
  const missing = loader()
  const router = createRouter({
    history: createMemoryHistory(base),
    routes: [
      { path: '/home', component: page, meta: { requiresAuth: false } },
      { path: '/model-plaza', meta: { requiresAuth: false }, component: realView
        ? () => import('@/features/sources/model-plaza/SourcesModelPlazaView.vue') : plaza },
      { path: '/dashboard', component: page },
      { path: '/keys', component: keys },
      { path: '/usage', component: usage },
      { path: '/purchase', component: loader(), meta: { requiresPayment: true } },
      { path: '/admin/settings', component: admin, meta: { requiresAdmin: true } },
      { path: '/alias', redirect: '/keys' },
      { path: '/:pathMatch(.*)*', name: 'NotFound', component: missing },
    ],
  })
  if (realView) router.beforeResolve(to => ensureRouteLocale(to.path))
  router.afterEach(to => {
    prefetch ??= useRoutePrefetch(router)
    prefetch.triggerPrefetch(to)
  })
  await router.push('/home')
  return { router, plaza, keys, usage, admin, missing }
}

function link(href = '/model-plaza?embedded=1#groups') {
  const anchor = document.createElement('a')
  anchor.href = href
  anchor.append(document.createElement('span'))
  document.body.append(anchor)
  return anchor
}

function fire(node: Element, type = 'pointerdown', options: MouseEventInit = {}) {
  const event = new MouseEvent(type, { bubbles: true, cancelable: true, ...options })
  node.dispatchEvent(event)
  expect(event.defaultPrevented).toBe(false)
}

function signIn() {
  const auth = useAuthStore()
  auth.token = 'fixture'
  auth.user = { role: 'user' } as User
}

beforeEach(() => {
  vi.useFakeTimers()
  pinia = createPinia()
  setActivePinia(pinia)
  const app = useAppStore()
  app.cachedPublicSettings = {
    model_plaza_enabled: true, model_plaza_require_auth: false, backend_mode_enabled: false,
    payment_enabled: true,
  } as PublicSettings
  app.publicSettingsLoaded = true
  i18n.global.locale.value = 'zh'
  vi.stubGlobal('fetch', request.mockReset().mockImplementation(async () => Response.json({ code: 0, data: catalog })))
  vi.spyOn(apiClient, 'get').mockResolvedValue({ data: { description: 'Page read', groups: [] } })
  vi.spyOn(apiClient, 'post').mockRejectedValue(new Error('Unexpected write'))
  vi.mocked(preloadRouteLocale).mockClear()
})

afterEach(() => {
  prefetch?.dispose()
  prefetch = undefined!
  document.body.replaceChildren()
  i18n.global.locale.value = initialLocale
  Reflect.deleteProperty(navigator, 'connection')
  setActivePinia(undefined)
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('navigation intent', () => {
  it('warms assets on hover, cancels a sweep and waits for a sustained hover before fetching data', async () => {
    const { plaza } = await start()
    const anchor = link()
    // Native pointerover reports -1 when no button changed.
    fire(anchor.firstElementChild!, 'pointerover', { button: -1 })
    await vi.advanceTimersByTimeAsync(64)
    expect(plaza).toHaveBeenCalledOnce()
    expect(preloadRouteLocale).toHaveBeenCalledWith('/model-plaza')
    fire(anchor, 'pointerout', { relatedTarget: document.body })
    await vi.advanceTimersByTimeAsync(100)
    expect(request).not.toHaveBeenCalled()

    fire(anchor, 'pointerover', { button: -1 })
    fire(anchor, 'pointerout', { relatedTarget: anchor.firstElementChild })
    fire(anchor.firstElementChild!, 'pointerover')
    await vi.advanceTimersByTimeAsync(65)
    expect(request).toHaveBeenCalledOnce()
    expect(preloadRouteLocale).toHaveBeenCalledOnce()
    expect(plaza).toHaveBeenCalledOnce()
  })

  it.each(['focusin', 'touchstart', 'pointerdown'])('joins %s with subsequent events across a history base', async type => {
    const { plaza } = await start('/console')
    const anchor = link('/console/model-plaza?embedded=1')
    fire(anchor, type)
    expect(request).toHaveBeenCalledOnce()
    fire(anchor)
    fire(anchor, 'focusin')
    await flushPromises()
    expect(request).toHaveBeenCalledOnce()
    expect(plaza).toHaveBeenCalledOnce()
    expect(preloadRouteLocale).toHaveBeenCalledOnce()
    expect(preloadRouteLocale).toHaveBeenCalledWith('/model-plaza')
  })

  it('skips external, browser-owned, modified, current, unknown and redirected links', async () => {
    const { missing, plaza } = await start('/console')
    const anchor = link('/console/model-plaza')
    fire(anchor, 'pointerdown', { button: 2 })
    fire(anchor, 'pointerdown', { ctrlKey: true })
    for (const [key, value] of [['target', '_blank'], ['download', ''], ['rel', 'external'], ['data-no-prefetch', '']]) {
      anchor.setAttribute(key, value)
      fire(anchor)
      anchor.removeAttribute(key)
    }
    for (const href of ['https://external.invalid/console/model-plaza', '#anchor', '/model-plaza',
      '/console/missing', '/console/home#other', '/console/alias', '/console/api/catalog']) fire(link(href))
    await flushPromises()
    expect(missing).not.toHaveBeenCalled()
    expect(plaza).not.toHaveBeenCalled()
    expect(preloadRouteLocale).not.toHaveBeenCalled()
    expect(request).not.toHaveBeenCalled()
  })

  it('uses only local permission checks and shares component loads with idle work, without speculative private reads', async () => {
    const { router, admin, keys, usage, plaza } = await start()
    const settings = vi.spyOn(useAppStore(), 'fetchPublicSettings')
    fire(link('/keys'))
    fire(link('/admin/settings'))
    await flushPromises()
    expect(preloadRouteLocale).not.toHaveBeenCalled()
    signIn()
    await router.push('/dashboard')
    for (const path of ['/admin/settings', '/keys', '/purchase', '/usage', '/model-plaza?embedded=1']) fire(link(path))
    await vi.advanceTimersByTimeAsync(1_100)
    expect(prefetch.prefetchedRoutes.value.has('/dashboard')).toBe(true)
    expect(admin).not.toHaveBeenCalled()
    expect(keys).toHaveBeenCalledOnce()
    expect(usage).toHaveBeenCalledOnce()
    expect(plaza).toHaveBeenCalledOnce()
    expect(preloadRouteLocale).toHaveBeenCalledTimes(4)
    expect(settings).not.toHaveBeenCalled()
    expect(request).not.toHaveBeenCalled()
    expect(apiClient.get).not.toHaveBeenCalled()
    expect(apiClient.post).not.toHaveBeenCalled()
    expect((await getModelPlaza()).description).toBe('Page read')
    expect(apiClient.get).toHaveBeenCalledOnce()
  })

  it('does not warm a disabled, private or backend-only plaza for guests', async () => {
    const { plaza } = await start()
    const settings = useAppStore().cachedPublicSettings!
    settings.model_plaza_enabled = false
    fire(link())
    settings.model_plaza_enabled = true
    settings.model_plaza_require_auth = true
    fire(link())
    settings.model_plaza_require_auth = false
    settings.backend_mode_enabled = true
    fire(link())
    await flushPromises()
    expect(plaza).not.toHaveBeenCalled()
    expect(preloadRouteLocale).not.toHaveBeenCalled()
    expect(request).not.toHaveBeenCalled()
  })

  it.each(['background', 'offline', 'saveData', '2g', 'slow-2g'])('rechecks %s before deferred work and blocks new intents', async mode => {
    const { router, keys, usage } = await start()
    signIn()
    await router.push('/dashboard')
    if (mode === 'background') vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    else if (mode === 'offline') vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    else Object.defineProperty(navigator, 'connection', { configurable: true, value: {
      saveData: mode === 'saveData', effectiveType: mode,
    } })
    fire(link('/keys'), 'pointerover')
    fire(link('/usage'), 'touchstart')
    await vi.advanceTimersByTimeAsync(2_500)
    expect(prefetch.prefetchedRoutes.value.size).toBe(0)
    useAuthStore().token = null
    useAuthStore().user = null
    fire(link(), 'focusin')
    await flushPromises()
    expect(keys).not.toHaveBeenCalled()
    expect(usage).not.toHaveBeenCalled()
    expect(preloadRouteLocale).not.toHaveBeenCalled()
    expect(request).not.toHaveBeenCalled()
  })

  it('recovers failed chunk and locale loads independently, including a later language switch', async () => {
    const { plaza } = await start()
    plaza.mockImplementationOnce(() => { throw new Error('Chunk missing') })
    vi.mocked(preloadRouteLocale).mockRejectedValueOnce(new Error('Locale unavailable'))
    const anchor = link()
    fire(anchor)
    await flushPromises()
    fire(anchor)
    await flushPromises()
    i18n.global.locale.value = 'en'
    fire(anchor)
    await flushPromises()
    expect(plaza).toHaveBeenCalledTimes(2)
    expect(preloadRouteLocale).toHaveBeenCalledTimes(3)
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('invalidates on session, settings and storage changes, even when the original state is restored', async () => {
    await start()
    const anchor = link()
    fire(anchor)
    signIn()
    useAuthStore().token = null
    useAuthStore().user = null
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(true)
    fire(anchor)
    const settings = useAppStore().cachedPublicSettings!
    settings.model_plaza_enabled = false
    settings.model_plaza_enabled = true
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(true)
    fire(anchor)
    window.dispatchEvent(new Event('storage'))
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(true)
    expect(request).toHaveBeenCalledTimes(3)
    expect((await getModelPlaza()).description).toBe('Page read')
  })

  it('cancels delayed hover on backgrounding and drops listeners and pending reads on disposal', async () => {
    await start()
    const anchor = link()
    fire(anchor, 'pointerover')
    const visible = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    visible.mockReturnValue('visible')
    await vi.advanceTimersByTimeAsync(100)
    expect(request).not.toHaveBeenCalled()
    fire(anchor)
    prefetch.dispose()
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(true)
    fire(anchor)
    expect(request).toHaveBeenCalledOnce()
  })

  it('aborts only unclaimed reads when a tab is hidden', async () => {
    await start()
    const anchor = link()
    fire(anchor)
    const visible = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(true)
    visible.mockReturnValue('visible')
    fire(anchor)
    const pageRead = getModelPlaza()
    visible.mockReturnValue('hidden')
    document.dispatchEvent(new Event('visibilitychange'))
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(false)
    expect(await pageRead).toEqual(catalog)
    expect(apiClient.get).not.toHaveBeenCalled()
  })

  it('hands a pending anonymous GET to the actual model plaza view and tears down with the router', async () => {
    vi.useRealTimers()
    const { router } = await start('', true)
    const wrapper = mount(RouterView, { global: { plugins: [pinia, router, i18n] } })
    let finish!: (value: Response) => void
    request.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    fire(link())
    await vi.mocked(preloadRouteLocale).mock.results[0].value
    expect(i18n.global.te('modelPlaza.title')).toBe(false)
    await router.push('/model-plaza?embedded=1')
    await flushPromises()
    expect(i18n.global.te('modelPlaza.title')).toBe(true)
    expect(wrapper.text()).toContain(i18n.global.t('modelPlaza.title'))
    expect(wrapper.find('[role="status"]').exists()).toBe(true)
    finish(Response.json({ code: 0, data: catalog }))
    await flushPromises()
    expect(wrapper.text()).toContain(catalog.description)
    expect(apiClient.get).not.toHaveBeenCalled()
    expect(request).toHaveBeenCalledOnce()
    wrapper.unmount()
    expect(request.mock.lastCall?.[1]?.signal?.aborted).toBe(true)
    fire(link())
    expect(request).toHaveBeenCalledOnce()
  })
})
