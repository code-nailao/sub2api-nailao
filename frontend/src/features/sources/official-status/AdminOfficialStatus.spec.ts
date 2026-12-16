import { ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { VueDraggable } from 'vue-draggable-plus'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ChannelMonitorView from '@/views/admin/ChannelMonitorView.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { PROVIDERS } from '@/constants/channelMonitor'
import AdminOfficialStatus from './AdminOfficialStatus.vue'
import { STATUS_FEED, type AdminStatusConfig, type AdminStatusItem } from './AdminStatus'

const { api, legacy, list } = vi.hoisted(() => ({
  api: { get: vi.fn(), put: vi.fn() }, legacy: vi.fn(), list: vi.fn(),
}))
vi.mock('@/api/client', () => ({ apiClient: api, default: api }))
vi.mock('@/api/admin', () => ({ adminAPI: { channelMonitor: { list } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@/utils/featureFlags', () => ({ isChannelMonitorV1Mode: legacy }))
vi.mock('@/features/channel-monitor-v2/MonitorSettingsPanel.vue', () => ({
  default: { template: '<div data-v2 />' },
}))
const locale = ref('en')
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({
    locale,
    t: (key: string, params?: { name: string }) => params ? key + ' ' + params.name : key,
  }),
}))

const endpoint = '/admin/official-status'
const path = '/admin/channels/monitor'
const first: AdminStatusItem = {
  id: 'page_a', name: 'A', group: 'global', platform: PROVIDERS[0],
  url: 'https://one.invalid/status', feed: STATUS_FEED, enabled: true,
}
const second: AdminStatusItem = {
  id: 'page-b', name: 'B', group: 'regional', platform: '',
  url: 'https://two.invalid', feed: '', enabled: false,
}
function config(items = [first, second]): AdminStatusConfig {
  return { enabled: true, items, revision: 'r1' }
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  locale.value = 'en'
  legacy.mockReturnValue(false)
  list.mockResolvedValue({ items: [], total: 0 })
  api.get.mockResolvedValue({ data: config() })
  api.put.mockImplementation(async (_, body) => ({ data: { ...body, revision: 'r2' } }))
})

async function view(url = path) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path, component: ChannelMonitorView }] })
  await router.push(url)
  const wrapper = mount(ChannelMonitorView, {
    global: {
      plugins: [router],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' }, TablePageLayout: true,
        MonitorFormDialog: true, MonitorTemplateManagerDialog: true, MonitorOrderDialog: true,
        MonitorRunResultDialog: true, ConfirmDialog: true,
      },
    },
  })
  await flushPromises()
  return { wrapper, router }
}

async function panel() {
  const wrapper = mount(AdminOfficialStatus, { attachTo: document.body, global: { stubs: { teleport: true } } })
  await flushPromises()
  return wrapper
}

const rows = (wrapper: VueWrapper) => wrapper.findAll('[data-status-id]').map(row => row.attributes('data-status-id'))
const add = 'header .btn-secondary'
const save = 'header .btn-primary'
const toggle = 'header [role="switch"]'
const confirm = '[role="dialog"] .modal-footer button:last-child'
const cancel = '[role="dialog"] .modal-footer button:first-child'

async function choose(wrapper: VueWrapper, id: string, label: string) {
  await wrapper.get('#official-' + id).trigger('click')
  await wrapper.findAll('[role="option"]').find(option => option.text() === label)!.trigger('click')
}

describe('Channel monitor official tab', () => {
  it('loads only on entry, preserves the query and hash, and releases the panel on exit', async () => {
    const { wrapper, router } = await view(path + '?other=keep#settings')
    expect(wrapper.find('[data-v2]').exists()).toBe(true)
    expect(api.get).not.toHaveBeenCalled()
    const tabs = wrapper.findAll('[role="tab"]')
    await tabs[2].trigger('click')
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledTimes(1))
    expect(api.get).toHaveBeenCalledWith(endpoint, expect.objectContaining({ signal: expect.any(AbortSignal) }))
    expect(router.currentRoute.value.fullPath).toBe(path + '?other=keep&tab=official#settings')
    expect(tabs[2].attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-v2]').exists()).toBe(false)
    expect(list).not.toHaveBeenCalled()

    await tabs[1].trigger('click')
    await flushPromises()
    expect(list).toHaveBeenCalledTimes(1)
    expect(wrapper.findComponent(AdminOfficialStatus).exists()).toBe(false)
    await tabs[0].trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-v2]').exists()).toBe(true)
    expect(api.get).toHaveBeenCalledTimes(1)
  })

  it('honors a direct link even in V1 mode and follows later route changes', async () => {
    locale.value = 'zh-CN'
    legacy.mockReturnValue(true)
    const { wrapper, router } = await view(path + '?tab=official')
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledTimes(1))
    expect(wrapper.get('[aria-selected="true"]').text()).toBe('厂商官方状态')
    expect(wrapper.text()).toContain('不映射')
    expect(wrapper.text()).toContain('仅跳转')
    expect(wrapper.text()).toContain('同步状态')
    expect(list).not.toHaveBeenCalled()
    await router.replace(path + '?tab=unknown')
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('cancels an unfinished read on exit and ignores it on the next visit', async () => {
    let resolve!: (value: { data: AdminStatusConfig }) => void
    api.get.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const { wrapper, router } = await view(path + '?tab=official')
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledTimes(1))
    const signal = api.get.mock.calls[0][1].signal
    expect(wrapper.get('section header .btn-primary').attributes('disabled')).toBeDefined()
    await router.replace(path)
    expect(signal.aborted).toBe(true)
    await router.replace(path + '?tab=official')
    resolve({ data: config([]) })
    await flushPromises()
    expect(rows(wrapper)).toEqual([first.id, second.id])
    expect(api.get).toHaveBeenCalledTimes(2)
  })
})

describe('Official status configuration', () => {
  it('toggles the same dialog layers for transitions and resets drafts on every opening', async () => {
    const wrapper = await panel()
    const layers = () => wrapper.findAllComponents(BaseDialog)
    const initial = layers()
    expect(initial).toHaveLength(3)
    expect(layers().every(layer => !layer.props('show'))).toBe(true)
    for (const selector of [add, '[aria-label="common.edit · A"]', '[aria-label="common.delete · A"]', add]) {
      await wrapper.get(selector).trigger('click')
      const active = layers().filter(layer => layer.props('show'))
      expect(active).toHaveLength(1)
      expect(initial.some(layer => layer.props('show'))).toBe(true)
      if (selector === add) {
        expect(wrapper.get<HTMLInputElement>('#official-name').element.value).toBe('')
        expect(wrapper.get('#official-name').attributes('aria-invalid')).not.toBe('true')
        await wrapper.get(confirm).trigger('click')
        await wrapper.get('#official-name').setValue('Unsaved')
      } else if (selector.includes('edit')) {
        expect(wrapper.get<HTMLInputElement>('#official-name').element.value).toBe(first.name)
      }
      await wrapper.get(cancel).trigger('click')
      expect(layers().every(layer => !layer.props('show'))).toBe(true)
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    }
    expect(api.put).not.toHaveBeenCalled()
  })

  it('keeps toggles and ordering local until save, then uses the returned document and revision', async () => {
    const wrapper = await panel()
    const link = wrapper.get('[data-status-id="page_a"] a')
    expect(link.attributes()).toMatchObject({ href: first.url, target: '_blank', rel: 'noopener noreferrer' })
    expect(wrapper.text()).toContain('monitorCommon.providers.' + first.platform)
    expect(wrapper.text()).toContain('Unmapped')
    expect(wrapper.text()).toContain('Sync status')
    expect(wrapper.get(save).attributes('disabled')).toBeDefined()
    expect(wrapper.get('[aria-label="admin.channelMonitor.moveUp A"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[aria-label="admin.channelMonitor.moveDown A"]').trigger('click')
    expect(rows(wrapper)).toEqual([second.id, first.id])
    await wrapper.get('[aria-label="admin.channelMonitor.moveUp A"]').trigger('click')
    expect(rows(wrapper)).toEqual([first.id, second.id])
    wrapper.getComponent(VueDraggable).vm.$emit('update:modelValue', [{ ...second }, { ...first }])
    await wrapper.get(toggle).trigger('click')
    await wrapper.get('[aria-label="Enable · A"]').trigger('click')
    expect(api.put).not.toHaveBeenCalled()
    const expected = { ...config([second, { ...first, enabled: false }]), enabled: false }
    api.put.mockResolvedValueOnce({ data: { ...expected, revision: 'r2', items: [{ ...second, name: 'Updated' }, expected.items[1]] } })
    await wrapper.get(save).trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith(endpoint, expected)
    expect(wrapper.text()).toContain('Updated')
    expect(wrapper.get(save).attributes('disabled')).toBeDefined()
    await wrapper.get(toggle).trigger('click')
    await wrapper.get(save).trigger('click')
    expect(api.put.mock.lastCall![1].revision).toBe('r2')
    expect(api.get).toHaveBeenCalledTimes(1)
  })

  it('validates the dialog, creates a UUID, preserves it when editing, and confirms removal', async () => {
    api.get.mockResolvedValue({ data: config([]) })
    const wrapper = await panel()
    expect(wrapper.text()).toContain('No provider pages configured')
    await wrapper.get(add).trigger('click')
    await wrapper.get('#official-url').setValue('http://one.invalid')
    await wrapper.get(confirm).trigger('click')
    expect(wrapper.get('#official-name').attributes('aria-invalid')).toBe('true')
    expect(wrapper.get('#official-url').attributes('aria-invalid')).toBe('true')
    await wrapper.get('#official-name').setValue('  A  ')
    await wrapper.get('#official-url').setValue(first.url)
    await choose(wrapper, 'group', 'Gateways')
    await choose(wrapper, 'platform', 'monitorCommon.providers.' + first.platform)
    await choose(wrapper, 'feed', 'Sync status')
    await wrapper.get(confirm).trigger('click')
    const id = rows(wrapper)[0]
    expect(id).toMatch(/^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/)
    expect(api.put).not.toHaveBeenCalled()
    await wrapper.get(save).trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith(endpoint, config([{ ...first, id, group: 'gateway' }]))

    await wrapper.get('[aria-label="common.edit · A"]').trigger('click')
    await wrapper.get('#official-name').setValue('Cancelled')
    await wrapper.get(cancel).trigger('click')
    expect(wrapper.get(save).attributes('disabled')).toBeDefined()
    await wrapper.get('[aria-label="common.edit · A"]').trigger('click')
    await wrapper.get('#official-name').setValue('B')
    await wrapper.get('#official-url').setValue(second.url)
    await choose(wrapper, 'group', 'China')
    await choose(wrapper, 'platform', 'Unmapped')
    await choose(wrapper, 'feed', 'Link only')
    await wrapper.get('form [role="switch"]').trigger('click')
    await wrapper.get(confirm).trigger('click')
    await wrapper.get(save).trigger('click')
    await flushPromises()
    expect(api.put.mock.lastCall![1]).toEqual({ ...config([{ ...second, id }]), revision: 'r2' })

    await wrapper.get('[aria-label="common.delete · B"]').trigger('click')
    await wrapper.get(cancel).trigger('click')
    expect(rows(wrapper)).toEqual([id])
    await wrapper.get('[aria-label="common.delete · B"]').trigger('click')
    await wrapper.get(confirm).trigger('click')
    expect(rows(wrapper)).toEqual([])
    await wrapper.get(save).trigger('click')
    expect(api.put.mock.lastCall![1].items).toEqual([])
  })

  it('includes disabled pages in the limit and permits editing at capacity', async () => {
    api.get.mockResolvedValue({ data: config(Array.from({ length: 32 }, (_, n) => ({ ...second, id: String(n) }))) })
    const wrapper = await panel()
    expect(wrapper.get(add).attributes('disabled')).toBeDefined()
    await wrapper.get('[aria-label="common.edit · B"]').trigger('click')
    expect(wrapper.find('#official-url').exists()).toBe(true)
    await wrapper.get(cancel).trigger('click')
    await wrapper.get('[aria-label="common.delete · B"]').trigger('click')
    await wrapper.get(confirm).trigger('click')
    expect(wrapper.get(add).attributes('disabled')).toBeUndefined()
  })

  it('keeps the draft and original revision through a failed save and blocks double submission', async () => {
    let reject!: () => void
    api.put.mockReturnValueOnce(new Promise((_, fail) => { reject = () => fail({ status: 503 }) }))
    const wrapper = await panel()
    await wrapper.get(toggle).trigger('click')
    await wrapper.get(save).trigger('click')
    expect(wrapper.get(toggle).attributes('disabled')).toBeDefined()
    expect(wrapper.get(add).attributes('disabled')).toBeDefined()
    await wrapper.get(save).trigger('click')
    expect(api.put).toHaveBeenCalledTimes(1)
    reject()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('Save failed')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    await wrapper.get(save).trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenLastCalledWith(endpoint, { ...config(), enabled: false })
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('requires explicit reload on conflict and keeps changes if that read fails', async () => {
    api.put.mockRejectedValueOnce({ status: 409 })
    const wrapper = await panel()
    await wrapper.get('[aria-label="admin.channelMonitor.moveDown A"]').trigger('click')
    await wrapper.get(save).trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('Someone else updated')
    expect(wrapper.get(save).attributes('disabled')).toBeDefined()
    await wrapper.get('[role="alert"] button').trigger('click')
    await wrapper.get(cancel).trigger('click')
    expect(api.get).toHaveBeenCalledTimes(1)
    api.get.mockRejectedValueOnce({ status: 503 })
    await wrapper.get('[role="alert"] button').trigger('click')
    await wrapper.get(confirm).trigger('click')
    await flushPromises()
    expect(rows(wrapper)).toEqual([second.id, first.id])
    expect(wrapper.get(save).attributes('disabled')).toBeDefined()
    api.get.mockResolvedValueOnce({ data: { ...config([first]), revision: 'fresh' } })
    await wrapper.get('[role="alert"] button').trigger('click')
    await wrapper.get(confirm).trigger('click')
    await flushPromises()
    expect(rows(wrapper)).toEqual([first.id])
    expect(api.put).toHaveBeenCalledTimes(1)
    await wrapper.get(toggle).trigger('click')
    await wrapper.get(save).trigger('click')
    expect(api.put.mock.lastCall![1].revision).toBe('fresh')
  })

  it('prevents partial overwrites after bad reads and can retry from the same tab', async () => {
    api.get.mockRejectedValueOnce({ status: 503 })
      .mockResolvedValueOnce({ data: config([{ ...first, id: 'INVALID' }]) })
      .mockResolvedValueOnce({ data: config([{ ...first, feed: '/other' }]) })
      .mockResolvedValueOnce({ data: config([{ ...first, url: 'javascript:void(0)' }]) })
      .mockResolvedValueOnce({ data: { ...config(), revision: undefined } })
    const wrapper = await panel()
    for (let attempt = 0; attempt < 5; attempt++) {
      expect(wrapper.get(save).attributes('disabled')).toBeDefined()
      expect(wrapper.get(add).attributes('disabled')).toBeDefined()
      expect(rows(wrapper)).toEqual([])
      await wrapper.get('button:not([disabled])').trigger('click')
      await flushPromises()
    }
    expect(rows(wrapper)).toEqual([first.id, second.id])
    expect(api.put).not.toHaveBeenCalled()
  })
})
