import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ChannelStatusV1View from '../ChannelStatusV1View.vue'

const mocks = vi.hoisted(() => ({ list: vi.fn(), status: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/channelMonitor', () => mocks)
vi.mock('@/api/client', () => ({ apiClient: { get: async () => ({ data: { items: [] } }) } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: mocks.showError }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh' } }),
}))

enableAutoUnmount(afterEach)
beforeEach(() => { vi.resetAllMocks() })
afterEach(() => { localStorage.clear() })

function render() {
  return mount(ChannelStatusV1View, {
    global: { stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      AutoRefreshButton: true, MonitorDetailDialog: true, MonitorCard: true,
    } },
  })
}

const healthy = { id: 1, primary_status: 'operational' }
const refresh = 'button[title="common.refresh"]'

describe('channel status summary', () => {
  it('shows no verdict while loading or after an empty response, including on the 30-day tab', async () => {
    mocks.list.mockResolvedValue({ items: [] })
    const wrapper = render()
    expect(wrapper.get(refresh).attributes('disabled')).toBeDefined()
    expect(wrapper.get(refresh).attributes('aria-busy')).toBe('true')
    expect(wrapper.text()).not.toContain('channelStatus.empty')
    expect(wrapper.text()).not.toContain('channelStatus.overall')
    await flushPromises()
    await wrapper.findAll('[role="tab"]')[2].trigger('click')
    expect(wrapper.get('[role="tab"][aria-selected="true"]').text()).toBe('channelStatus.windowTab.30d')
    expect(wrapper.get(refresh).attributes('aria-busy')).toBe('false')
    expect(wrapper.text()).toContain('channelStatus.empty.title')
    expect(wrapper.text()).not.toContain('channelStatus.overall')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(mocks.status).not.toHaveBeenCalled()
  })

  it('distinguishes failure from empty and recovers through the refresh button', async () => {
    mocks.list.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ items: [healthy] })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('channelStatus.loadError')
    expect(wrapper.text()).not.toContain('channelStatus.empty')
    expect(wrapper.text()).not.toContain('channelStatus.overall')
    await wrapper.get(refresh).trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('channelStatus.overall.operational')
  })

  it('keeps cached cards on refresh failure and clears the verdict when the list empties', async () => {
    mocks.list.mockResolvedValueOnce({ items: [healthy] })
      .mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ items: [] })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('channelStatus.overall.operational')
    await wrapper.get(refresh).trigger('click')
    await flushPromises()
    expect(wrapper.find('monitor-card-stub').exists()).toBe(true)
    expect(wrapper.text()).toContain('channelStatus.loadError')
    expect(wrapper.text()).not.toContain('channelStatus.overall')
    await wrapper.get(refresh).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('channelStatus.empty.title')
    expect(wrapper.text()).not.toContain('channelStatus.loadError')
    expect(wrapper.text()).not.toContain('channelStatus.overall')
  })

  it.each(['degraded', 'failed', 'error'])('keeps the degraded summary for a mixed list with %s', async (status) => {
    mocks.list.mockResolvedValue({ items: [healthy, { id: 2, primary_status: status }] })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('channelStatus.overall.degraded')
    expect(wrapper.findAll('monitor-card-stub')).toHaveLength(2)
  })
})
