import { enableAutoUnmount, flushPromises, RouterLinkStub, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import common from '@/i18n/locales/en/common'
import messages from '@/i18n/locales/en/upstreamBalances'
import UpstreamBalancesView from '../UpstreamBalancesView.vue'
import { walletChannelMetricsAPI } from '../channelMetrics'
import { balanceOverviewAPI, type WalletOverview, type WalletOverviewMember, type WalletOverviewRow } from '../overview'

enableAutoUnmount(afterEach)

function fixture(): WalletOverview {
  const rows = ['first', 'second'].map<WalletOverviewRow>(key => ({
    key, name: key, kind: 'account', ip_only: false, members: [], balance: null,
    cost_1h: 0, cost_6h: 0, cost_24h: 0, cost_72h: 0, requests_24h: 0,
    rate_source: 'none', below_threshold: false, needs_attention: false
  }))
  return {
    generated_at: '2026-01-01T00:00:00Z', refresh_every_seconds: 300, window_hours: 24,
    summary: { total: 2, unknown: 2, wallet: 0, candidate: 0, urgent: 0, attention: 0 }, rows
  }
}

function mountOverview(renderTable = false) {
  return shallowMount(UpstreamBalancesView, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, ...messages } }, missingWarn: false })],
      renderStubDefaultSlot: true,
      stubs: {
        RouterLink: RouterLinkStub,
        BaseDialog: { props: ['show', 'title'], template: '<section v-if="show" role="dialog" :aria-label="title"><slot /><slot name="footer" /></section>' },
        DataTable: renderTable ? false : { props: ['data'], template: '<div><slot v-for="row in data" name="cell-name" :row="row" /></div>' },
        Pagination: renderTable ? false : true
      }
    }
  })
}

const dialog = '[role="dialog"][aria-label="Rename display label"]'
const renameButton = 'button[aria-label="Rename display label"]'

function pending<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

describe('overview rename dialog', () => {
  beforeEach(() => {
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
  })
  afterEach(() => vi.restoreAllMocks())

  it('uses names only as site links and keeps unavailable sites as plain text', async () => {
    const data = fixture()
    data.rows[0].query_url = 'https://wallet.example'
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const view = mountOverview()
    await flushPromises()
    const link = view.get('a[href="https://wallet.example/"]')
    expect(link.text()).toBe('first')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toContain('noopener')
    expect(view.findAll('button').some(button => button.text() === 'second')).toBe(false)
    const name = view.get('span[title="second · No site available; click the balance to configure its source"]')
    expect(name.text()).toBe('second')
    expect(view.findAll(renameButton)).toHaveLength(2)
  })

  it('applies the saved name without waiting for statistics or accepting stale polling results', async () => {
    const save = pending<void>()
    const background = pending<WalletOverview>()
    const overview = vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValueOnce(fixture()).mockReturnValueOnce(background.promise)
    const rename = vi.spyOn(balanceOverviewAPI, 'rename').mockReturnValue(save.promise)
    const view = mountOverview()
    await flushPromises()
    await view.findAll('button').find(button => button.text() === 'Refresh')!.trigger('click')
    await view.findAll(renameButton)[0].trigger('click')
    await view.get(`${dialog} input`).setValue('  Renamed  ')
    await view.get(`${dialog} .btn-primary`).trigger('click')
    expect(rename).toHaveBeenCalledOnce()
    expect(rename).toHaveBeenCalledWith('first', 'Renamed')
    expect(view.get(`${dialog} [role="status"]`).text()).toBe('Saving...')

    save.resolve(undefined)
    await flushPromises()
    expect(view.find(dialog).exists()).toBe(false)
    expect(view.text()).toContain('Renamed')
    expect(overview).toHaveBeenCalledTimes(2)
    expect(overview.mock.calls[1][0]?.aborted).toBe(false)

    const refreshed = fixture()
    refreshed.rows[1].name = 'Refreshed second row'
    background.resolve(refreshed)
    await flushPromises()
    expect(view.text()).toContain('Renamed')
    expect(view.text()).toContain('Refreshed second row')
    await view.findAll(renameButton)[1].trigger('click')
    expect(view.get(`${dialog} .btn-primary`).attributes('disabled')).toBeUndefined()
  })

  it('allows closing a pending save without leaking its failure into a newly opened dialog', async () => {
    const save = pending<void>()
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(fixture())
    vi.spyOn(balanceOverviewAPI, 'rename').mockReturnValue(save.promise)
    const view = mountOverview()
    await flushPromises()
    await view.findAll(renameButton)[0].trigger('click')
    await view.get(`${dialog} input`).setValue('First rename')
    await view.get(`${dialog} .btn-primary`).trigger('click')
    expect(view.get(`${dialog} .btn-secondary`).text()).toBe('Close')
    await view.get(`${dialog} .btn-secondary`).trigger('click')
    expect(view.find(dialog).exists()).toBe(false)

    await view.findAll(renameButton)[1].trigger('click')
    await view.get(`${dialog} input`).setValue('Another draft')
    save.reject(new Error('request failed'))
    await flushPromises()
    expect(view.find(`${dialog} [role="alert"]`).exists()).toBe(false)
    expect((view.get(`${dialog} input`).element as HTMLInputElement).value).toBe('Another draft')
    expect(view.get(`${dialog} .btn-primary`).attributes('disabled')).toBeUndefined()
  })

  it('keeps the name and reports a failed save while the same dialog is open', async () => {
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(fixture())
    vi.spyOn(balanceOverviewAPI, 'rename').mockRejectedValue(new Error('request failed'))
    const view = mountOverview()
    await flushPromises()
    await view.findAll(renameButton)[0].trigger('click')
    await view.get(`${dialog} input`).setValue('Retry name')
    await view.get(`${dialog} .btn-primary`).trigger('click')
    await flushPromises()
    expect(view.get(`${dialog} [role="alert"]`).text()).toContain('Rename failed.')
    expect((view.get(`${dialog} input`).element as HTMLInputElement).value).toBe('Retry name')
    expect(view.get(`${dialog} .btn-primary`).attributes('disabled')).toBeUndefined()
  })
})


describe('overview channel table', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('keeps a wallet together at the page boundary and renders its balance once', async () => {
    vi.stubGlobal('matchMedia', vi.fn().mockImplementation((query: string) => ({
      matches: true, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn()
    })))
    const data = fixture()
    const member = (id: number, name: string): WalletOverviewMember => ({
      account_id: id, name, status: 'active', platform: 'openai', type: 'apikey',
      representative: false, schedulable: true
    })
    data.rows = Array.from({ length: 21 }, (_, index) => ({
      ...data.rows[0], key: `wallet-${index}`, name: `Wallet ${index}`,
      members: [member(index + 1, `Channel ${index + 1}`)]
    }))
    data.rows[19].kind = 'wallet'
    data.rows[19].members.push(member(22, 'Shared channel'))
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockResolvedValue([])
    vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(data)
    const list = vi.spyOn(walletChannelMetricsAPI, 'list').mockResolvedValue({
      generated_at: data.generated_at, window_start: data.generated_at, window_end: data.generated_at,
      timezone: 'UTC', channels: []
    })
    const view = mountOverview(true)
    await flushPromises()

    const rows = view.findAll('tbody tr[data-row-id]')
    expect(rows).toHaveLength(21)
    expect(rows[19].text()).toContain('Channel 20')
    expect(rows[20].text()).toContain('Shared channel')
    expect(rows[20].text()).not.toContain('Wallet 20')
    expect(rows[19].find('td[rowspan="2"] account-balance-cell-stub').exists()).toBe(true)
    expect(rows[20].find('account-balance-cell-stub').exists()).toBe(false)
    expect(list.mock.calls[0]?.[0]).toContain(22)
    expect(list.mock.calls[0]?.[0]).not.toContain(21)

    await view.get('nav[aria-label="Pagination"] button:last-child').trigger('click')
    await flushPromises()
    expect(view.findAll('tbody tr[data-row-id]')).toHaveLength(1)
    expect(view.get('tbody tr[data-row-id]').text()).toContain('Channel 21')
    expect(list.mock.calls.at(-1)?.slice(0, 2)).toEqual([[21], true])
  })
})

describe('overview lifecycle', () => {
  it('does not restart polling when initial groups finish after leaving the page', async () => {
    vi.useFakeTimers()
    const groups = pending<[]>()
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    vi.spyOn(adminAPI.groups, 'getAllIncludingInactive').mockReturnValue(groups.promise)
    const overview = vi.spyOn(balanceOverviewAPI, 'overview').mockResolvedValue(fixture())
    const view = mountOverview()
    try {
      await flushPromises()
      view.unmount()
      groups.resolve([])
      await flushPromises()
      await vi.advanceTimersByTimeAsync(300_000)
      expect(overview).toHaveBeenCalledTimes(1)
      expect(vi.getTimerCount()).toBe(0)
    } finally {
      vi.clearAllTimers()
      vi.useRealTimers()
      vi.restoreAllMocks()
    }
  })
})
