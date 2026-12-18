import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import { formatCurrency } from '@/utils/format'
import AffiliateView from '../AffiliateView.vue'

const { copyToClipboard, getAffiliateDetail, transferAffiliateQuota, refreshUser, get } = vi.hoisted(() => ({
  copyToClipboard: vi.fn(),
  getAffiliateDetail: vi.fn(),
  transferAffiliateQuota: vi.fn(),
  refreshUser: vi.fn(),
  get: vi.fn(),
}))

vi.mock('@/api/client', () => ({ apiClient: { get } }))

vi.mock('@/api/user', () => ({
  default: {
    getAffiliateDetail,
    transferAffiliateQuota,
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
  }),
}))

const auth = reactive({ user: { id: 1 } as { id: number } | null, refreshUser })
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard }),
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { rate: string }) => params?.rate ? `${key} ${params.rate}` : key,
    }),
  }
})

describe('AffiliateView', () => {
  enableAutoUnmount(afterEach)
  const empty = { items: [], total: 0, page: 1, page_size: 20, pages: 1 }
  const item = {
    created_at: '2026-01-02T08:00:00Z',
    source_type: 'unknown',
    status: 'credited',
    amount: '0.00000001',
  }
  const page = { ...empty, items: [item], total: 21, pages: 2 }
  const affiliateCode = 'affiliate-code-that-is-long-enough-to-overflow-a-mobile-viewport'
  const detail = {
    user_id: 1,
    aff_code: affiliateCode,
    inviter_id: null,
    aff_count: 0,
    aff_quota: 0,
    aff_frozen_quota: 0,
    aff_history_quota: 0,
    effective_rebate_rate_percent: 10,
    invitees: [],
  }

  beforeEach(() => {
    vi.clearAllMocks()
    auth.user = { id: 1 }
    get.mockReset().mockResolvedValue({ data: empty })
    copyToClipboard.mockResolvedValue(true)
    getAffiliateDetail.mockResolvedValue(detail)
  })

  function render() {
    return mount(AffiliateView, {
      global: {
        stubs: {
          AppLayout: { template: '<main><slot /></main>' },
          Icon: true,
          Pagination: true,
          DateRangePicker: true,
          Select: true,
        },
      },
    })
  }

  it('reserves four cells while loading and renders real zero values for an empty account', async () => {
    getAffiliateDetail.mockResolvedValueOnce({ ...detail, effective_rebate_rate_percent: 0 })
    const wrapper = render()
    const grid = wrapper.getComponent(MetricGrid)
    expect(grid.props()).toMatchObject({ columns: 4, loading: true })
    expect(grid.findAllComponents(MetricCell)).toHaveLength(4)
    expect(grid.text()).toBe('')
    expect(wrapper.find('button').exists()).toBe(false)

    await flushPromises()
    expect(grid.props('loading')).toBe(false)
    expect(grid.findAllComponents(MetricCell).map(cell => cell.props('value')))
      .toEqual(['0%', '0', formatCurrency(0), formatCurrency(0)])
    expect(wrapper.text()).not.toContain('affiliate.stats.frozenQuota')
    expect(wrapper.text()).not.toContain('affiliate.tips.line4')
    expect(wrapper.text()).toContain('affiliate.records.empty')
    await wrapper.get('#invitees-title').trigger('click')
    expect(wrapper.text()).toContain('affiliate.invitees.empty')
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
  })

  it('keeps the effective rate, available, historical and frozen amounts distinct through a transfer', async () => {
    const earned = {
      ...detail,
      effective_rebate_rate_percent: 12.5,
      aff_count: 1234,
      aff_quota: 3.75,
      aff_frozen_quota: 0.005,
      aff_history_quota: 10,
    }
    getAffiliateDetail.mockResolvedValueOnce(earned).mockResolvedValueOnce({ ...earned, aff_quota: 0 })
    transferAffiliateQuota.mockResolvedValueOnce({ transferred_quota: earned.aff_quota })
    refreshUser.mockResolvedValueOnce(undefined)
    const wrapper = render()
    await flushPromises()

    const grid = wrapper.getComponent(MetricGrid)
    const cells = grid.findAllComponents(MetricCell)
    expect(cells.map(cell => cell.props())).toMatchObject([
      { label: 'affiliate.stats.rebateRate', value: '12.5%', tone: 'accent' },
      { label: 'affiliate.stats.invitedUsers', value: earned.aff_count.toLocaleString() },
      { label: 'affiliate.stats.availableQuota', value: formatCurrency(earned.aff_quota), tone: 'success' },
      { label: 'affiliate.stats.totalQuota', value: formatCurrency(earned.aff_history_quota) },
    ])
    expect(new Set(cells.map(cell => cell.props('icon')).filter(Boolean)).size).toBe(4)
    expect(cells[0].text()).toContain('affiliate.stats.rebateRateHint')
    expect(cells[3].text()).toContain(`affiliate.stats.frozenQuota: ${formatCurrency(earned.aff_frozen_quota)}`)
    expect(wrapper.text()).toContain('affiliate.tips.line2 12.5%')
    expect(wrapper.text()).toContain('affiliate.tips.line4')

    const transfer = wrapper.get('button.btn-primary')
    await transfer.trigger('click')
    await flushPromises()
    expect(transferAffiliateQuota).toHaveBeenCalledOnce()
    expect(refreshUser).toHaveBeenCalledOnce()
    expect(getAffiliateDetail).toHaveBeenCalledTimes(2)
    expect(get).toHaveBeenCalledTimes(2)
    expect(cells[2].text()).toContain(formatCurrency(0))
    expect(cells[3].text()).toContain(formatCurrency(earned.aff_history_quota))
    expect(transfer.attributes('disabled')).toBeDefined()
  })

  it('shows unknown values on failure and lets the user reload the details', async () => {
    getAffiliateDetail.mockRejectedValueOnce(new Error('offline'))
    const wrapper = render()
    await flushPromises()
    const grid = wrapper.getComponent(MetricGrid)
    expect(grid.findAllComponents(MetricCell).map(cell => cell.props('value')))
      .toEqual(['—', '—', '—', '—'])
    expect(wrapper.get('[role="alert"]').text()).toContain('affiliate.loadFailed')
    expect(wrapper.find('code').exists()).toBe(false)

    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(grid.text()).toContain('10%')
    expect(wrapper.get('code').text()).toBe(affiliateCode)
  })

  it('keeps the invitee and their own rebate together in a single responsive row', async () => {
    const email = 't***@e***.invalid'
    const username = '名***'
    getAffiliateDetail.mockResolvedValueOnce({ ...detail, invitees: [
      { user_id: 2, email, username, total_rebate: 0, created_at: '2026-01-01T00:00:00Z' },
    ] })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('#invitees-title').trigger('click')
    const list = wrapper.get('table[aria-labelledby="invitees-title"]')
    expect(list.findAll('th[scope="col"]')).toHaveLength(4)
    const cells = list.get('tbody tr').findAll('td')
    expect(cells[0].text()).toBe(email)
    expect(cells[1].text()).toBe(username)
    expect(cells[2].text()).toContain(formatCurrency(0))
    expect(cells[3].text()).not.toBe('-')

    get.mockResolvedValueOnce({ data: page })
    await cells[2].get('button').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenLastCalledWith('/user/aff/records', expect.objectContaining({
      params: expect.objectContaining({ source_user_id: 2, page: 1 })
    }))
    expect(wrapper.get('section[aria-busy]').text()).toContain(email)
    const [status, source] = wrapper.findAllComponents(Select)
    expect(source.props('options').map(option => option.value)).toEqual(['', 'order', 'unknown'])
    expect(status.props('options').map(option => option.value)).toEqual(['', 'credited', 'frozen'])
    get.mockResolvedValueOnce({ data: { ...page, page: 2 } })
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toMatchObject({ page: 2, source_user_id: 2 })
    status.vm.$emit('update:modelValue', 'frozen')
    source.vm.$emit('update:modelValue', 'order')
    const picker = wrapper.getComponent(DateRangePicker)
    picker.vm.$emit('update:startDate', '2026-01-01')
    picker.vm.$emit('update:endDate', '2026-01-02')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toMatchObject({
      page: 1, status: 'frozen', source_type: 'order', source_user_id: 2,
      start_at: '2026-01-01', end_at: '2026-01-02',
    })
    await wrapper.findAll('button').find(btn => btn.text() === 'affiliate.records.clearInvitee')!.trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toMatchObject({ page: 1, source_user_id: undefined, status: 'frozen' })
    expect(wrapper.text()).not.toContain(email)
    await wrapper.findAll('button').find(btn => btn.text() === 'common.reset')!.trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toMatchObject({
      page: 1, source_user_id: undefined, status: undefined, source_type: undefined, start_at: undefined, end_at: undefined,
    })
  })

  it('returns to the last page if results shrink during pagination', async () => {
    get.mockResolvedValueOnce({ data: page })
      .mockResolvedValueOnce({ data: { ...empty, page: 2, total: 1 } })
      .mockResolvedValueOnce({ data: { ...page, total: 1, pages: 1 } })
    const wrapper = render()
    await flushPromises()
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(get.mock.calls.map(call => call[1].params.page)).toEqual([1, 2, 1])
    expect(wrapper.getComponent(Pagination).props('page')).toBe(1)
  })

  it('shows precise quota changes, unassigned history and release times without exposing unrelated fields', async () => {
    get.mockResolvedValueOnce({ data: { ...page, items: [
      { ...item, source_order_id: 'PRIVATE', payment_type: 'PRIVATE' },
      { ...item, status: 'frozen', source_type: 'order', frozen_until: '2026-01-04T08:00:00Z', invitee_email: 'n***@d***.invalid' },
      { ...item, status: 'transferred', source_type: 'transfer', amount: '1.00000000' },
      { ...item, status: 'withdrawn', source_type: 'withdraw', amount: '0.12345678' },
    ] } })
    const wrapper = render()
    await flushPromises()
    expect(get.mock.calls[0][1].params.source_user_id).toBeUndefined()
    const rows = wrapper.findAll('section li')
    expect(rows).toHaveLength(4)
    expect(rows[0].text()).toContain('affiliate.records.unattributed')
    expect(rows[0].text()).toContain('+$0.00000001')
    expect(rows[1].text()).toContain('affiliate.records.release')
    expect(rows[1].text()).toContain('n***@d***.invalid')
    expect(rows[2].text()).toContain('−$1.00')
    expect(rows[3].text()).toContain('−$0.12345678')
    expect(wrapper.html()).not.toContain('PRIVATE')
    wrapper.getComponent(Pagination).vm.$emit('update:pageSize', 50)
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toMatchObject({ page_size: 50, page: 1 })
  })

  it('cancels superseded reads and retries without mixing filters or accounts', async () => {
    let finish!: (response: unknown) => void
    get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      .mockRejectedValueOnce(new Error('PRIVATE'))
      .mockResolvedValueOnce({ data: page })
    const wrapper = render()
    await flushPromises()
    const signal = get.mock.calls[0][1].signal
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'credited')
    await flushPromises()
    expect(signal.aborted).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('affiliate.records.failed')
    expect(wrapper.text()).not.toContain('PRIVATE')
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('+$0.00000001')
    finish({ data: empty })
    await flushPromises()
    expect(wrapper.text()).toContain('+$0.00000001')
    get.mockRejectedValueOnce(new Error('offline'))
    await wrapper.get('section button[aria-label="common.refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('affiliate.records.stale')
    expect(wrapper.text()).toContain('+$0.00000001')
    auth.user = { id: 2 }
    await flushPromises()
    expect(wrapper.text()).not.toContain('+$0.00000001')
    expect(wrapper.find('code').exists()).toBe(false)
  })

  it('clears a pending account read on logout without starting another request', async () => {
    let finish!: (response: unknown) => void
    get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const wrapper = render()
    await flushPromises()
    const signal = get.mock.calls[0][1].signal
    auth.user = null
    await flushPromises()
    expect(signal.aborted).toBe(true)
    finish({ data: page })
    await flushPromises()
    expect(getAffiliateDetail).toHaveBeenCalledOnce()
    expect(wrapper.text()).not.toContain('+$0.00000001')
    expect(wrapper.find('code').exists()).toBe(false)
  })

  it('stacks long values and copy controls on mobile while retaining desktop rows', async () => {
    const wrapper = render()
    await flushPromises()

    const values = wrapper.findAll('code')
    expect(values).toHaveLength(2)
    for (const value of values) {
      expect(value.classes()).toEqual(expect.arrayContaining([
        'min-w-0',
        'break-all',
        'sm:flex-1',
        'sm:truncate',
      ]))
      expect(Array.from(value.element.parentElement?.classList ?? [])).toEqual(expect.arrayContaining([
        'flex-col',
        'items-stretch',
        'sm:flex-row',
        'sm:items-center',
      ]))
    }

    const copyButtons = wrapper.findAll('button').filter((button) =>
      ['affiliate.copyCode', 'affiliate.copyLink'].includes(button.text()),
    )
    expect(copyButtons).toHaveLength(2)
    for (const button of copyButtons) {
      expect(button.classes()).toEqual(expect.arrayContaining([
        'w-full',
        'sm:w-auto',
        'sm:shrink-0',
      ]))
    }

    await copyButtons[0].trigger('click')
    await copyButtons[1].trigger('click')
    await flushPromises()

    expect(copyToClipboard).toHaveBeenNthCalledWith(1, affiliateCode, 'affiliate.codeCopied')
    expect(copyToClipboard).toHaveBeenNthCalledWith(
      2,
      `${window.location.origin}/register?aff=${encodeURIComponent(affiliateCode)}`,
      'affiliate.linkCopied',
    )
  })
})
