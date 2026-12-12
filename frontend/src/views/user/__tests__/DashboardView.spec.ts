import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, nextTick, ref } from 'vue'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import { Line } from 'vue-chartjs'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import { appearance, resolvePalette } from '@/features/sources/useAppearance'
import DashboardView from '../DashboardView.vue'

const { api, auth, quotas, batch } = vi.hoisted(() => ({
  api: { getDashboardStats: vi.fn(), getDashboardSnapshotV2: vi.fn(), query: vi.fn() },
  auth: { user: { balance: 0 }, isSimpleMode: false, refreshUser: vi.fn() },
  quotas: vi.fn(),
  batch: { allowed: false, refresh: vi.fn() },
}))
vi.mock('@/api/usage', () => ({ usageAPI: api }))
vi.mock('@/api/user', () => ({ getMyPlatformQuotas: quotas }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: computed(() => batch.allowed), refreshBatchImageAccess: batch.refresh }),
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: ref('zh') }),
}))
vi.mock('vue-chartjs', () => ({ Line: { props: ['data', 'options'], template: '<canvas />' } }))

enableAutoUnmount(afterEach)

const summary = { total_api_keys: 12, by_platform: [] }
const snapshot = {
  trend: [{ date: '2025-02-02', actual_cost: 0.4, cost: 3, requests: 11, total_tokens: 600, input_tokens: 300, output_tokens: 115, cache_creation_tokens: 35, cache_read_tokens: 150 }],
  models: [
    { model: 'alpha', actual_cost: 0, cost: 2, requests: 3, total_tokens: 400, input_tokens: 250, output_tokens: 30, cache_creation_tokens: 20, cache_read_tokens: 100 },
    { model: 'beta', actual_cost: 0.1, cost: 0.5, requests: 7, total_tokens: 150, input_tokens: 25, output_tokens: 80, cache_creation_tokens: 5, cache_read_tokens: 40 },
    { model: 'gamma', actual_cost: 0.3, cost: 0.5, requests: 1, total_tokens: 50, input_tokens: 25, output_tokens: 5, cache_creation_tokens: 10, cache_read_tokens: 10 },
  ],
}
const call = { id: 1, model: 'recent', created_at: '2025-02-02T12:00:00Z', actual_cost: 0.1, total_cost: 0.5, input_tokens: 5, output_tokens: 2 }
const fresh = { items: [call] }
const quotaResult = { platform_quotas: [{ platform: 'sample', weekly_limit_usd: 0 }] }
const refresh = '[aria-label="common.refresh"]'
const disclosure = '[aria-controls="dashboard-platforms"]'
const metricButtons = '[aria-label="dashboard.metric"] button'
const tokenLegend = '[aria-label="dashboard.tokenDetails"] button'

function deferred() {
  let resolve!: (value: unknown) => void
  let reject!: (error: Error) => void
  const promise = new Promise((ok, fail) => { resolve = ok; reject = fail })
  return { promise, resolve, reject }
}

function render() {
  return mount(DashboardView, {
    global: { stubs: { AppLayout: { template: '<main><slot /></main>' }, RouterLink: RouterLinkStub } },
  })
}

async function selectPreset(view: VueWrapper, preset: string) {
  await view.get('.date-picker-trigger').trigger('click')
  await view.findAll('.date-picker-preset').find(button => button.text() === preset)!.trigger('click')
  await view.get('.date-picker-apply').trigger('click')
  await flushPromises()
}

beforeEach(() => {
  vi.resetAllMocks()
  auth.isSimpleMode = false
  batch.allowed = false
  api.getDashboardStats.mockResolvedValue(summary)
  api.getDashboardSnapshotV2.mockResolvedValue(snapshot)
  api.query.mockResolvedValue(fresh)
  quotas.mockResolvedValue(quotaResult)
})

describe('用户仪表盘', () => {
  it('首屏概览保留两排占位，图表、最近调用和快捷操作独立加载', async () => {
    const pending = deferred()
    api.getDashboardStats.mockReturnValueOnce(pending.promise)
    batch.allowed = true
    const view = render()
    await flushPromises()
    expect(view.getComponent(UserDashboardStats).findAll('[aria-hidden="true"]').map(row => row.findAll('.card').length)).toEqual([4, 4])
    expect(view.findComponent(Line).exists()).toBe(true)
    expect(view.get('ul').text()).toContain(call.model)
    expect(view.get('nav').findAllComponents(RouterLinkStub).map(link => link.props('to')))
      .toEqual(['/keys', '/usage', '/batch-image', '/redeem'])
    pending.resolve(summary)
    await flushPromises()
    expect(view.getComponent(UserDashboardStats).findAll('.card')).toHaveLength(8)
    expect(view.get(disclosure).attributes('aria-expanded')).toBe('false')
    expect(quotas).not.toHaveBeenCalled()
  })

  it('总用量默认取总 Token，明细联动排行，最后一项消费按实际扣费排列', async () => {
    const view = render()
    await flushPromises()
    const buttons = view.findAll(metricButtons)
    const chart = view.getComponent(Line)
    const series = () => chart.props('data').datasets
    const percentAxis = () => chart.props('options').scales.yPercent
    const top = () => view.get('ol li').text()
    const total = () => view.get('section strong').text()
    expect(buttons.map(button => button.text())).toEqual(['dashboard.totalUsage', 'dashboard.tokenDetails', 'dashboard.spending'])
    expect(buttons.map(button => button.attributes('aria-pressed'))).toEqual(['true', 'false', 'false'])
    expect(series()).toMatchObject([{ label: 'usage.totalTokens', data: [600] }])
    expect(percentAxis().display).toBe(false)
    expect(total()).toBe('600')
    expect(chart.props('options').plugins.tooltip.callbacks.afterBody([{ dataIndex: 0 }])).toContain('11')
    expect(top()).toContain('alpha')
    expect(top()).toContain('66.7%')
    expect(top()).not.toContain('$')

    await buttons[1].trigger('click')
    const details = [
      { label: 'dashboard.input', data: [300], fill: true },
      { label: 'dashboard.output', data: [115], fill: true },
      { label: 'dashboard.cacheWrite', data: [35], fill: true },
      { label: 'usage.cacheReadTokensLabel', data: [150], fill: true },
      {
        label: 'usage.cacheHitRate', yAxisID: 'yPercent', fill: false,
        borderDash: expect.arrayContaining([expect.any(Number)]),
        data: [expect.closeTo(150 / (300 + 35 + 150) * 100, 10)],
      },
    ]
    expect(series()).toHaveLength(5)
    expect(series()).toMatchObject(details)
    expect(total()).toBe('600')
    expect(view.get('ol li').get('[title*="dashboard.cacheWrite"]').attributes('title')).toContain('dashboard.cacheWrite: 20')
    const output = view.findAll(tokenLegend)[1]
    await output.trigger('click')
    expect(output.attributes('aria-pressed')).toBe('true')
    expect(series()).toMatchObject([{ label: 'dashboard.output', data: [115] }])
    expect(total()).toBe('115')
    expect(top()).toContain('beta')
    expect(top()).toContain('69.6%')
    await output.trigger('click')
    expect(series()).toMatchObject(details)
    expect(top()).toContain('alpha')
    await output.trigger('click')
    await buttons[2].trigger('click')
    expect(series()).toMatchObject([{ label: 'dashboard.actualCharge', data: [0.4] }])
    expect(percentAxis().display).toBe(false)
    expect(total()).toBe('$0.4000')
    expect(top()).toContain('gamma')
    expect(top()).toContain('$0.3000')
    expect(top()).toContain('75.0%')
    expect(view.findAll('ol li')[2].text()).toContain('$0.0000')
    await buttons[1].trigger('click')
    expect(series()).toMatchObject(details)
    expect(percentAxis().display).toBe(true)
    expect(snapshot.models.map(model => model.model)).toEqual(['alpha', 'beta', 'gamma'])
    expect(api.getDashboardSnapshotV2).toHaveBeenCalledOnce()
    expect(api.query).toHaveBeenCalledOnce()
  })

  it('命中率按各时段的输入和缓存计算，区分零命中和数据缺失，仅在提示中舍入', async () => {
    api.getDashboardSnapshotV2.mockResolvedValueOnce({
      ...snapshot,
      trend: [
        { date: '2025-02-02', input_tokens: 1, cache_creation_tokens: 1, cache_read_tokens: 4, output_tokens: 6, total_tokens: 12 },
        { date: '2025-02-03', input_tokens: 0, cache_creation_tokens: 1, cache_read_tokens: 0 },
        { date: '2025-02-04', input_tokens: 0, cache_creation_tokens: 0, cache_read_tokens: 0, output_tokens: 6 },
        { date: '2025-02-05', cache_creation_tokens: 1, cache_read_tokens: 4 },
        { date: '2025-02-06', input_tokens: 1, cache_read_tokens: 4 },
        { date: '2025-02-07', input_tokens: 1, cache_creation_tokens: 1 },
      ],
    })
    const view = render()
    await flushPromises()
    await view.findAll(metricButtons)[1].trigger('click')
    const chart = view.getComponent(Line)
    const rate = chart.props('data').datasets[4]
    const { scales, plugins } = chart.props('options')
    expect(rate.data).toEqual([expect.closeTo(4 / 6 * 100, 10), 0, null, null, null, null])
    expect(scales.yPercent).toMatchObject({ display: true, position: 'right', min: 0, max: 100 })
    expect(scales.yPercent.ticks.callback(100)).toBe('100%')
    const tooltip = (dataIndex: number) => plugins.tooltip.callbacks.label({
      dataset: rate, dataIndex, parsed: { y: rate.data[dataIndex] }, raw: rate.data[dataIndex],
    })
    expect(tooltip(0)).toContain('66.7%')
    expect(tooltip(1)).toContain('0.0%')
    expect(tooltip(2)).toBe('')
  })

  it('命中率图例独立切换，不影响总量和排行，单选任一分类时隐藏，恢复全部时重现', async () => {
    const view = render()
    await flushPromises()
    await view.findAll(metricButtons)[1].trigger('click')
    const chart = view.getComponent(Line)
    const series = () => chart.props('data').datasets
    const all = series()
    const ranking = view.get('ol').text()
    const legend = view.findAll<HTMLButtonElement>(tokenLegend)
    expect(legend).toHaveLength(5)
    for (const button of legend) expect(button.element).toMatchObject({ tabIndex: 0, disabled: false })
    const rate = legend[4]
    expect(rate.text()).toContain('usage.cacheHitRate')
    const expectRateVisible = (visible: boolean) => {
      expect(rate.attributes('aria-pressed')).toBe(String(visible))
      expect(chart.props('options').scales.yPercent.display).toBe(visible)
    }
    expectRateVisible(true)
    await rate.trigger('click')
    expectRateVisible(false)
    expect(series()).toEqual(all.slice(0, 4))
    expect(view.get('section strong').text()).toBe('600')
    expect(view.get('ol').text()).toBe(ranking)
    await rate.trigger('click')
    expectRateVisible(true)
    expect(series()).toEqual(all)

    for (const [index, part] of legend.slice(0, 4).entries()) {
      await part.trigger('click')
      expectRateVisible(false)
      expect(series()).toMatchObject([{ label: all[index].label, data: all[index].data }])
      await part.trigger('click')
      expectRateVisible(true)
      expect(series()).toEqual(all)
    }
  })

  it('明细切换到无用量的缓存项，排行和曲线显示零值', async () => {
    api.getDashboardSnapshotV2.mockResolvedValueOnce({
      trend: [{ ...snapshot.trend[0], cache_read_tokens: 0 }],
      models: snapshot.models.map(model => ({ ...model, cache_read_tokens: 0 })),
    })
    const view = render()
    await flushPromises()
    await view.findAll(metricButtons)[1].trigger('click')
    await view.findAll(tokenLegend)[3].trigger('click')
    expect(view.getComponent(Line).props('data').datasets[0].data).toEqual([0])
    expect(view.get('section strong').text()).toBe('0')
    expect(view.findAll('ol li').every(item => item.text().includes('0.0%'))).toBe(true)
    expect(view.text()).not.toContain('NaN')
  })

  it('最近调用先显示含缓存的总 Token，再显示原费用，缓存子项不重复累计', async () => {
    api.query.mockResolvedValueOnce({ items: [
      { ...call, cache_creation_tokens: 7, cache_read_tokens: 11, cache_creation_5m_tokens: 7 },
      { ...call, id: 2 },
    ] })
    const view = render()
    await flushPromises()
    const rows = view.findAll('ul li .text-right')
    const lines = rows[0].findAll('p')
    expect(lines[0].text()).toBe('25 dashboard.tokens')
    expect(lines[0].attributes('title')).toContain('usage.cacheReadTokensLabel: 11')
    expect(lines[1].text()).toBe('$0.1000 / $0.5000')
    expect(rows[1].get('p').text()).toBe('7 dashboard.tokens')
  })

  it('使用现有主题订阅更新曲线、填充和坐标文字', async () => {
    const theme = appearance()
    const initial = theme.state
    try {
      theme.setMode('light')
      theme.setColor('teal')
      const view = render()
      await flushPromises()
      const line = view.getComponent(Line)
      const series = () => line.props('data').datasets[0]
      const ticks = () => line.props('options').scales.y.ticks.color
      const lightText = ticks()
      expect(series().borderColor).toBe(resolvePalette('teal').colors[600])
      theme.setColor('orange')
      await nextTick()
      expect(series().borderColor).toBe(resolvePalette('orange').colors[600])
      theme.setMode('dark')
      await nextTick()
      expect(series().borderColor).toBe(resolvePalette('orange').colors[400])
      expect(series().backgroundColor).toContain(series().borderColor)
      expect(ticks()).not.toBe(lightText)

      await view.findAll(metricButtons)[1].trigger('click')
      const rateColor = () => line.props('data').datasets[4].borderColor
      const darkFill = series().backgroundColor
      const darkRate = rateColor()
      theme.setMode('light')
      await nextTick()
      expect(series().backgroundColor).not.toBe(darkFill)
      expect(rateColor()).not.toBe(darkRate)
      expect(api.getDashboardSnapshotV2).toHaveBeenCalledOnce()
    } finally {
      theme.setMode(initial.mode)
      theme.setColor(initial.color)
    }
  })

  it('同步日期，只查倒序首页，按小时仅更新快照，旧请求晚到不覆盖新范围', async () => {
    const oldCharts = deferred()
    const oldLogs = deferred()
    api.getDashboardSnapshotV2.mockReturnValueOnce(oldCharts.promise)
    api.query.mockReturnValueOnce(oldLogs.promise)
    const view = render()
    await flushPromises()
    const first = api.getDashboardSnapshotV2.mock.calls[0][0]
    const signal = api.query.mock.calls[0][1].signal
    expect(first).toMatchObject({ granularity: 'day', include_model_stats: true, include_trend: true, include_group_stats: false })
    expect(first.start_date).not.toBe(first.end_date)
    await selectPreset(view, 'dates.yesterday')
    expect(signal.aborted).toBe(true)
    const { start_date, end_date } = api.getDashboardSnapshotV2.mock.calls[1][0]
    expect(start_date).toBe(end_date)
    expect(end_date).not.toBe(first.end_date)
    expect(api.query.mock.calls[1][0]).toEqual({ start_date, end_date, page: 1, page_size: 5, sort_by: 'created_at', sort_order: 'desc' })
    expect(view.text()).toContain(start_date)
    expect(view.text()).not.toContain('dashboard.last7Days')
    await view.findAll('[aria-label="dashboard.granularity"] button')[1].trigger('click')
    await flushPromises()
    expect(api.getDashboardSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ start_date, end_date, granularity: 'hour' }))
    expect(api.getDashboardSnapshotV2).toHaveBeenCalledTimes(3)
    expect(api.query).toHaveBeenCalledTimes(2)
    expect(api.getDashboardStats).toHaveBeenCalledOnce()
    oldCharts.reject(new Error('stale failure'))
    oldLogs.resolve({ items: [{ ...call, model: 'stale' }] })
    await flushPromises()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expect(view.get('ol').text()).toContain('gamma')
    expect(view.get('ul').text()).toContain(call.model)
    expect(view.text()).not.toContain('stale')
    const lastSignal = api.query.mock.calls[1][1].signal
    view.unmount()
    expect(lastSignal.aborted).toBe(true)
  })

  it('日期缺失不向两个接口提交不同的隐式范围，保留已应用的日期', async () => {
    const view = render()
    await flushPromises()
    const original = view.get('.date-picker-trigger').text()
    await view.get('.date-picker-trigger').trigger('click')
    await view.get('input[type="date"]').setValue('')
    await view.get('.date-picker-apply').trigger('click')
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toBe('dashboard.invalidRange')
    expect(view.get('.date-picker-trigger').text()).toBe(original)
    expect(api.getDashboardSnapshotV2).toHaveBeenCalledOnce()
    expect(api.query).toHaveBeenCalledOnce()
    await selectPreset(view, 'dates.today')
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expect(api.getDashboardSnapshotV2).toHaveBeenCalledTimes(2)
    expect(api.query).toHaveBeenCalledTimes(2)
  })

  it('同条件刷新不卸载原卡片、折线、记录或配额，失败后按区重试', async () => {
    const view = render()
    await flushPromises()
    await view.get(disclosure).trigger('click')
    await flushPromises()
    const nodes = ['.grid .card', 'canvas', 'ol li', 'ul li', '[data-platform]']
    const original = nodes.map(selector => view.get(selector).element)
    const pending = deferred()
    api.getDashboardStats.mockReturnValueOnce(pending.promise)
    api.getDashboardSnapshotV2.mockReturnValueOnce(pending.promise)
    api.query.mockReturnValueOnce(pending.promise)
    quotas.mockReturnValueOnce(pending.promise)
    await view.get(refresh).trigger('click')
    await flushPromises()
    expect(view.get(refresh).attributes('disabled')).toBeDefined()
    expect(view.findAll('[role="status"]')).toHaveLength(0)
    expect(view.getComponent(UserDashboardStats).text()).toContain('12')
    expect(view.get('ol li').text()).toContain('alpha')
    expect(view.get('ul li').text()).toContain(call.model)
    expect(view.text()).toContain('dashboard.platformQuota.disabled')
    nodes.forEach((selector, index) => expect(view.get(selector).element).toBe(original[index]))
    pending.reject(new Error('offline'))
    await flushPromises()
    expect(view.findAll('[role="alert"]')).toHaveLength(4)
    nodes.forEach((selector, index) => expect(view.get(selector).element).toBe(original[index]))
    for (const alert of view.findAll('[role="alert"]')) {
      expect(alert.text()).toContain('dashboard.showingPrevious')
      await alert.get('button').trigger('click')
    }
    await flushPromises()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    for (const read of [api.getDashboardStats, api.getDashboardSnapshotV2, api.query, quotas]) {
      expect(read).toHaveBeenCalledTimes(3)
    }
  })

  it('概览首次失败保留两行占位，重试期间不显示伪造的零值', async () => {
    api.getDashboardStats.mockRejectedValueOnce(new Error('offline'))
    const view = render()
    await flushPromises()
    const overview = view.getComponent(UserDashboardStats)
    expect(overview.findAll('.invisible .card')).toHaveLength(8)
    expect(view.get('[role="alert"]').text()).toContain('dashboard.summaryFailed')
    const pending = deferred()
    api.getDashboardStats.mockReturnValueOnce(pending.promise)
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(overview.find('.invisible').exists()).toBe(false)
    expect(overview.findAll('.stat-placeholder')).toHaveLength(8)
    expect(overview.text()).toBe('')
    pending.resolve(summary)
    await flushPromises()
    expect(overview.find('.stat-placeholder').exists()).toBe(false)
    expect(overview.findAll('.card')).toHaveLength(8)
    expect(api.getDashboardSnapshotV2).toHaveBeenCalledOnce()
  })

  it('不同日期失败时不沿用旧数据或伪装空态，重试只读取失败的区块', async () => {
    const view = render()
    await flushPromises()
    api.getDashboardSnapshotV2.mockRejectedValueOnce(new Error('offline'))
    api.query.mockRejectedValueOnce(new Error('offline'))
    await selectPreset(view, 'dates.today')
    expect(view.find('ol').exists()).toBe(false)
    expect(view.find('ul').exists()).toBe(false)
    expect(view.text()).not.toContain('dashboard.noDataAvailable')
    expect(view.text()).not.toContain('dashboard.noUsageRecords')
    expect(view.text()).not.toContain('dashboard.showingPrevious')
    api.getDashboardSnapshotV2.mockResolvedValueOnce({ trend: [], models: [] })
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('dashboard.noDataAvailable')
    expect(api.query).toHaveBeenCalledTimes(2)
    expect(view.get('[role="alert"]').text()).toContain('dashboard.recentFailed')
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(view.get('ul li').text()).toContain(call.model)
    expect(api.getDashboardStats).toHaveBeenCalledOnce()
  })

  it('底部展开才读配额，失败可单独重试，折叠刷新不会预取', async () => {
    quotas.mockRejectedValueOnce(new Error('offline'))
    const view = render()
    await flushPromises()
    expect(view.text().indexOf('dashboard.platformsAndQuotas')).toBeGreaterThan(view.text().indexOf('dashboard.quickActions'))
    expect(view.find('[data-platform]').exists()).toBe(false)
    expect(quotas).not.toHaveBeenCalled()
    await view.get(disclosure).trigger('click')
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain('dashboard.quotasFailed')
    await view.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(view.get('[data-platform]').text()).toContain('dashboard.platformQuota.disabled')
    expect(api.getDashboardStats).toHaveBeenCalledOnce()
    await view.get(disclosure).trigger('click')
    await view.get(disclosure).trigger('click')
    expect(quotas).toHaveBeenCalledTimes(2)
    await view.get(disclosure).trigger('click')
    await view.get(refresh).trigger('click')
    await flushPromises()
    expect(quotas).toHaveBeenCalledTimes(2)
    await view.get(disclosure).trigger('click')
    expect(quotas).toHaveBeenCalledTimes(3)
  })

  it('简单模式保留原概览可见性和密钥入口，无平台请求和受限快捷链接', async () => {
    auth.isSimpleMode = true
    const view = render()
    await flushPromises()
    await view.get(refresh).trigger('click')
    await flushPromises()
    expect(view.getComponent(UserDashboardStats).findAll('.card')).toHaveLength(7)
    expect(view.text()).not.toContain('dashboard.balance')
    expect(view.find(disclosure).exists()).toBe(false)
    expect(quotas).not.toHaveBeenCalled()
    expect(view.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual(['/keys'])
  })
})
