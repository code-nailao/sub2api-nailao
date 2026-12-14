import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { reactive } from 'vue'
import { createAppearance, SITE_THEME_KEY, type SiteAppearance } from '../../../../../extensions/sources-brand/appearance'
import { bindAccountAppearance } from '../accountAppearance'
import { appearanceSaveFailed } from '../useAppearance'

const { get, put } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, put } }))
const saved = (color = '', mode = '', configured = true) => ({ data: { color, mode, configured } })
const empty = saved('', '', false)
const endpoint = '/user/appearance'
let theme: ReturnType<typeof createAppearance>
let stop: () => void

function begin(id?: number, settings: SiteAppearance = {}, admin = false) {
  const auth = reactive({ user: id ? { id } : null, isAuthenticated: !!id, isAdmin: admin })
  const app = reactive({ cachedPublicSettings: settings })
  theme = createAppearance(window)
  stop = bindAccountAppearance(auth as Parameters<typeof bindAccountAppearance>[0],
    app as Parameters<typeof bindAccountAppearance>[1], window, theme)
  return { auth, app }
}

beforeEach(() => {
  localStorage.clear()
  get.mockReset().mockResolvedValue(empty)
  put.mockReset()
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.stubGlobal('matchMedia', () => ({ matches: false }))
})
afterEach(() => {
  stop?.()
  theme?.dispose()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('account appearance', () => {
  it('keeps guest choices local, and does not generate writes from reads or storage notifications', async () => {
    begin()
    theme.setColor('teal')
    theme.setMode('light')
    window.dispatchEvent(new StorageEvent('storage', { key: 'theme' }))
    document.dispatchEvent(new Event('visibilitychange'))
    expect(theme.choice).toEqual({ color: 'teal', mode: 'light' })
    expect(get).not.toHaveBeenCalled()
    expect(put).not.toHaveBeenCalled()
  })

  it('adopts valid legacy choices only on the first edit and tolerates a damaged site cache', async () => {
    localStorage.setItem(SITE_THEME_KEY, '{')
    localStorage.setItem('theme-color', 'orange')
    begin(1)
    await flushPromises()
    expect(theme.state.color).toBe('orange')
    expect(put).not.toHaveBeenCalled()
    put.mockResolvedValue(saved('orange', 'system'))
    theme.setMode('system')
    await flushPromises()
    expect(put).toHaveBeenCalledWith(endpoint, { color: 'orange', mode: 'system' }, expect.anything())
  })

  it('leaves an unrelated field untouched on the first write and uses the merged response', async () => {
    begin(1)
    await flushPromises()
    put.mockResolvedValue(saved('teal', 'dark'))
    theme.setColor('teal')
    await flushPromises()
    expect(put.mock.calls[0][1]).toEqual({ color: 'teal' })
    expect(theme.state).toMatchObject({ color: 'teal', mode: 'dark', isDark: true })
  })

  it('applies an explicit cloud reset over stale browser choices and keeps inheriting future defaults', async () => {
    localStorage.setItem('theme-color', 'teal')
    localStorage.setItem('theme', 'light')
    get.mockResolvedValue(saved())
    const { app } = begin(1, { console_theme_color: 'ink', console_theme_mode: 'dark' })
    await flushPromises()
    expect(theme.state).toMatchObject({ color: 'ink', mode: 'dark', hasOverrides: false })
    expect(localStorage.getItem('theme')).toBeNull()
    expect(localStorage.getItem('theme-color')).toBeNull()
    app.cachedPublicSettings = { console_theme_color: 'red' }
    await flushPromises()
    expect(theme.state.color).toBe('red')
    expect(put).not.toHaveBeenCalled()
  })

  it('honors explicit system mode on this device, then clears both overrides on reset', async () => {
    get.mockResolvedValue(saved('teal', 'system'))
    begin(1, { console_theme_mode: 'dark' })
    await flushPromises()
    expect(theme.state).toMatchObject({ color: 'teal', mode: 'system', isDark: false })
    expect(localStorage.getItem('sources:personal-appearance')).toBe('system')
    put.mockResolvedValue(saved())
    theme.reset()
    await flushPromises()
    expect(put.mock.calls[0][1]).toEqual({ color: '', mode: '' })
    expect(theme.state).toMatchObject({ mode: 'dark', hasOverrides: false })
    expect(localStorage.getItem('sources:personal-appearance')).toBeNull()
  })

  it('applies a site neutral independently of personal color changes without sending it to the account', async () => {
    get.mockResolvedValue(saved('ink'))
    const { app } = begin(1, { console_theme_neutral: 'cool' })
    await flushPromises()
    expect(document.documentElement.dataset.themeNeutral).toBe('cool')
    app.cachedPublicSettings = { console_theme_neutral: 'warm' }
    await flushPromises()
    expect(theme.state.color).toBe('ink')
    expect(document.documentElement.dataset.themeNeutral).toBe('warm')
    expect(put).not.toHaveBeenCalled()
    put.mockResolvedValue(saved('teal'))
    theme.setColor('teal')
    await flushPromises()
    expect(put.mock.calls[0][1]).toEqual({ color: 'teal' })
    expect(document.documentElement.dataset.themeNeutral).toBe('warm')
  })

  it('aborts an old account read, ignores its late response and clears personal choices at logout', async () => {
    let finish!: (value: ReturnType<typeof saved>) => void
    get.mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValueOnce(saved('teal', 'light'))
    const { auth } = begin(1)
    auth.user = { id: 2 }
    await flushPromises()
    expect(get.mock.calls[0][1].signal.aborted).toBe(true)
    finish(saved('orange', 'dark'))
    await flushPromises()
    expect(theme.choice).toEqual({ color: 'teal', mode: 'light' })
    auth.isAuthenticated = false
    await flushPromises()
    expect(theme.state.hasOverrides).toBe(false)
    expect(localStorage.getItem('sources:appearance-owner')).toBeNull()
  })

  it('does not submit edits from a stale tab after an account switch', async () => {
    begin(1)
    await flushPromises()
    localStorage.setItem('auth_user', JSON.stringify({ id: 2 }))
    theme.setMode('dark')
    expect(put).not.toHaveBeenCalled()
  })

  it('serializes rapid edits, discards stale reads and never flashes the intermediate result', async () => {
    let read!: (value: ReturnType<typeof saved>) => void
    let first!: (value: ReturnType<typeof saved>) => void
    get.mockReturnValueOnce(new Promise(resolve => { read = resolve }))
    put.mockReturnValueOnce(new Promise(resolve => { first = resolve })).mockResolvedValueOnce(saved('ink', 'dark'))
    begin(1)
    theme.setColor('teal')
    read(saved('orange', 'light'))
    await flushPromises()
    expect(theme.state.color).toBe('teal')
    theme.setColor('ink')
    theme.setMode('dark')
    expect(put).toHaveBeenCalledTimes(1)
    const values: string[] = []
    theme.subscribe(v => values.push(v.color))
    first(saved('teal', 'light'))
    await flushPromises()
    expect(put.mock.calls.map(call => call[1])).toEqual([{ color: 'teal' }, { color: 'ink', mode: 'dark' }])
    expect(values.every(color => color === 'ink')).toBe(true)
  })

  it('saves edits queued during a failed request without waiting for another user action', async () => {
    get.mockResolvedValue(saved())
    put.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(saved('ink', 'dark'))
    begin(1)
    await flushPromises()
    theme.setColor('ink')
    theme.setMode('dark')
    await flushPromises()
    expect(put.mock.calls[1][1]).toEqual({ color: 'ink', mode: 'dark' })
    expect(appearanceSaveFailed.value).toBe(false)
  })

  it('retries after reconnect, refreshes a remote edit on foreground and stops listening on teardown', async () => {
    put.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(saved('ink'))
    begin(1)
    await flushPromises()
    theme.setColor('ink')
    await flushPromises()
    expect(put).toHaveBeenCalledTimes(1)
    expect(appearanceSaveFailed.value).toBe(true)
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(put).toHaveBeenCalledTimes(2)
    expect(appearanceSaveFailed.value).toBe(false)
    get.mockResolvedValue(saved('teal'))
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(theme.state.color).toBe('teal')
    stop()
    window.dispatchEvent(new Event('online'))
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('enforces policy without deleting a stored choice or persisting administrator privileges', async () => {
    get.mockResolvedValue(saved('red', 'light'))
    const policy = { console_theme_color: 'ink', console_theme_neutral: 'warm', console_theme_mode: 'dark', console_theme_customizable: false }
    const { auth, app } = begin(1, policy)
    await flushPromises()
    expect(theme.state).toMatchObject({ color: 'ink', neutral: 'warm', mode: 'dark', customizable: false })
    theme.setMode('system')
    expect(theme.setColor('orange')).toBe(false)
    expect(put).not.toHaveBeenCalled()
    auth.isAdmin = true
    await flushPromises()
    expect(JSON.parse(localStorage.getItem(SITE_THEME_KEY)!)).toEqual(policy)
    window.dispatchEvent(new Event('pageshow'))
    expect(theme.state).toMatchObject({ color: 'red', mode: 'light', customizable: true })
    auth.isAdmin = false
    await flushPromises()
    localStorage.setItem(SITE_THEME_KEY, '{}')
    window.dispatchEvent(new StorageEvent('storage', { key: SITE_THEME_KEY }))
    expect(theme.state.customizable).toBe(false)
    app.cachedPublicSettings = { ...policy, console_theme_customizable: true }
    await flushPromises()
    expect(theme.state).toMatchObject({ color: 'red', mode: 'light' })
  })
})
