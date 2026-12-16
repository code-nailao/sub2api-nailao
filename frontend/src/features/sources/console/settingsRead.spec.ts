import { afterEach, describe, expect, it, vi } from 'vitest'
import { inject, defineComponent, onMounted, h } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { provideSettingsReader, settingsReaderKey } from './settingsRead'

enableAutoUnmount(afterEach)
const api = vi.hoisted(() => ({ getSettings: vi.fn(), getConfig: vi.fn() }))
vi.mock('@/api', () => ({ adminAPI: { settings: api, payment: api } }))
afterEach(() => { vi.resetAllMocks() })

// Mirrors AppSidebar setup followed by the parent page's mounted hook.
function coldPage() {
  const sidebar = defineComponent({
    setup() {
      const store = useAdminSettingsStore()
      void store.fetch(false, inject(settingsReaderKey, undefined))
      return () => h('aside', String(store.opsMonitoringEnabled))
    },
  })
  return mount(defineComponent({
    setup() {
      const read = provideSettingsReader(api.getSettings)
      onMounted(read)
      return { read }
    },
    render: () => h(sidebar),
  }), { global: { plugins: [createPinia()] } })
}

describe('settings page cold reads', () => {
  it('shares a pending request within the page but not its result or another session', async () => {
    api.getSettings.mockResolvedValue({ ops_monitoring_enabled: false })
    api.getConfig.mockResolvedValue({ data: { enabled: true } })
    const first = coldPage()
    expect(api.getSettings).toHaveBeenCalledTimes(1)
    const second = coldPage()
    await flushPromises()
    expect(api.getSettings).toHaveBeenCalledTimes(2)
    expect(first.text()).toBe('false')
    expect(second.text()).toBe('false')
    await first.vm.read()
    expect(api.getSettings).toHaveBeenCalledTimes(3)
  })

  it('releases a failed read so the retry can recover', async () => {
    const read = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue({})
    const view = mount(defineComponent({
      setup: () => ({ retry: provideSettingsReader(read) }),
      render: () => null,
    }))
    const first = view.vm.retry()
    expect(view.vm.retry()).toBe(first)
    await expect(first).rejects.toThrow('offline')
    await expect(view.vm.retry()).resolves.toEqual({})
    expect(read).toHaveBeenCalledTimes(2)
  })
})
