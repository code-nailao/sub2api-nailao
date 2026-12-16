import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { routeLocationKey, START_LOCATION } from 'vue-router'
import AuditLogView from '../AuditLogView.vue'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import Pagination from '@/components/common/Pagination.vue'

const { list, clear, getStatus, showError } = vi.hoisted(() => ({
  list: vi.fn(), clear: vi.fn(), getStatus: vi.fn(), showError: vi.fn()
}))
vi.mock('@/api/admin', () => ({ adminAPI: { audit: { list, clear } } }))
vi.mock('@/api', () => ({ totpAPI: { getStatus } }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showError }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

enableAutoUnmount(afterEach)

function openAudit() {
  return mount(AuditLogView, {
    attachTo: document.body,
    global: {
      provide: { [routeLocationKey]: START_LOCATION },
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        BaseDialog: true, ConfirmDialog: true, Icon: true, Pagination: true
      }
    }
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  list.mockReset().mockResolvedValue({ items: [], total: 0 })
})

describe('admin audit queries', () => {
  it('retries the failed page with the existing criteria and never enters the clear flow', async () => {
    list.mockResolvedValue({ items: [{ id: 1, action: 'Read', status_code: 200 }], total: 50 })
    const wrapper = openAudit()
    await flushPromises()
    expect(wrapper.get('table').isVisible()).toBe(true)
    const query = wrapper.get('#audit-q')
    await query.setValue('  inspect  ')
    await query.trigger('keyup.enter')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'inspect', page: 1 }))
    list.mockRejectedValueOnce(new Error('unavailable'))
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.audit.loadFailed')
    expect(wrapper.get('table').isVisible()).toBe(false)
    expect(wrapper.findComponent(Pagination).exists()).toBe(false)

    await wrapper.getComponent(SourcesAdminLoadError).get('button').trigger('click')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'inspect', page: 2 }))
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('table').isVisible()).toBe(true)
    expect(wrapper.getComponent(Pagination).props('page')).toBe(2)
    expect(clear).not.toHaveBeenCalled()
    expect(getStatus).not.toHaveBeenCalled()
  })

  it('ignores a late failure after a newer search has returned an empty result', async () => {
    let reject!: (reason: Error) => void
    list.mockReturnValueOnce(new Promise((_, fail) => { reject = fail }))
    const wrapper = openAudit()
    await wrapper.get('#audit-action').setValue('filtered')
    await wrapper.get('#audit-action').trigger('keyup.enter')
    await flushPromises()
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ action: 'filtered' }))
    reject(new Error('obsolete'))
    await flushPromises()
    expect(wrapper.text()).toContain('admin.audit.empty')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(showError).not.toHaveBeenCalled()
  })
})
