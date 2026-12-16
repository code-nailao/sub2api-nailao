import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useAdminSettingsStore } from '../adminSettings'

const mocks = vi.hoisted(() => ({ getSettings: vi.fn(), getConfig: vi.fn() }))
vi.mock('@/api', () => ({ adminAPI: { settings: { getSettings: mocks.getSettings }, payment: { getConfig: mocks.getConfig } } }))
beforeEach(() => {
  vi.clearAllMocks()
  localStorage.clear()
  setActivePinia(createPinia())
  mocks.getSettings.mockResolvedValue({ ops_monitoring_enabled: true, custom_menu_items: [{ id: 'custom', title: 'Custom' }] })
  mocks.getConfig.mockResolvedValue({ data: { enabled: true } })
  vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => { vi.restoreAllMocks(); localStorage.clear() })

describe('admin settings fetch retry', () => {
  it.each(['settings', 'payment'])('retries a failed initial %s request without forcing a refresh', async (source) => {
    const request = source === 'settings' ? mocks.getSettings : mocks.getConfig
    request.mockRejectedValueOnce(new Error('Temporarily unavailable'))
    const store = useAdminSettingsStore()
    await store.fetch()
    expect(store.loaded).toBe(false)
    expect(store.loading).toBe(false)
    await store.fetch()
    expect(mocks.getSettings).toHaveBeenCalledTimes(2)
    expect(mocks.getConfig).toHaveBeenCalledTimes(2)
    expect(store.loaded).toBe(true)
    expect(store.paymentEnabled).toBe(true)
    expect(store.customMenuItems).toEqual([{ id: 'custom', title: 'Custom' }])
  })

  it('keeps cached values visible when the initial request fails', async () => {
    localStorage.setItem('ops_monitoring_enabled_cached', 'false')
    localStorage.setItem('payment_enabled_cached', 'true')
    mocks.getSettings.mockRejectedValueOnce(new Error('Offline'))
    const store = useAdminSettingsStore()
    await store.fetch()
    expect(store.opsMonitoringEnabled).toBe(false)
    expect(store.paymentEnabled).toBe(true)
    expect(localStorage.getItem('payment_enabled_cached')).toBe('true')
  })

  it('still reuses successfully loaded settings', async () => {
    const store = useAdminSettingsStore()
    await store.fetch()
    await store.fetch()
    expect(mocks.getSettings).toHaveBeenCalledTimes(1)
    expect(mocks.getConfig).toHaveBeenCalledTimes(1)
  })
})

describe('admin settings across identities', () => {
  it('clears admin menus, order and cached flags without clearing unrelated preferences', async () => {
    const store = useAdminSettingsStore()
    await store.fetch()
    store.setAdminSidebarOrderLocal({ sections: ['adminCore'] })
    store.setOpsMonitoringEnabledLocal(false)
    store.setOpsRealtimeMonitoringEnabledLocal(false)
    store.setOpsQueryModeDefaultLocal('raw')
    localStorage.setItem('theme', 'light')
    store.reset()
    expect(store.loaded).toBe(false)
    expect(store.loading).toBe(false)
    expect(store.customMenuItems).toEqual([])
    expect(store.adminSidebarOrder).toEqual({})
    expect(store.opsMonitoringEnabled).toBe(true)
    expect(store.opsRealtimeMonitoringEnabled).toBe(true)
    expect(store.opsQueryModeDefault).toBe('auto')
    expect(store.paymentEnabled).toBe(false)
    expect(localStorage.getItem('theme')).toBe('light')
    expect(localStorage.getItem('ops_monitoring_enabled_cached')).toBeNull()
    expect(localStorage.getItem('payment_enabled_cached')).toBeNull()
    await store.fetch()
    expect(mocks.getSettings).toHaveBeenCalledTimes(2)
  })

  it.each(['success', 'failure'])('ignores an old %s while the next admin is still loading', async outcome => {
    let finish!: () => void
    mocks.getConfig.mockReturnValueOnce(new Promise((resolve, reject) => {
      finish = () => outcome === 'success' ? resolve({ data: { enabled: true } }) : reject(new Error('stale'))
    }))
    const store = useAdminSettingsStore()
    const old = store.fetch()
    store.reset()
    let complete!: () => void
    mocks.getSettings.mockReturnValueOnce(new Promise(resolve => {
      complete = () => resolve({ custom_menu_items: [{ id: 'current' }] })
    }))
    const current = store.fetch()
    finish()
    await old
    expect(store.loading).toBe(true)
    expect(store.loaded).toBe(false)
    expect(store.customMenuItems).toEqual([])
    expect(localStorage.getItem('payment_enabled_cached')).toBeNull()
    expect(console.error).not.toHaveBeenCalled()
    complete()
    await current
    expect(store.loading).toBe(false)
    expect(store.customMenuItems).toEqual([{ id: 'current' }])
  })
})
