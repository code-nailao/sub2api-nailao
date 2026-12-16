import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { routeLocationKey, START_LOCATION } from 'vue-router'
import OpsDashboardHeader from '../OpsDashboardHeader.vue'
import { opsAPI, type OpsDashboardOverview } from '@/api/admin/ops'

vi.mock('@/api', () => ({ adminAPI: { groups: { getAll: vi.fn().mockResolvedValue([]) } } }))
vi.mock('@/api/admin/ops', () => ({ opsAPI: { getRealtimeTrafficSummary: vi.fn().mockResolvedValue({ enabled: true, summary: null }) } }))
vi.mock('@/stores', () => ({ useAdminSettingsStore: () => ({ opsRealtimeMonitoringEnabled: true, setOpsRealtimeMonitoringEnabledLocal: vi.fn() }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => params ? `${key}:${JSON.stringify(params)}` : key })
}))

const overview = { tps: { avg: 242.7 } } as OpsDashboardOverview
function mountHeader(value = overview) {
  return mount(OpsDashboardHeader, {
    props: { overview: value, platform: '', groupId: null, timeRange: '1h', queryMode: 'auto', loading: false, lastUpdated: null },
    global: { provide: { [routeLocationKey]: START_LOCATION }, stubs: { HelpTooltip: true, BaseDialog: true, Icon: true } }
  })
}

describe('OpsDashboardHeader filters', () => {
  it('refreshes the overview and live counters once and hides the toolbar in fullscreen', async () => {
    const wrapper = mountHeader()
    await flushPromises()
    const traffic = vi.mocked(opsAPI.getRealtimeTrafficSummary)
    const previous = traffic.mock.calls.length
    const refresh = wrapper.get('button[aria-label="common.refresh"]')
    await refresh.trigger('click')
    await flushPromises()
    expect(wrapper.emitted('refresh')).toHaveLength(1)
    expect(traffic).toHaveBeenCalledTimes(previous + 1)
    await wrapper.setProps({ loading: true })
    expect(refresh.attributes('disabled')).toBeDefined()
    await wrapper.setProps({ fullscreen: true })
    expect(wrapper.find('button[aria-label="common.refresh"]').exists()).toBe(false)
    expect(wrapper.find('button[aria-label="admin.ops.settings.title"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('distinguishes platform and group in both visible defaults and accessible names', async () => {
    const wrapper = mountHeader()
    await flushPromises()
    const platform = wrapper.get('button[aria-label="admin.ops.errorLog.platform"]')
    const group = wrapper.get('button[aria-label="admin.ops.errorLog.group"]')
    expect(platform.text()).toBe('admin.accounts.allPlatforms')
    expect(group.text()).toBe('admin.accounts.allGroups')
    wrapper.unmount()
  })
})

describe('OpsDashboardHeader realtime traffic', () => {
  const traffic = (qps: number, tps: number) => ({
    enabled: true,
    summary: {
      window: '1min', start_time: '', end_time: '', platform: '',
      qps: { current: qps, peak: qps, avg: qps },
      tps: { current: tps, peak: tps, avg: tps }
    }
  })

  it('distinguishes pending values from zero and keeps the previous readings during refresh', async () => {
    const getTraffic = vi.mocked(opsAPI.getRealtimeTrafficSummary)
    getTraffic.mockResolvedValueOnce(traffic(0, 12.34))
    const wrapper = mountHeader()
    const qps = wrapper.get('[data-testid="realtime-qps-current"]')
    const tps = wrapper.get('[data-testid="realtime-tps-current"]')
    expect([qps.text(), tps.text()]).toEqual(['—', '—'])
    await flushPromises()
    expect([qps.text(), tps.text()]).toEqual(['0.0', '12.3'])

    let resolveRefresh!: (value: ReturnType<typeof traffic>) => void
    getTraffic.mockReturnValueOnce(new Promise(resolve => { resolveRefresh = resolve }))
    await wrapper.setProps({ autoRefreshEnabled: true, autoRefreshCountdown: 0 })
    await flushPromises()
    expect([qps.text(), tps.text()]).toEqual(['0.0', '12.3'])
    resolveRefresh(traffic(2.56, 0))
    await flushPromises()
    expect([qps.text(), tps.text()]).toEqual(['2.6', '0.0'])
    wrapper.unmount()
  })

  it.each([null, traffic(NaN, Infinity).summary])('shows unavailable readings for missing or invalid data: %s', async (summary) => {
    vi.mocked(opsAPI.getRealtimeTrafficSummary).mockResolvedValueOnce({ enabled: true, summary })
    const wrapper = mountHeader()
    await flushPromises()
    expect(wrapper.get('[data-testid="realtime-qps-current"]').text()).toBe('—')
    expect(wrapper.get('[data-testid="realtime-tps-current"]').text()).toBe('—')
    wrapper.unmount()
  })
})

describe('OpsDashboardHeader output TPS', () => {

  it('shows per-request P50, slower-tail percentiles and sample count separately from traffic TPS', async () => {
    const wrapper = mountHeader({ ...overview, output_tps: { p5: 2.35, p10: 3.7, p50: 55, avg: 277.75, sample_count: 4 } })
    await flushPromises()
    const card = wrapper.get('[data-testid="output-tps-card"]')
    expect(card.get('[data-testid="output-tps-p50"]').text()).toBe('55.0')
    expect(card.get('[data-testid="output-tps-p5"]').text()).toBe('2.4')
    expect(card.get('[data-testid="output-tps-p10"]').text()).toBe('3.7')
    expect(card.get('[data-testid="output-tps-avg"]').text()).toBe('277.8')
    expect(card.get('[data-testid="output-tps-samples"]').text()).toContain('4')
    expect(card.text()).toContain('tok/s (P50)')
    expect(card.text()).not.toContain('242.7')
    await wrapper.setProps({ fullscreen: true, overview: { ...overview, output_tps: { p5: 0.01, p10: 0.02, p50: 0.04, avg: 0.05, sample_count: 1 } } })
    expect(card.get('[data-testid="output-tps-p50"]').text()).toBe('0.0')
    expect(card.get('[data-testid="output-tps-samples"]').text()).toContain('1')
    wrapper.unmount()
  })

  it.each([undefined, null, { p5: null, p10: null, p50: null, avg: null, sample_count: 0 }])('shows missing output TPS as unavailable, not zero: %s', async (output_tps) => {
    const wrapper = mountHeader({ ...overview, output_tps })
    await flushPromises()
    for (const metric of ['p5', 'p10', 'p50', 'avg']) {
      expect(wrapper.get(`[data-testid="output-tps-${metric}"]`).text()).toBe('—')
    }
    expect(wrapper.get('[data-testid="output-tps-samples"]').text()).toContain(output_tps == null ? '—' : '0')
    wrapper.unmount()
  })

})
