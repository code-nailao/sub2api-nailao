import { afterEach, describe, expect, it, vi } from 'vitest'
import { recoverPreloadError, trackPreloadError } from '../assetRecovery'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  sessionStorage.removeItem('chunk_reload_attempted')
})

describe('asset recovery', () => {
  it('does not interrupt a page for speculative loads and shares the router reload guard', () => {
    const failure = new Error('Importing a module script failed')
    const event = Object.assign(new Event('vite:preloadError', { cancelable: true }), { payload: failure })
    const reload = vi.fn()
    trackPreloadError(event)
    expect(event.defaultPrevented).toBe(false)
    expect(sessionStorage.getItem('chunk_reload_attempted')).toBeNull()
    expect(recoverPreloadError(new Error('form error'), reload)).toBe(false)
    expect(recoverPreloadError(failure, reload)).toBe(true)
    vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(recoverPreloadError(new Error('Loading chunk failed'), reload)).toBe(false)
    expect(reload).toHaveBeenCalledOnce()
  })

  it('does not loop when session storage is unavailable', () => {
    const reload = vi.fn()
    vi.stubGlobal('sessionStorage', { getItem: () => null, setItem: () => { throw new Error('unavailable') } })
    expect(recoverPreloadError(new Error('Unable to preload CSS'), reload)).toBe(false)
    expect(reload).not.toHaveBeenCalled()
  })
})
