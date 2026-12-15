import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount, type VueWrapper } from '@vue/test-utils'
import { routeLocationKey, START_LOCATION } from 'vue-router'
import { apiClient } from '@/api/client'
import AccountsView from '../AccountsView.vue'
import ProxiesView from '../ProxiesView.vue'
import AccountTableActions from '@/components/admin/account/AccountTableActions.vue'
import SourcesAdminListToolbar from '@/components/admin/SourcesAdminListToolbar.vue'
import Pagination from '@/components/common/Pagination.vue'

const showError = vi.hoisted(() => vi.fn())
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

const originalAdapter = apiClient.defaults.adapter
const required = { status: 423, code: 'ADMIN_COMPLIANCE_ACK_REQUIRED' }
const complianceEvent = vi.fn()
const requests: string[] = []
const failures = new Map<string, typeof required>()
let wrapper: VueWrapper

function mountPage(view: typeof AccountsView | typeof ProxiesView) {
  wrapper = shallowMount(view, {
    global: {
      provide: { [routeLocationKey]: START_LOCATION },
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
        AccountListToolbar: false, AccountListTable: false, AccountDialogHost: false,
        DataTable: {
          props: ['data'],
          template: '<div data-test="rows">{{ data.map(row => row.name).join(",") }}</div>'
        }
      }
    }
  })
  return flushPromises()
}

beforeEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
  requests.length = 0
  failures.clear()
  window.addEventListener('admin-compliance-required', complianceEvent)
  // Exercise the real interceptor. Only the HTTP transport is simulated.
  apiClient.defaults.adapter = async config => {
    const url = config.url!
    requests.push(config.method + ' ' + url)
    const failure = failures.get(url)
    if (failure) {
      const { status, code } = failure
      throw { config, response: { status, data: { code, message: 'Read failed' } } }
    }
    let data: unknown = []
    if (url === '/admin/accounts' || url === '/admin/proxies') {
      data = { items: [{ id: 1, name: 'Sample', type: 'oauth', platform: 'openai' }], total: 41, pages: 3 }
    } else if (url.endsWith('/today-stats/batch')) data = { stats: {} }
    else if (url.endsWith('/settings')) data = { enabled: true }
    return { config, status: 200, statusText: 'OK', headers: {}, data: { code: 0, data } }
  }
})

afterEach(() => {
  wrapper?.unmount()
  window.removeEventListener('admin-compliance-required', complianceEvent)
  apiClient.defaults.adapter = originalAdapter
  vi.restoreAllMocks()
  vi.useRealTimers()
  localStorage.clear()
})

describe('admin account and proxy reads before compliance acknowledgement', () => {
  it('settles the account list without dependent reads or extra retries and keeps the configured poll', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const initial = ['/admin/accounts', '/admin/groups/all', '/admin/proxies/all', '/admin/accounts/upstream-billing-probe/settings']
    initial.forEach(url => failures.set(url, required))
    await mountPage(AccountsView)
    expect(requests.slice().sort()).toEqual(initial.map(url => 'get ' + url).sort())
    expect(complianceEvent).toHaveBeenCalledTimes(initial.length)
    expect(wrapper.getComponent(AccountTableActions).props('loading')).toBe(false)
    expect(showError).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(6000)
    expect(requests.slice(initial.length)).toEqual(['get /admin/accounts'])
    expect(complianceEvent).toHaveBeenCalledTimes(initial.length + 1)
  })

  it('handles the independent backup-options rejection alongside the proxy list failure', async () => {
    failures.set('/admin/proxies', required)
    failures.set('/admin/proxies/all', required)
    await mountPage(ProxiesView)
    expect(requests.slice().sort()).toEqual(['get /admin/proxies', 'get /admin/proxies/all'])
    expect(complianceEvent).toHaveBeenCalledTimes(2)
    expect(wrapper.getComponent(SourcesAdminListToolbar).props('loading')).toBe(false)
    expect(wrapper.findComponent({ name: 'SourcesAdminLoadError' }).exists()).toBe(true)
  })

  it('retains rows and skips dependent stats when paging is blocked, then allows a manual refresh', async () => {
    await mountPage(AccountsView)
    failures.set('/admin/accounts', required)
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(complianceEvent).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="rows"]').text()).toBe('Sample')
    expect(wrapper.getComponent(AccountTableActions).props('loading')).toBe(false)
    expect(requests.filter(url => url.endsWith('/today-stats/batch'))).toHaveLength(1)
    wrapper.getComponent(AccountTableActions).vm.$emit('refresh')
    await flushPromises()
    expect(complianceEvent).toHaveBeenCalledTimes(2)
    expect(requests.filter(url => url.endsWith('/today-stats/batch'))).toHaveLength(1)
    expect(showError).not.toHaveBeenCalled()
  })

  it.each([
    { status: 423, code: 'OTHER_LOCK' },
    { status: 503, code: 'ADMIN_COMPLIANCE_ACK_REQUIRED' }
  ])('reports unrelated $status / $code failures on both pages', async failure => {
    failures.set('/admin/accounts', failure)
    await mountPage(AccountsView)
    expect(showError).toHaveBeenCalledTimes(1)
    expect(wrapper.getComponent(AccountTableActions).props('loading')).toBe(false)
    wrapper.unmount()
    failures.clear()
    failures.set('/admin/proxies/all', failure)
    await mountPage(ProxiesView)
    expect(wrapper.get('[data-test="rows"]').text()).toBe('Sample')
    expect(showError).toHaveBeenCalledTimes(2)
    expect(complianceEvent).not.toHaveBeenCalled()
  })
})
