import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { ref } from 'vue'
import ProbeSettingsCard from '../ProbeSettingsCard.vue'
import AccountListToolbar from '../../AccountListToolbar.vue'
import type { AccountList } from '../../useAccountList'
import QualityVisibilityDialog from '../QualityVisibilityDialog.vue'
import type { QualityVisibility } from '../visibilityApi'

const client = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
const auth = vi.hoisted(() => ({ isAdmin: true }))
vi.mock('@/api/client', () => ({ apiClient: client }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))

const path = '/admin/accounts/quality-visibility'
const saved: QualityVisibility = { revision: 7, probe_excluded_group_ids: [12], metrics_excluded_group_ids: [8] }
const groups = [
  { id: 12, name: 'Alpha', sort_order: 2, platform: 'openai', status: 'active' },
  { id: 8, name: 'Beta 2', sort_order: 1, platform: 'openai', status: 'active' },
  { id: 5, name: 'Beta 10', sort_order: 1, platform: 'openai', status: 'active' }
]
const i18n = () => createI18n({
  legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false, messages: { zh: {} }
})
const page = () => new DOMWrapper(document.body)
const checkbox = (column: string, id: number) =>
  page().get<HTMLInputElement>('input[name="' + column + '"][value="' + id + '"]')
const listed = () => page().findAll('tbody th').map(th => th.text())
const button = (text: string) => page().findAll<HTMLButtonElement>('button').find(b => b.text() === text)!
async function click(label: string) {
  await button(label).trigger('click')
  await flushPromises()
}
async function render(open = true) {
  const wrapper = mount(QualityVisibilityDialog, {
    attachTo: document.body, props: { open }, global: { plugins: [i18n()] }
  })
  await flushPromises()
  return wrapper
}
enableAutoUnmount(afterEach)
afterEach(() => document.body.replaceChildren())
beforeEach(() => {
  auth.isAdmin = true
  vi.resetAllMocks()
  client.get.mockImplementation(async url => {
    if (url === path) return { data: saved }
    if (url === '/admin/groups/all') return { data: [...groups, { ...groups[0], id: 350, platform: 'anthropic', name: 'Unrelated' }] }
    throw new Error('Unexpected read')
  })
  client.put.mockImplementation(async (_, data) => ({ data: { ...data, revision: data.revision + 1 } }))
})

describe('quality visibility settings', () => {
  it('only offers the independent settings editor to administrators and reads on demand', async () => {
    auth.isAdmin = false
    const card = () => mount(ProbeSettingsCard, { attachTo: document.body, global: { plugins: [i18n()] } })
    const restricted = card()
    expect(restricted.text()).not.toContain('探针与指标分组排除')
    auth.isAdmin = true
    card()
    expect(client.get).not.toHaveBeenCalled()
    await click('探针与指标分组排除')
    await vi.dynamicImportSettled()
    expect(listed()).toHaveLength(3)
    expect(client.get.mock.calls.map(args => args[0])).toEqual([path, '/admin/groups/all'])
    expect(client.get).toHaveBeenCalledWith('/admin/groups/all', { params: { platform: 'openai' } })
    expect(listed().join(' ')).not.toContain('Unrelated')
    await checkbox('probe', 8).setValue(true)
    await click('关闭')
    expect(client.put).not.toHaveBeenCalled()
    expect(client.post).not.toHaveBeenCalled()
  })

  it('sorts and searches without losing hidden selections; each header acts only on matching groups', async () => {
    const wrapper = await render()
    expect(listed()).toEqual(['Beta 10 #5', 'Beta 2 #8', 'Alpha #12'])
    expect(button('保存排除设置').element.disabled).toBe(true)
    expect(checkbox('probe', 12).element.checked).toBe(true)
    expect(checkbox('metrics', 12).element.checked).toBe(false)
    await page().get('select').setValue('name')
    expect(listed()).toEqual(['Alpha #12', 'Beta 2 #8', 'Beta 10 #5'])
    const search = page().get('input[type=search]')
    await search.setValue('bEtA')
    const [probes, metrics] = page().findAll<HTMLInputElement>('thead input')
    expect(probes.element.checked).toBe(false)
    expect(metrics.element.indeterminate).toBe(true)
    await probes.setValue(true)
    expect(checkbox('probe', 5).element.checked).toBe(true)
    expect(checkbox('probe', 8).element.checked).toBe(true)
    expect(checkbox('metrics', 5).element.checked).toBe(false)
    await search.setValue('#8')
    expect(listed()).toEqual(['Beta 2 #8'])
    expect(page().get('thead').text()).toContain('匹配 1 组')
    await metrics.setValue(false)
    await search.setValue('no matches')
    expect(page().text()).toContain('没有匹配的分组')
    expect(probes.element.disabled).toBe(true)
    await click('保存排除设置')
    expect(client.put).toHaveBeenCalledWith(path, { revision: 7, probe_excluded_group_ids: [5, 8, 12], metrics_excluded_group_ids: [] })
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(button('保存排除设置').element.disabled).toBe(true)
    await search.setValue('')
    await checkbox('metrics', 5).setValue(true)
    await click('保存排除设置')
    expect(client.put).toHaveBeenLastCalledWith(path, { revision: 8, probe_excluded_group_ids: [5, 8, 12], metrics_excluded_group_ids: [5] })
    expect(client.post).not.toHaveBeenCalled()
  })

  it('keeps unavailable group IDs until explicitly cleared and forbids adding them elsewhere', async () => {
    client.get.mockResolvedValueOnce({ data: { ...saved, probe_excluded_group_ids: [99] } })
    await render()
    expect(checkbox('metrics', 99).element.disabled).toBe(true)
    await checkbox('metrics', 12).setValue(true)
    await click('保存排除设置')
    expect(client.put).toHaveBeenCalledWith(path, { revision: 7, probe_excluded_group_ids: [99], metrics_excluded_group_ids: [8, 12] })
    await checkbox('probe', 99).setValue(false)
    await click('保存排除设置')
    expect(listed().join('')).not.toContain('#99')
  })

  it('does not turn missing data, failed group reads or stale responses into a blank policy', async () => {
    let resolve!: (data: { data: QualityVisibility }) => void
    client.get.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const wrapper = await render()
    await wrapper.setProps({ open: false })
    client.get.mockResolvedValueOnce({ data: { revision: 0 } })
    await wrapper.setProps({ open: true })
    await flushPromises()
    expect(page().find('table').exists()).toBe(false)
    client.get.mockResolvedValueOnce({ data: saved }).mockRejectedValueOnce(new Error('groups failed'))
    await click('重试')
    expect(page().find('table').exists()).toBe(false)
    await click('重试')
    await checkbox('metrics', 12).setValue(true)
    resolve({ data: saved })
    await flushPromises()
    expect(checkbox('metrics', 12).element.checked).toBe(true)
    expect(client.put).not.toHaveBeenCalled()
  })

  it('locks the draft during save and never retries or overwrites a revision conflict', async () => {
    const wrapper = await render()
    let fail!: (reason: unknown) => void
    client.put.mockReturnValueOnce(new Promise((_, reject) => { fail = reject }))
    await checkbox('probe', 8).setValue(true)
    await click('保存排除设置')
    expect(checkbox('metrics', 8).element.disabled).toBe(true)
    expect(button('关闭').element.disabled).toBe(true)
    fail({ status: 409 })
    await flushPromises()
    expect(page().get('[role=alert]').text()).toContain('设置已在别处更新')
    expect(checkbox('probe', 8).element.checked).toBe(true)
    expect(button('保存排除设置')).toBeUndefined()
    await click('重新载入')
    expect(checkbox('probe', 8).element.checked).toBe(false)
    expect(client.put).toHaveBeenCalledOnce()
    expect(wrapper.emitted('changed')).toBeUndefined()
  })

  it('pauses account polling while open and refreshes only the quality batch after a successful toolbar save', async () => {
    const reload = vi.fn()
    const list = {
      params: { search: '' }, groups: ref([]), balances: { refreshing: ref(false), supportsRefresh: ref(false) },
      selection: { selectedCount: ref(0) }, columns: { cols: ref([]), toggleableColumns: ref([]) },
      refresh: {}, quality: { reload, metrics: { windowHours: ref(6) } }
    } as unknown as AccountList
    const wrapper = mount(AccountListToolbar, {
      props: { list }, attachTo: document.body,
      global: { plugins: [i18n()], stubs: {
        AccountTableActions: { template: '<div><slot name="after" /></div>' }, AccountTableFilters: true
      } }
    })
    await click('admin.accounts.moreActions')
    await click('探针与指标分组排除')
    await vi.dynamicImportSettled()
    expect(wrapper.emitted('menuChange')?.at(-1)).toEqual([true])
    expect(wrapper.emitted('tool')).toBeUndefined()
    expect(reload).not.toHaveBeenCalled()
    await checkbox('metrics', 5).setValue(true)
    await click('保存排除设置')
    expect(reload).toHaveBeenCalledOnce()
    await click('关闭')
    expect(wrapper.emitted('menuChange')?.at(-1)).toEqual([false])
  })
})
