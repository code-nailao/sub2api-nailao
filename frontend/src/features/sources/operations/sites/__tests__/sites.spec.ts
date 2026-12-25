import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import UpstreamMonitorView from '../UpstreamMonitorView.vue'
import { safeSiteHome, type SiteDetails, type SiteList, type SiteSummary } from '../api'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: {
    props: ['show', 'title'], emits: ['close'],
    template: '<section v-if="show" role="dialog"><h2>{{ title }}</h2><slot /><footer><slot name="footer" /></footer></section>'
  }
}))
vi.mock('@/components/common/Pagination.vue', () => ({
  default: {
    props: ['page', 'pageSize', 'total'], emits: ['update:page', 'update:pageSize'],
    template: '<div data-test="pager"><button type="button" @click="$emit(\'update:page\', page + 1)">Next page</button></div>'
  }
}))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({
  default: {
    props: ['controller'],
    template: '<div v-if="controller.visible.value"><button type="button" @click="controller.onVerified()">Verify fixture step-up</button><button type="button" @click="controller.onCancel()">Cancel fixture step-up</button></div>'
  }
}))
vi.mock('@/features/sources/balances/WalletManagementDrawer.vue', () => ({
  default: {
    props: ['account', 'initialTab'], emits: ['close', 'reload', 'changed'],
    template: '<div data-test="wallet-drawer">{{ account.name }} · {{ initialTab }}</div>'
  }
}))

const base = '/admin/upstream-monitor'
const day = '2026-12-24T13:00:00Z'
const category = 'Fixture category'
const site: SiteSummary = {
  id: 1, key: 'site:1', name: 'Fixture site', origin: 'https://wallet.site.example',
  category, notes: 'Synthetic site notes', state: 'active', revision: 7, risk: 'attention',
  wallet_count: 1, channel_count: 1, unknown_wallets: 1, attention_wallets: 1,
  unavailable_channels: 0, unverified_channels: 0,
  rates: []
}
const member = {
  account_id: 5, name: 'Fixture channel', status: 'active', platform: 'fixture', type: 'apikey',
  base_host: 'wallet.site.example', representative: true, schedulable: true
}
const detail: SiteDetails = {
  site, generated_at: day,
  wallets: { items: [{
    id: 'sub:wallet-fixture', name: 'Fixture wallet', explicit: true,
    members: [member], balance: { remaining: '0', unit: 'CRED', checked_at: day, status: 'stale', source: 'automatic' },
    below_threshold: false, history_available: true
  }], total: 1, page: 1, page_size: 10 },
  channels: { items: [{
    ...member, explicit: false, wallet_supported: true, candidate: false, history_available: false,
    wallet_id: 'sub:wallet-fixture', wallet_name: 'Fixture wallet'
  }], total: 1, page: 1, page_size: 10 }
}
const list: SiteList = {
  items: [site], total: 1, page: 1, page_size: 20, generated_at: day, categories: [category]
}
const pages = { total: 1, page: 1, page_size: 10 }
const entry = { id: 3, title: 'Maintenance window', body: '<b>Plain text</b>', revision: 7, updated_at: day }
const input = { sites: [{ name: 'Imported fixture', origin: 'https://import.site.example' }] }
const ready = [{ index: 1, status: 'ready', origin: 'https://import.site.example' }]
const created = [{ index: 1, status: 'created', origin: 'https://import.site.example', site_id: 2 }]

let wrapped: VueWrapper
function render(locale = 'en') {
  wrapped = mount(UpstreamMonitorView, {
    global: { plugins: [createI18n({ legacy: false, locale, messages: { en: {}, zh: {} } })], stubs: { RouterLink: true } }
  })
  return wrapped
}

function click(wrapper: VueWrapper, text: string) {
  const button = wrapper.findAll('button').find(item => item.text() === text)
  if (!button) throw new Error('Missing button ' + text)
  return button.trigger('click')
}

function changeSelect(wrapper: VueWrapper, label: string, value: string) {
  const field = wrapper.findAll('label').find(item => item.text().startsWith(label) && item.find('select').exists())
  if (!field) throw new Error('Missing select ' + label)
  return field.get('select').setValue(value)
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

beforeEach(() => {
  api.get.mockImplementation(async (url: string) => {
    switch (url) {
      case base: return { data: list }
      case base + '/site': return { data: detail }
      case base + '/assets': return { data: { ...pages, total: 0, items: [] } }
      case base + '/history': return { data: { ...pages, items: [{ checked_at: day, remaining: '0.00000001', unit: 'CRED' }] } }
      case base + '/sites/1/notices': return { data: { ...pages, items: [entry] } }
      case base + '/sites/1/activity': return { data: { ...pages, items: [{ id: 1, action: 'site_created', occurred_at: day }] } }
      default: throw new Error('Unexpected read ' + url)
    }
  })
})

afterEach(() => {
  wrapped?.unmount()
  vi.resetAllMocks()
})

describe('upstream sites', () => {
  it('shows the loading state and only links safe homepages from saved data', async () => {
    const pending = deferred<{ data: SiteList }>()
    api.get.mockReturnValueOnce(pending.promise)
    const w = render()
    expect(w.get('[role="status"]').text()).toBe('Loading…')
    pending.resolve({ data: { ...list, items: [site, { ...site, key: 'site:2', origin: 'https://secret@site.example' }] } })
    await flushPromises()
    expect(w.get('h1').text()).toBe('Upstream sites')
    expect(w.findAll('a[href]').map(anchor => anchor.attributes('href'))).toEqual(['https://wallet.site.example/'])
    const link = w.get('a[href]')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toBe('noopener noreferrer')
    expect(link.attributes('referrerpolicy')).toBe('no-referrer')
    expect(api.get).toHaveBeenCalledTimes(1)
    expect(api.post).not.toHaveBeenCalled()
    expect(api.put).not.toHaveBeenCalled()
  })

  it('submits search, category and risk filters and resets pagination', async () => {
    api.get.mockResolvedValueOnce({ data: { ...list, total: 24 } })
      .mockResolvedValueOnce({ data: { ...list, total: 24, page: 2 } })
    const w = render()
    await flushPromises()
    await click(w, 'Next page')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(base, expect.objectContaining({ params: expect.objectContaining({ page: 2 }) }))
    await w.get('input[type="search"]').setValue('Fixture')
    await w.get('form').trigger('submit')
    await changeSelect(w, 'Category', category)
    await changeSelect(w, 'Risk', 'attention')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(base, expect.objectContaining({
      params: expect.objectContaining({ page: 1, q: 'Fixture', risk: 'attention', category })
    }))
    api.get.mockResolvedValueOnce({ data: { ...list, items: [], total: 0 } })
    await changeSelect(w, 'Registration', 'archived')
    await flushPromises()
    expect(w.text()).toContain('No sites match these filters.')
    await click(w, 'Reset filters')
    await flushPromises()
    expect((w.get('input[type="search"]').element as HTMLInputElement).value).toBe('')
    expect(api.get).toHaveBeenLastCalledWith(base, expect.objectContaining({
      params: expect.objectContaining({ page: 1, q: '', risk: '', state: '', category: '' })
    }))
  })

  it('ignores cancelled responses and keeps the last successful page when refresh fails', async () => {
    const old = deferred<{ data: SiteList }>()
    api.get.mockReturnValueOnce(old.promise)
    const w = render()
    const oldSignal = api.get.mock.calls[0][1].signal as AbortSignal
    await changeSelect(w, 'Registration', 'active')
    await flushPromises()
    expect(oldSignal.aborted).toBe(true)
    old.resolve({ data: { ...list, items: [{ ...site, name: 'Outdated fixture' }] } })
    await flushPromises()
    expect(w.text()).not.toContain('Outdated fixture')
    api.get.mockRejectedValueOnce({ status: 503 })
    await click(w, 'Refresh saved data')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toContain('Could not load site data.')
    expect(w.text()).toContain(site.name)
    await click(w, 'Retry')
    await flushPromises()
    expect(w.find('[role="alert"]').exists()).toBe(false)
  })

  it('loads history and the existing wallet drawer and requests local usage on demand', async () => {
    api.post.mockResolvedValueOnce({ data: {
      window_end: day, timezone: 'UTC', channels: [{ account_id: member.account_id, usage: { requests: 0, cost: 0 } }]
    } })
    const w = render()
    await flushPromises()
    await click(w, site.name)
    await flushPromises()
    expect(w.text()).toContain(site.notes)
    expect(w.text()).toContain('0.00 CRED')
    expect(w.text()).toContain('Stale')
    expect(api.post).not.toHaveBeenCalled()
    await click(w, 'Balance settings')
    expect(w.get('[data-test="wallet-drawer"]').text()).toBe('Fixture channel · query')
    await click(w, 'Balance history')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(base + '/history', expect.objectContaining({
      params: expect.objectContaining({ site_key: 'site:1', key: 'sub:wallet-fixture', kind: 'wallet' })
    }))
    expect(w.get('[role="dialog"]').text()).toContain('0.00000001 CRED')
    await click(w, 'Load today’s local usage')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith('/admin/accounts/wallet-overview/channels',
      { account_ids: [5], include_usage: true }, expect.objectContaining({ signal: expect.any(AbortSignal) }))
    expect(w.text()).toContain('Requests 0')
    expect(w.text()).toContain('Account cost (USD) 0')
  })

  it('requires successful step-up before a protected action is retried', async () => {
    api.post.mockRejectedValueOnce({ status: 403, reason: 'STEP_UP_REQUIRED' })
    api.post.mockResolvedValueOnce({ data: site })
    const w = render()
    await flushPromises()
    await click(w, 'Register site')
    expect(w.get('button[form="site-registry-form"]').attributes('disabled')).toBeDefined()
    await w.get('#site-registry-form input:not([type])').setValue('New site')
    await w.get('#site-registry-form input[type="url"]').setValue('https://new.site.example')
    await w.get('#site-registry-form').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenCalledOnce()
    await click(w, 'Verify fixture step-up')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(2)
    expect(api.post).toHaveBeenLastCalledWith(base + '/sites', {
      name: 'New site', origin: 'https://new.site.example', category: '', notes: ''
    })
    expect(w.find('#site-registry-form').exists()).toBe(false)
  })

  it('leaves draft intact and performs no retry when step-up is cancelled', async () => {
    api.post.mockRejectedValueOnce({ status: 403, reason: 'STEP_UP_REQUIRED' })
    const w = render()
    await flushPromises()
    await click(w, 'Register site')
    await w.get('#site-registry-form input:not([type])').setValue('New site')
    await w.get('#site-registry-form input[type="url"]').setValue('https://new.site.example')
    await w.get('#site-registry-form').trigger('submit')
    await flushPromises()
    await click(w, 'Cancel fixture step-up')
    await flushPromises()
    expect(api.post).toHaveBeenCalledOnce()
    expect((w.get('#site-registry-form input[type="url"]').element as HTMLInputElement).value).toBe('https://new.site.example')
    expect(w.find('[role="alert"]').exists()).toBe(false)
  })

  it('blocks an invalid or modified import and applies exactly the reviewed snapshot', async () => {
    api.post
      .mockResolvedValueOnce({ data: [{ ...ready[0], status: 'asset_owned' }] })
      .mockResolvedValueOnce({ data: ready })
      .mockResolvedValueOnce({ data: ready })
      .mockResolvedValueOnce({ data: created })
    const w = render()
    await flushPromises()
    await click(w, 'Import sites')
    const form = w.get('#site-import-form')
    const apply = () => w.findAll('button').find(button => button.text() === 'Create new sites')!
    await form.get('textarea').setValue('{')
    await form.trigger('submit')
    expect(api.post).not.toHaveBeenCalled()
    expect(w.text()).toContain('Enter a JSON object')
    await form.get('textarea').setValue(JSON.stringify(input))
    await form.trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('An asset is already assigned')
    expect(apply().attributes('disabled')).toBeDefined()
    await form.trigger('submit')
    await flushPromises()
    expect(apply().attributes('disabled')).toBeUndefined()
    await form.get('textarea').setValue(JSON.stringify(input, null, 2))
    expect(apply().attributes('disabled')).toBeDefined()
    await form.trigger('submit')
    await flushPromises()
    await apply().trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenLastCalledWith(base + '/import/apply', { ...input, expected: ready })
    expect(w.text()).toContain('Import applied')
  })

  it('renders scoped assignments and announcements with revisioned mutations', async () => {
    const w = render()
    await flushPromises()
    await click(w, site.name)
    await flushPromises()
    expect(w.text()).toContain('No manual assignments.')
    api.get.mockResolvedValueOnce({ data: { ...pages, items: [
      { kind: 'wallet', key: 'sub:other', name: 'Findable wallet', available: true }
    ] } })
    await click(w, 'Find existing assets')
    await flushPromises()
    api.put.mockResolvedValueOnce({ data: { ...site, revision: 8 } })
    await click(w, 'Assign')
    await flushPromises()
    expect(api.put).toHaveBeenCalledTimes(1)
    expect(api.put).toHaveBeenCalledWith(base + '/sites/1/links', {
      kind: 'wallet', key: 'sub:other', linked: true, revision: 7
    })

    await click(w, 'Internal announcements')
    await flushPromises()
    expect(w.text()).toContain('<b>Plain text</b>')
    expect(w.find('b').exists()).toBe(false)
    await click(w, 'Remove')
    await flushPromises()
    expect(api.delete).not.toHaveBeenCalled()
    api.delete.mockResolvedValueOnce({ data: { deleted: true } })
    await w.get('#site-notice-form').trigger('submit')
    await flushPromises()
    expect(api.delete).toHaveBeenCalledTimes(1)
    expect(api.delete).toHaveBeenCalledWith(base + '/sites/1/notices/3', { data: { revision: 7 } })
    await click(w, 'Activity')
    await flushPromises()
    expect(w.text()).toContain('Registered site')
  })

  it('uses Chinese labels and clearly shows the empty catalog', async () => {
    api.get.mockResolvedValueOnce({ data: { ...list, items: [], total: 0 } })
    const w = render('zh')
    await flushPromises()
    expect(w.get('h1').text()).toBe('上游资产与站点')
    expect(w.text()).toContain('暂无站点或钱包渠道。')
    expect(api.post).not.toHaveBeenCalled()
  })
})

describe('site homepage links', () => {
  it('requires an exact safe origin', () => {
    expect(safeSiteHome('https://tenant.site.example:9443')).toBe('https://tenant.site.example:9443/')
    for (const input of [
      'javascript:alert(1)', 'data:text/html,hi', '//site.example', 'https://user@site.example',
      'https://site.example/path', 'https://site.example?', 'https://site.example#', 'https://127.1',
      'https://127.0.0.1', 'https://[::1]', 'https://site.local', 'http://site.example', 'https://a.example\\@site.example'
    ]) expect(safeSiteHome(input)).toBeUndefined()
  })
})
