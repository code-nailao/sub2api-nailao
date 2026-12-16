import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const currentRoute = vi.hoisted(() => ({
  value: { path: '/login', name: 'Login', params: {}, meta: { titleKey: 'home.login' } }
}))

vi.mock('@/router', () => ({ default: { currentRoute } }))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ siteName: 'Example', cachedPublicSettings: { subscription_enabled: false } })
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAdmin: false }) }))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({ customMenuItems: [] }) }))

function usePage(path: string, name: string, titleKey: string) {
  currentRoute.value = { path, name, params: {}, meta: { titleKey } }
}

function pauseImport() {
  let start!: () => void
  let release!: () => void
  const started = new Promise<void>(resolve => { start = resolve })
  const waiting = new Promise<void>(resolve => { release = resolve })
  return {
    started,
    release,
    load: async (original: () => Promise<unknown>) => {
      start()
      await waiting
      return original()
    }
  }
}

async function setup() {
  const api = await import('../index')
  const routes = await import('../scopes')
  return { ...api, ...routes }
}

beforeEach(() => {
  vi.resetModules()
  localStorage.setItem('sub2api_locale', 'en')
  document.documentElement.lang = ''
  document.title = ''
  usePage('/login', 'Login', 'home.login')
})

afterEach(() => {
  vi.doUnmock('../locales/en')
  vi.doUnmock('../locales/en/admin/accounts')
  vi.doUnmock('../locales/en/admin/ops')
  vi.doUnmock('../locales/en/admin/settings')
  vi.doUnmock('../locales/en/core')
  vi.doUnmock('../locales/en/keys')
  vi.doUnmock('../locales/zh/keys')
  vi.restoreAllMocks()
})

describe('locale loading races', () => {
  it('does not import the full index or large admin modules for the public and user paths', async () => {
    const forbidden = vi.fn(() => { throw new Error('Unexpected full or admin import') })
    vi.doMock('../locales/en', forbidden)
    vi.doMock('../locales/en/admin/accounts', forbidden)
    vi.doMock('../locales/en/admin/ops', forbidden)
    vi.doMock('../locales/en/admin/settings', forbidden)
    const { initI18n, ensureRouteLocale, preloadRouteLocale } = await setup()
    await Promise.all([initI18n(), ensureRouteLocale('/login')])
    await preloadRouteLocale('/model-plaza?embedded=1')
    for (const path of ['/dashboard', '/keys', '/usage', '/purchase', '/monitor', '/orders', '/profile']) {
      await ensureRouteLocale(path)
    }
    expect(forbidden).not.toHaveBeenCalled()
  })

  it('waits for core on a direct route and rechecks the locale if bootstrap finishes late', async () => {
    const pending = pauseImport()
    vi.doMock('../locales/en/core', pending.load)
    const { i18n, initI18n, ensureRouteLocale, setLocale } = await setup()
    const boot = initI18n()
    const entered = vi.fn()
    const navigation = ensureRouteLocale('/keys').then(entered)
    await pending.started
    await vi.waitFor(() => expect(i18n.global.te('keys.title', 'en')).toBe(true))
    expect(entered).not.toHaveBeenCalled()
    await setLocale('zh')
    pending.release()
    await Promise.all([boot, navigation])
    expect(entered).toHaveBeenCalledOnce()
    expect(document.documentElement.lang).toBe('zh')
    expect(i18n.global.te('common.loading', 'zh')).toBe(true)
    expect(i18n.global.te('keys.title', 'zh')).toBe(true)
  })

  it('shares imports and installs once even when prefetch, bootstrap and guards overlap', async () => {
    const { i18n, initI18n, ensureRouteLocale, preloadRouteLocale } = await setup()
    const merge = vi.spyOn(i18n.global, 'mergeLocaleMessage')
    await Promise.all([preloadRouteLocale('/keys'), initI18n(), ensureRouteLocale('/keys'), ensureRouteLocale('/keys')])
    expect(merge.mock.calls.filter(([, part]) => 'common' in part)).toHaveLength(1)
    expect(merge.mock.calls.filter(([, part]) => 'keys' in part && 'title' in part.keys)).toHaveLength(1)
  })

  it('keeps prefetch and late cancelled navigations out of the next language', async () => {
    const pending = pauseImport()
    vi.doMock('../locales/en/keys', pending.load)
    const { i18n, ensureRouteLocale, preloadRouteLocale, setLocale } = await setup()
    const first = ensureRouteLocale('/keys')
    await pending.started
    await ensureRouteLocale('/purchase')
    usePage('/purchase', 'PurchaseSubscription', 'nav.buySubscription')
    await preloadRouteLocale('/admin/accounts')
    expect(i18n.global.te('admin.accounts.title', 'en')).toBe(false)
    pending.release()
    await first
    await setLocale('zh')
    expect(i18n.global.te('keys.title', 'zh')).toBe(false)
    expect(i18n.global.te('admin.accounts.title', 'zh')).toBe(false)
    expect(i18n.global.te('purchase.rechargeDescription', 'zh')).toBe(true)
    expect(document.title).toBe(i18n.global.t('nav.recharge') + ' - Example')
  })

  it('does not restart a cancelled route in the newly selected language', async () => {
    const pending = pauseImport()
    vi.doMock('../locales/en/keys', pending.load)
    const { i18n, ensureRouteLocale, setLocale } = await setup()
    const cancelled = ensureRouteLocale('/keys')
    await pending.started
    await ensureRouteLocale('/login')
    await setLocale('zh')
    pending.release()
    await cancelled
    expect(i18n.global.te('keys.title', 'zh')).toBe(false)
    expect(document.title).toBe(i18n.global.t('home.login') + ' - Example')
  })

  it('loads both the mounted page and a newly ready guard before changing languages', async () => {
    const pending = pauseImport()
    vi.doMock('../locales/zh/keys', pending.load)
    const { i18n, ensureRouteLocale, initI18n, setLocale, getLocale } = await setup()
    usePage('/keys', 'Keys', 'keys.title')
    await Promise.all([initI18n(), ensureRouteLocale('/keys')])
    const switching = setLocale('zh')
    await pending.started
    await ensureRouteLocale('/admin/settings')
    expect(getLocale()).toBe('en')
    expect(document.documentElement.lang).toBe('en')
    expect(localStorage.getItem('sub2api_locale')).toBe('en')
    pending.release()
    await switching
    expect(getLocale()).toBe('zh')
    expect(i18n.global.te('keys.title', 'zh')).toBe(true)
    expect(i18n.global.te('admin.settings.title', 'zh')).toBe(true)
    expect(document.title).toBe(i18n.global.t('keys.title') + ' - Example')
  })

  it('ignores an older language request even when the new choice is the current language', async () => {
    const pending = pauseImport()
    vi.doMock('../locales/zh/keys', pending.load)
    const { ensureRouteLocale, setLocale, getLocale, i18n } = await setup()
    usePage('/keys', 'Keys', 'keys.title')
    await ensureRouteLocale('/keys')
    const first = setLocale('zh')
    await pending.started
    await setLocale('en')
    pending.release()
    await first
    await setLocale('unsupported')
    expect(getLocale()).toBe('en')
    expect(localStorage.getItem('sub2api_locale')).toBe('en')
    expect(document.documentElement.lang).toBe('en')
    expect(document.title).toBe(i18n.global.t('keys.title') + ' - Example')
  })

  it('leaves the current page and language intact when the new dictionary fails', async () => {
    vi.doMock('../locales/zh/keys', () => { throw new Error('Unavailable') })
    const { i18n, getLocale, ensureRouteLocale, setLocale, initI18n } = await setup()
    usePage('/keys', 'Keys', 'keys.title')
    await Promise.all([initI18n(), ensureRouteLocale('/keys')])
    const title = i18n.global.t('keys.title') + ' - Example'
    document.title = title
    await expect(setLocale('zh')).rejects.toThrow()
    expect(getLocale()).toBe('en')
    expect(document.documentElement.lang).toBe('en')
    expect(localStorage.getItem('sub2api_locale')).toBe('en')
    expect(document.title).toBe(title)
    vi.doUnmock('../locales/zh/keys')
    await setLocale('zh')
    expect(getLocale()).toBe('zh')
  })

  it('propagates import errors and allows navigation to retry a failed prefetch', async () => {
    vi.doMock('../locales/en/keys', () => { throw new Error('Unavailable') })
    const { i18n, ensureRouteLocale, preloadRouteLocale } = await setup()
    await expect(preloadRouteLocale('/keys')).rejects.toThrow()
    expect(i18n.global.te('keys.title')).toBe(false)
    vi.doUnmock('../locales/en/keys')
    await ensureRouteLocale('/keys')
    expect(i18n.global.te('keys.title')).toBe(true)
  })
})
