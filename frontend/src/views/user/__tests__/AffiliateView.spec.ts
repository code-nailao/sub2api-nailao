import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import { formatCurrency } from '@/utils/format'
import AffiliateView from '../AffiliateView.vue'

const { copyToClipboard, getAffiliateDetail, transferAffiliateQuota, refreshUser } = vi.hoisted(() => ({
  copyToClipboard: vi.fn(),
  getAffiliateDetail: vi.fn(),
  transferAffiliateQuota: vi.fn(),
  refreshUser: vi.fn(),
}))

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

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    refreshUser,
  }),
}))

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
    copyToClipboard.mockResolvedValue(true)
    getAffiliateDetail.mockResolvedValue(detail)
  })

  function render() {
    return mount(AffiliateView, {
      global: {
        stubs: {
          AppLayout: { template: '<main><slot /></main>' },
          Icon: true,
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
    const email = 'test-invitee@example.invalid'
    const username = 'long-display-name'.repeat(4)
    getAffiliateDetail.mockResolvedValueOnce({ ...detail, invitees: [
      { user_id: 2, email, username, total_rebate: 0, created_at: '2026-01-01T00:00:00Z' },
    ] })
    const wrapper = render()
    await flushPromises()
    const list = wrapper.get('table[aria-labelledby="invitees-title"]')
    expect(list.findAll('th[scope="col"]')).toHaveLength(4)
    const cells = list.get('tbody tr').findAll('td')
    expect(cells[0].text()).toBe(email)
    expect(cells[1].text()).toBe(username)
    expect(cells[2].text()).toContain(formatCurrency(0))
    expect(cells[3].text()).not.toBe('-')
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
