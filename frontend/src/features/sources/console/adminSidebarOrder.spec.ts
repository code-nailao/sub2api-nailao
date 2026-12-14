import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAdminSettingsStore } from '@/stores/adminSettings'

const { getSettings } = vi.hoisted(() => ({ getSettings: vi.fn() }))
vi.mock('@/api', () => ({ adminAPI: {
  settings: { getSettings }, payment: { getConfig: async () => ({ data: { enabled: false } }) },
} }))

beforeEach(() => {
  setActivePinia(createPinia())
  getSettings.mockReset()
})
afterEach(() => { localStorage.clear() })

describe('admin sidebar settings', () => {
  it('loads admin-only preferences and accepts a local save and a subsequent server reset', async () => {
    const order = { sections: ['adminMore'], items: { adminMore: ['/custom/help'] } }
    const store = useAdminSettingsStore()
    getSettings.mockResolvedValueOnce({ admin_sidebar_order: order, user_sidebar_order: { sections: ['tools'] } })
    await store.fetch()
    expect(store.adminSidebarOrder).toEqual(order)
    const saved = { children: { '/admin/orders': ['/admin/orders/plans'] } }
    store.setAdminSidebarOrderLocal(saved)
    expect(store.adminSidebarOrder).toEqual(saved)
    getSettings.mockResolvedValueOnce({})
    await store.fetch(true)
    expect(store.adminSidebarOrder).toEqual({})
  })

  it('does not let an older in-flight fetch overwrite the locally confirmed order', async () => {
    const store = useAdminSettingsStore()
    getSettings.mockResolvedValue({ admin_sidebar_order: { sections: ['adminCore'] } })
    const request = store.fetch()
    const saved = { sections: ['adminResources'] }
    store.setAdminSidebarOrderLocal(saved)
    await request
    expect(store.adminSidebarOrder).toEqual(saved)
    expect(store.loaded).toBe(true)
  })
})
