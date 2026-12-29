import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/sourcesBalance'
import WalletManagementDrawer from '../WalletManagementDrawer.vue'
import type { WalletSettingsView } from '../types'

const api = vi.hoisted(() => ({ get: vi.fn(), save: vi.fn(), unlink: vi.fn(), verify: vi.fn(), preview: vi.fn(), summaries: vi.fn() }))
vi.mock('../api', () => ({ walletManagementAPI: api, balanceAPI: { summaries: api.summaries } }))
vi.mock('../BalanceDrawer.vue', () => ({ default: { name: 'BalanceDrawerStub', emits: ['changed'], template: '<div data-testid="query-panel">Query panel</div>' } }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, args: Record<string, unknown> = {}) => {
    const value = key.split('.').reduce<unknown>((item, part) => (item as Record<string, unknown>)?.[part], zh)
    return String(value ?? key).replace(/\{(\w+)\}/g, (_, name: string) => String(args[name] ?? name))
  } })
}))


function fixture(): WalletSettingsView {
  return { wallet: { id: 'sub:fixture', revision: 2, name: '秋 · Vulcan', provider: 'sub', representative_id: 1,
    alert: { enabled: false, threshold: '100', unit: 'USD', recipients: [], use_default_recipients: true, repeat_hours: 0, notify_recovery: false } },
    balance: { status: 'ready', remaining: '2162.48', unit: 'USD', checked_at: '2026-10-25T06:00:00Z', stale: false },
    members: [{ id: 1, name: 'Plus', platform: 'openai', site: 'wallet.example', wallet_id: 'sub:fixture', verified: true, needs_confirmation: false }],
    candidates: [{ id: 1, name: 'Plus', platform: 'openai', site: 'wallet.example', wallet_id: 'sub:fixture', verified: true, needs_confirmation: false },
      { id: 2, name: 'Pro', platform: 'openai', site: 'direct.example', verified: true, needs_confirmation: false },
      { id: 3, name: 'Other wallet', platform: 'openai', site: 'wallet.example', wallet_id: 'sub:other', verified: true, needs_confirmation: false }],
    wallets: [], default_recipients: ['admin@example.invalid'], deliveries: [], bridge_ready: true }
}
function render(options: { initialTab?: 'alerts' | 'members' | 'query'; initialMemberIds?: number[] } = { initialTab: 'alerts' }) {
  return mount(WalletManagementDrawer, { props: { account: { id: 1, name: 'Plus', type: 'apikey', platform: 'openai' }, ...options },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
      stubs: { BaseDialog: { template: '<section><slot /><slot name="footer" /></section>' } } } })
}
describe('shared wallet management', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-10-25T06:02:00Z'))
    Object.values(api).forEach(mock => mock.mockReset())
    api.get.mockResolvedValue(fixture())
    api.save.mockResolvedValue(fixture().wallet)
    api.summaries.mockResolvedValue([{ account_id: 1, supported: true, status: 'ready', wallet_id: 'sub:fixture' }])
  })
  afterEach(() => vi.useRealTimers())

  it('opens query settings by default, including after closing and reopening', async () => {
    const wrapper = render({})
    await flushPromises()
    expect(wrapper.get('#wallet-tab-query').attributes('aria-selected')).toBe('true')
    await wrapper.get('#wallet-tab-alerts').trigger('click')
    await wrapper.setProps({ account: null })
    await wrapper.setProps({ account: { id: 1, name: 'Plus', type: 'apikey', platform: 'openai' } })
    await flushPromises()
    expect(wrapper.get('#wallet-tab-query').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('can add a recipient when the server returns no default addresses', async () => {
    api.get.mockResolvedValue({ ...fixture(), default_recipients: null })
    const wrapper = render({})
    try {
      await flushPromises()
      expect(wrapper.get('#wallet-tab-query').attributes('aria-selected')).toBe('true')
      await wrapper.get('#wallet-tab-alerts').trigger('click')
      const panel = wrapper.get('#wallet-panel-alerts')
      expect(panel.text()).toContain(zh.sourcesBalance.management.noDefaultRecipients)

      await panel.get('[role="switch"]').trigger('click')
      const address = 'manual@example.invalid'
      const email = panel.get('input[type="email"]')
      await email.setValue(address)
      await email.trigger('keydown', { key: 'Enter' })
      expect(panel.text()).toContain(address)
      await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click')
      await flushPromises()
      expect(api.save.mock.calls[0]?.[1].alert).toMatchObject({ enabled: true, recipients: [address] })
    } finally {
      wrapper.unmount()
    }
  })

  it('separates query configuration actions from wallet saving', async () => {
    const wrapper = render({})
    await flushPromises()
    expect(wrapper.find('[data-testid="wallet-save-settings"]').exists()).toBe(false)
    await wrapper.get('#wallet-tab-members').trigger('click')
    expect(wrapper.find('[data-testid="wallet-save-settings"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('requires fresh raw verification and agreement after changing a shared query identity', async () => {
    const original = fixture()
    original.candidates[1].wallet_id = original.wallet.id
    original.members.push(original.candidates[1])
    api.get.mockResolvedValue(original)
    const wrapper = render({}); await flushPromises()
    await wrapper.get('#wallet-tab-members').trigger('click')
    const confirmation = wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!
    expect((confirmation.element as HTMLInputElement).checked).toBe(true)
    await confirmation.setValue(false)
    await confirmation.setValue(true)
    await wrapper.get('#wallet-tab-query').trigger('click')
    const changed = {
      account_id: 1, provider: 'sub', wallet_id: original.wallet.id, status: 'rebind_required',
      balance: null, error: 'wallet_rebind_required'
    }
    const updated = { ...original, balance: { status: 'rebind_required', error: 'wallet_rebind_required', stale: false },
      candidates: original.candidates.map(candidate => candidate.id === 1 ? { ...candidate, needs_confirmation: true } : candidate) }
    api.get.mockResolvedValue(updated)
    wrapper.findComponent({ name: 'BalanceDrawerStub' }).vm.$emit('changed', changed)
    await flushPromises()
    expect(wrapper.get('[data-testid="wallet-rebind-next"]').text()).toContain('请先验证')
    expect(api.save).not.toHaveBeenCalled()
    await wrapper.get('#wallet-tab-members').trigger('click')
    expect((wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!.element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="wallet-save-settings"]').attributes('disabled')).toBeDefined()
    await wrapper.get('#wallet-tab-query').trigger('click')
    api.verify.mockResolvedValue({ ...original.balance, remaining: '200', checked_at: '2026-10-25T06:01:00Z' })
    await wrapper.get('[data-testid="wallet-verify-channel"]').trigger('click'); await flushPromises()
    expect(api.verify).toHaveBeenCalledWith(1, expect.any(AbortSignal))
    expect(wrapper.get('[data-testid="wallet-rebind-next"]').text()).toContain('查询渠道已验证')
    await wrapper.get('[data-testid="wallet-rebind-next"]').get('button').trigger('click')
    expect(wrapper.get('[data-testid="wallet-save-settings"]').attributes('disabled')).toBeDefined()
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!.setValue(true)
    expect(api.save).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ members: [1, 2], representative_id: 1, confirm_shared: true })
    wrapper.unmount()
  })

  it('can configure queries and return to the merge draft without unrelated tabs', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0; value.balance.stale = true
    value.members[0].wallet_id = undefined; value.candidates[0].wallet_id = undefined
    api.get.mockResolvedValue(value)
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2] })
    await flushPromises()
    const name = wrapper.get('#wallet-panel-members input[maxlength="160"]')
    await name.setValue('Shared fixture')
    await wrapper.findAll('button').find(button => button.text() === '查询设置')!.trigger('click')
    expect(wrapper.find('[role="tablist"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="wallet-save-settings"]').exists()).toBe(false)
    await wrapper.get('[data-testid="merge-back"]').trigger('click')
    expect((wrapper.get('#wallet-panel-members input[maxlength="160"]').element as HTMLInputElement).value).toBe('Shared fixture')
    expect(wrapper.text()).toContain('已选择 2 个')
    expect(api.save).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('explains the required merge step and refuses a one-channel merge', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0
    value.members[0].wallet_id = undefined; value.candidates[0].wallet_id = undefined
    api.get.mockResolvedValue(value)
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2] })
    await flushPromises()
    expect(wrapper.get('[data-testid="merge-blocker"]').text()).toContain('请勾选确认')
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]')[1].setValue(false)
    expect(wrapper.get('[data-testid="merge-blocker"]').text()).toContain('至少选择两个渠道')
    expect(wrapper.get('[data-testid="wallet-save-settings"]').attributes('disabled')).toBeDefined()
    expect(api.save).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('labels stale balances honestly and explains why verification is needed', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0; value.balance.stale = true
    value.members[0].wallet_id = undefined; value.candidates[0].wallet_id = undefined
    api.get.mockResolvedValue(value)
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2] })
    await flushPromises()
    expect(wrapper.text()).toContain('已过期')
    expect(wrapper.text()).not.toContain('余额已更新')
    expect(wrapper.get('[data-testid="merge-blocker"]').text()).toContain('请先验证')
    wrapper.unmount()
  })

  it('rejects expired successful verification even if the response stale flag is false', async () => {
    vi.setSystemTime(new Date('2026-10-25T06:13:00Z'))
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0
    value.members[0].wallet_id = undefined; value.candidates[0].wallet_id = undefined
    api.get.mockResolvedValue(value)
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2] })
    await flushPromises()
    expect(wrapper.text()).toContain('已过期')
    expect(wrapper.get('[data-testid="merge-blocker"]').text()).toContain('请先验证')
    expect(wrapper.get('[data-testid="wallet-save-settings"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('keeps merge candidates focused and exposes other channels only on request', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0
    value.members[0].wallet_id = undefined; value.candidates[0].wallet_id = undefined
    api.get.mockResolvedValue(value)
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2] })
    await flushPromises()
    expect(wrapper.text()).toContain('确认合并')
    expect(wrapper.text()).not.toContain('Other wallet')
    expect(wrapper.find('input[type="search"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="merge-representative"]').exists()).toBe(true)
    await wrapper.get('[data-testid="wallet-other-channels"]').trigger('click')
    expect(wrapper.text()).toContain('Other wallet')
    expect(wrapper.find('input[type="search"]').exists()).toBe(true)
    expect(api.save).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('prefills overview candidates without saving or verifying until explicitly confirmed', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0
    value.members[0].wallet_id = undefined
    value.candidates[0].wallet_id = undefined
    api.get.mockResolvedValue(value)
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2, 3, 999] })
    await flushPromises()
    expect(wrapper.find('[role="tablist"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="wallet-summary"]').exists()).toBe(false)
    expect(wrapper.find('#wallet-panel-members').exists()).toBe(true)
    const choices = wrapper.findAll('#wallet-panel-members input[type="checkbox"]')
    expect((choices[0].element as HTMLInputElement).checked).toBe(true)
    expect((choices[1].element as HTMLInputElement).checked).toBe(true)
    expect((choices[2].element as HTMLInputElement).checked).toBe(false)
    expect(choices[2].attributes('disabled')).toBeDefined()
    expect(api.save).not.toHaveBeenCalled()
    expect(api.verify).not.toHaveBeenCalled()
    const save = wrapper.get('[data-testid="wallet-save-settings"]')
    expect(save.attributes('disabled')).toBeDefined()
    await choices.at(-1)!.setValue(true)
    await save.trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ members: [1, 2], confirm_shared: true, representative_id: 1 })
    wrapper.unmount()
  })

  it('does not apply stale overview suggestions to an already managed wallet', async () => {
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2] })
    await flushPromises()
    const choices = wrapper.findAll('#wallet-panel-members input[type="checkbox"]')
    expect((choices[1].element as HTMLInputElement).checked).toBe(false)
    expect(api.save).not.toHaveBeenCalled()
    expect(api.verify).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('retains balance verification requirements for the overview shortcut', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0
    value.members[0].wallet_id = undefined; value.candidates[0].wallet_id = undefined
    value.balance.stale = true
    api.get.mockResolvedValue(value)
    const wrapper = render({ initialTab: 'members', initialMemberIds: [1, 2] })
    await flushPromises()
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!.setValue(true)
    const save = wrapper.get('[data-testid="wallet-save-settings"]')
    expect(save.attributes('disabled')).toBeDefined()
    expect(api.save).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('saves explicit alert settings without leaking server-only alarm state', async () => {
    const value = fixture()
    Object.assign(value.wallet, { alarm: { low: true }, updated_at: 'server-only' })
    api.get.mockResolvedValue(value)
    const wrapper = render(); await flushPromises()
    await wrapper.get('[role="switch"]').trigger('click')
    await wrapper.get('input[type="number"]').setValue('150')
    await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click')
    await flushPromises()
    const sent = api.save.mock.calls[0][1]
    expect(sent.alert.enabled).toBe(true)
    expect(sent.alert.threshold).toBe('150')
    expect(sent.members).toEqual([1])
    expect(sent.alarm).toBeUndefined()
    expect(sent.updated_at).toBeUndefined()
    expect(wrapper.text()).toContain('设置已保存')
    wrapper.unmount()
  })
  it('adopts the saved wallet before rereading and lets the user retry a failed read', async () => {
    const initial = fixture()
    const saved = { ...initial.wallet, revision: initial.wallet.revision + 1, name: 'Saved wallet' }
    api.save.mockResolvedValueOnce(saved)
    api.summaries.mockRejectedValue(new Error('summary unavailable'))
    let failRead: (error: Error) => void = () => {}
    api.get.mockResolvedValueOnce(initial).mockImplementationOnce(() => new Promise((_resolve, reject) => { failRead = reject }))
      .mockResolvedValue({ ...initial, wallet: saved })
    const wrapper = render({ initialTab: 'members' })
    try {
      await flushPromises()
      await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click')
      await flushPromises()
      expect(wrapper.text()).toContain(zh.sourcesBalance.management.saved)
      expect(wrapper.emitted('reload')).toHaveLength(1)
      expect(wrapper.get('[data-testid="wallet-summary"]').text()).toContain(saved.name)
      expect(api.get).toHaveBeenCalledTimes(2)

      failRead(new Error('settings unavailable'))
      await flushPromises()
      expect(wrapper.text()).toContain(zh.sourcesBalance.management.saved)
      expect(wrapper.text()).toContain(zh.sourcesBalance.management.postWriteReadFailed)
      expect(wrapper.text()).not.toContain(zh.sourcesBalance.errors.unavailable)
      expect(wrapper.get('[data-testid="wallet-save-settings"]').attributes('disabled')).toBeDefined()
      const retry = wrapper.findAll('button').find(button => button.text() === zh.sourcesBalance.loadRetry)!
      await retry.trigger('click')
      await flushPromises()
      expect(api.save).toHaveBeenCalledTimes(1)
      expect(api.get).toHaveBeenCalledTimes(3)
      expect(wrapper.text()).not.toContain(zh.sourcesBalance.loadRetry)

      await wrapper.get('#wallet-panel-members input[maxlength="160"]').setValue('Next edit')
      await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click')
      await flushPromises()
      expect(api.save.mock.calls[1][1]).toMatchObject({ revision: saved.revision, name: 'Next edit', expected_name: saved.name })
    } finally {
      wrapper.unmount()
    }
  })

  it('does not offer to unlink again if the write succeeds but the new wallet cannot be read', async () => {
    const initial = fixture()
    const current = initial.members[0]
    const representative = initial.candidates[1]
    initial.wallet.representative_id = representative.id
    representative.wallet_id = initial.wallet.id
    initial.members.push(representative)
    const detached = { ...initial, wallet: { ...initial.wallet, id: '', revision: 0, name: current.name },
      balance: { status: 'pending', stale: false }, members: [{ ...current, wallet_id: undefined }],
      candidates: [{ ...current, wallet_id: undefined }, ...initial.candidates.slice(1)] }
    api.unlink.mockResolvedValueOnce(undefined)
    api.summaries.mockRejectedValue(new Error('summary unavailable'))
    api.get.mockResolvedValueOnce(initial).mockRejectedValueOnce(new Error('settings unavailable')).mockResolvedValue(detached)
    const wrapper = render({ initialTab: 'members' })
    try {
      await flushPromises()
      const unlinkText = zh.sourcesBalance.management.unlinkCurrent
      await wrapper.findAll('button').find(button => button.text() === unlinkText)!.trigger('click')
      await flushPromises()
      expect(wrapper.text()).toContain(zh.sourcesBalance.management.unlinked)
      expect(wrapper.text()).toContain(zh.sourcesBalance.management.postWriteReadFailed)
      expect(wrapper.emitted('reload')).toHaveLength(1)
      expect(wrapper.text()).not.toContain(zh.sourcesBalance.errors.unavailable)
      expect(wrapper.text()).not.toContain(unlinkText)
      expect(wrapper.find('[data-testid="wallet-summary"]').exists()).toBe(false)

      await wrapper.findAll('button').find(button => button.text() === zh.sourcesBalance.loadRetry)!.trigger('click')
      await flushPromises()
      expect(api.unlink).toHaveBeenCalledTimes(1)
      expect(api.get).toHaveBeenCalledTimes(3)
      expect(wrapper.get('[data-testid="wallet-summary"]').text()).toContain(current.name)
      expect(wrapper.text()).not.toContain(unlinkText)
    } finally {
      wrapper.unmount()
    }
  })

  it('reports a rejected write without refreshing or discarding the draft', async () => {
    api.save.mockRejectedValueOnce({ error: 'wallet_settings_changed' })
    const wrapper = render({ initialTab: 'members' })
    try {
      await flushPromises()
      const name = wrapper.get('#wallet-panel-members input[maxlength="160"]')
      await name.setValue('Unsaved edit')
      await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[role="alert"]').text()).toBe(zh.sourcesBalance.errors.conflict)
      expect(wrapper.emitted('reload')).toBeUndefined()
      expect(api.get).toHaveBeenCalledTimes(1)
      expect((name.element as HTMLInputElement).value).toBe('Unsaved edit')
    } finally {
      wrapper.unmount()
    }
  })

  it('requires shared-wallet confirmation and disables conflicting channels', async () => {
    const wrapper = render(); await flushPromises()
    await wrapper.get('#wallet-tab-members').trigger('click')
    const choices = wrapper.findAll('#wallet-panel-members input[type="checkbox"]')
    expect(choices[2].attributes('disabled')).toBeDefined()
    await choices[1].setValue(true)
    const save = wrapper.get('[data-testid="wallet-save-settings"]')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!.setValue(true)
    await save.trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1].members).toEqual([1, 2])
    expect(api.save.mock.calls[0][1].confirm_shared).toBe(true)
    wrapper.unmount()
  })
  it('saves administrator runway messages separately from the mail rule', async () => {
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[aria-label="预计耗尽时通知管理员"]').trigger('click')
    await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click')
    await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ runway_inbox: true, alert: { enabled: false } })
    wrapper.unmount()
  })
  it('previews mail without sending or saving an alert rule', async () => {
    api.preview.mockResolvedValue({ subject: 'Preview', html: '<p>Example only</p>' })
    const wrapper = render(); await flushPromises()
    await wrapper.get('[role="switch"]').trigger('click')
    await wrapper.findAll('button').find(button => button.text().includes('查看预览'))!.trigger('click')
    await flushPromises()
    expect(wrapper.get('iframe').attributes('sandbox')).toBe('')
    expect(wrapper.get('iframe').attributes('srcdoc')).toContain('Example only')
    expect(api.save).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('can close during a slow representative verification without late updates', async () => {
    const value = fixture(); value.members.push(value.candidates[1]); api.get.mockResolvedValue(value)
    let finish: (value: unknown) => void = () => {}
    api.verify.mockImplementation(() => new Promise(resolve => { finish = resolve }))
    const wrapper = render(); await flushPromises()
    await wrapper.get('#wallet-tab-query').trigger('click')
    await wrapper.findAll('button').find(button => button.text() === '验证此渠道余额')!.trigger('click')
    expect(wrapper.text()).toContain('最长等待 6 分钟')
    const signal = api.verify.mock.calls[0][1] as AbortSignal
    const close = wrapper.findAll('button').find(button => button.text() === '关闭余额配置')!
    expect(close.attributes('disabled')).toBeUndefined()
    await close.trigger('click'); expect(wrapper.emitted('close')).toHaveLength(1)
    await wrapper.setProps({ account: null }); expect(signal.aborted).toBe(true)
    finish({ status: 'ready', remaining: '20', unit: 'USD' }); await flushPromises()
    expect(wrapper.emitted('changed')).toBeUndefined()
    wrapper.unmount()
  })
  it('enrolls a first wallet after successful raw verification without losing the result', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0; value.wallet.alert.unit = ''
    value.balance = { status: 'pending', stale: false }
    value.members[0].wallet_id = undefined; value.members[0].verified = false
    value.candidates[0] = value.members[0]
    api.get.mockResolvedValueOnce(value)
    api.verify.mockResolvedValue({ status: 'ready', remaining: '500', unit: 'USD', checked_at: '2026-10-25T06:01:00Z', stale: false })
    const wrapper = render(); await flushPromises()
    let save = wrapper.get('[data-testid="wallet-save-settings"]')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('#wallet-tab-query').trigger('click')
    await wrapper.get('[data-testid="wallet-verify-channel"]').trigger('click'); await flushPromises()
    expect(api.verify).toHaveBeenCalledWith(1, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('500.00 USD')
    if (wrapper.find('#wallet-panel-query').exists()) {
      await wrapper.get('#wallet-tab-members').trigger('click')
      save = wrapper.get('[data-testid="wallet-save-settings"]')
    }
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ id: '', revision: 0, representative_id: 1, members: [1], alert: { enabled: false, unit: 'USD' } })
    wrapper.unmount()
  })
  it('joins a verified existing wallet without querying the new member independently', async () => {
    const value = fixture()
    value.wallet.id = ''; value.wallet.revision = 0; value.wallet.alert.unit = ''
    value.balance = { status: 'pending', stale: false }
    value.members[0].wallet_id = undefined; value.members[0].verified = false
    value.candidates[0] = value.members[0]
    const target = fixture()
    target.wallet.id = 'sub:other'; target.wallet.name = 'Selected wallet'; target.wallet.revision = 7; target.wallet.representative_id = 3
    target.balance = { status: 'ready', remaining: '876', unit: 'USD', checked_at: '2026-10-25T06:01:00Z', stale: false }
    target.members = [value.candidates[2]]; target.candidates = value.candidates
    value.wallets = [target.wallet]
    api.get.mockResolvedValueOnce(value).mockResolvedValueOnce(target)
    const wrapper = render(); await flushPromises()
    await wrapper.get('#wallet-tab-members').trigger('click')
    await wrapper.get('#wallet-panel-members select').setValue('sub:other'); await flushPromises()
    let save = wrapper.get('[data-testid="wallet-save-settings"]')
    expect(save.attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('876.00 USD')
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!.setValue(true)
    if (wrapper.find('#wallet-panel-query').exists()) {
      await wrapper.get('#wallet-tab-members').trigger('click')
      save = wrapper.get('[data-testid="wallet-save-settings"]')
    }
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ id: 'sub:other', revision: 7, representative_id: 3, members: [3, 1], confirm_shared: true })
    expect(api.verify).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('requires a new representative result instead of reusing the old displayed balance', async () => {
    const value = fixture(); value.members.push(value.candidates[1]); value.candidates[1].wallet_id = value.wallet.id
    api.get.mockResolvedValueOnce(value)
    api.verify.mockResolvedValue({ status: 'ready', remaining: '75', unit: 'USD', checked_at: '2026-10-25T06:01:00Z', stale: false })
    const wrapper = render(); await flushPromises()
    await wrapper.get('#wallet-tab-query').trigger('click')
    await wrapper.get('#wallet-panel-query select').setValue(2)
    expect(wrapper.text()).not.toContain('2,162.48')
    await wrapper.get('#wallet-tab-members').trigger('click')
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!.setValue(true)
    let save = wrapper.get('[data-testid="wallet-save-settings"]')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('#wallet-tab-query').trigger('click')
    await wrapper.get('[data-testid="wallet-verify-channel"]').trigger('click'); await flushPromises()
    expect(api.verify).toHaveBeenCalledWith(2, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('75.00 USD')
    if (wrapper.find('#wallet-panel-query').exists()) {
      await wrapper.get('#wallet-tab-members').trigger('click')
      save = wrapper.get('[data-testid="wallet-save-settings"]')
    }
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ id: value.wallet.id, representative_id: 2, members: [1, 2], confirm_shared: true })
    wrapper.unmount()
  })
  it('reconfirms a single changed channel after raw verification while preserving its wallet and rule', async () => {
    const value = fixture(); value.wallet.alert.enabled = true
    value.balance = { status: 'rebind_required', error: 'wallet_rebind_required', stale: false }
    value.members[0].needs_confirmation = true; value.candidates[0] = value.members[0]
    api.get.mockResolvedValueOnce(value)
    api.verify.mockResolvedValue({ status: 'ready', remaining: '80', unit: 'USD', checked_at: '2026-10-25T06:01:00Z', stale: false })
    const wrapper = render(); await flushPromises()
    let save = wrapper.get('[data-testid="wallet-save-settings"]')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('#wallet-tab-query').trigger('click')
    expect(wrapper.find('#wallet-panel-query select').exists()).toBe(false)
    await wrapper.get('[data-testid="wallet-verify-channel"]').trigger('click'); await flushPromises()
    if (wrapper.find('#wallet-panel-query').exists()) {
      await wrapper.get('#wallet-tab-members').trigger('click')
      save = wrapper.get('[data-testid="wallet-save-settings"]')
    }
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ id: value.wallet.id, revision: value.wallet.revision, members: [1], confirm_shared: true, alert: { enabled: true, threshold: '100', unit: 'USD' } })
    expect(api.unlink).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('disables an unchanged shared rule during identity or upstream failures without confirming membership', async () => {
    const value = fixture(); value.wallet.alert.enabled = true
    value.members.push(value.candidates[1]); value.candidates[1].wallet_id = value.wallet.id
    value.members.forEach(candidate => { candidate.needs_confirmation = true })
    value.candidates[0] = value.members[0]
    value.balance = { status: 'rebind_required', error: 'wallet_rebind_required', stale: true }
    api.get.mockResolvedValueOnce(value)
    const wrapper = render(); await flushPromises()
    expect(wrapper.get('[role="switch"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('[role="switch"]').trigger('click')
    let save = wrapper.get('[data-testid="wallet-save-settings"]')
    if (wrapper.find('#wallet-panel-query').exists()) {
      await wrapper.get('#wallet-tab-members').trigger('click')
      save = wrapper.get('[data-testid="wallet-save-settings"]')
    }
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ id: value.wallet.id, members: [1, 2], confirm_shared: false, alert: { enabled: false } })
    expect(api.verify).not.toHaveBeenCalled()
    expect(api.unlink).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('does not convert an initially checked shared membership into fresh confirmation intent', async () => {
    const value = fixture(); value.members.push(value.candidates[1]); value.candidates[1].wallet_id = value.wallet.id
    api.get.mockResolvedValueOnce(value)
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1].confirm_shared).toBe(false)
    wrapper.unmount()
  })
  it('keeps draft members and reminder edits when the query panel refreshes the saved wallet', async () => {
    const value = fixture()
    api.get.mockResolvedValue(value)
    const wrapper = render(); await flushPromises()
    await wrapper.get('[role="switch"]').trigger('click')
    await wrapper.get('input[type="number"]').setValue('150')
    await wrapper.get('#wallet-tab-members').trigger('click')
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]')[1].setValue(true)
    await wrapper.findAll('#wallet-panel-members input[type="checkbox"]').at(-1)!.setValue(true)
    await wrapper.get('#wallet-tab-query').trigger('click')
    wrapper.findComponent({ name: 'BalanceDrawerStub' }).vm.$emit('changed', { account_id: 1, status: 'ready', supported: true,
      provider: 'sub', wallet_id: value.wallet.id, representative_id: 1, binding_revision: 1, shared_count: 1,
      balance: { remaining: '600', unit: 'USD', checked_at: '2026-10-25T06:01:00Z' }, stale: false })
    await flushPromises()
    expect(wrapper.text()).toContain('600.00 USD')
    await wrapper.get('#wallet-tab-members').trigger('click')
    await wrapper.get('[data-testid="wallet-save-settings"]').trigger('click'); await flushPromises()
    expect(api.save.mock.calls[0][1]).toMatchObject({ members: [1, 2], confirm_shared: true, alert: { enabled: true, threshold: '150' } })
    wrapper.unmount()
  })
})
