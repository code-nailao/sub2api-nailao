import { enableAutoUnmount, flushPromises, RouterLinkStub, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import common from '@/i18n/locales/en/common'
import messages from '@/i18n/locales/en/upstreamBalances'
import UpstreamBalancesView from '../UpstreamBalancesView.vue'
import { balanceOverviewAPI, type WalletOverview, type WalletOverviewRow } from '../overview'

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

function mountOverview() {
  return shallowMount(UpstreamBalancesView, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, ...messages } }, missingWarn: false })],
      renderStubDefaultSlot: true,
      stubs: {
        RouterLink: RouterLinkStub,
        BaseDialog: { props: ['show', 'title'], template: '<section v-if="show" role="dialog" :aria-label="title"><slot /><slot name="footer" /></section>' },
        DataTable: { props: ['data'], template: '<div><slot v-for="row in data" name="cell-name" :row="row" /></div>' }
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
