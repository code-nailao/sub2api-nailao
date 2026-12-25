import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AccountOpsView from '../AccountOpsView.vue'
import type { NoticeSection } from '../api'

const api = vi.hoisted(() => ({
  overview: vi.fn(), settings: vi.fn(), channels: vi.fn(), rules: vi.fn(), records: vi.fn(), targets: vi.fn(),
  saveChannel: vi.fn(), deleteChannel: vi.fn(), testChannel: vi.fn(), saveRule: vi.fn(), deleteRule: vi.fn()
}))
vi.mock('../api', async (load) => ({ ...(await load<typeof import('../api')>()), noticeAPI: api }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({
  default: {
    props: ['controller'],
    template: '<button v-if="controller.visible.value" data-test="totp" @click="controller.onVerified()">Verify</button>'
  }
}))

const slotDialog = defineComponent({
  props: ['show', 'title'],
  template: '<section v-if="show" role="dialog" :aria-label="title"><slot /><slot name="footer" /></section>'
})
const pagination = { props: ['page'], template: '<button data-test="next" @click="$emit(\'update:page\', page + 1)">Next</button>' }
const channel = {
  id: 17, revision: 2, name: 'QA reception', enabled: false, kind: 'webhook',
  configured: true, signed: true, updated_at: '2026-01-01T13:00:00Z'
}
const rule = {
  id: 8, revision: 3, scope: 'account', target_id: 42, target_name: 'Fixture account', metric: 'balance',
  threshold: '12.34', unit: 'TEST', enabled: true, notify_recovery: true, notify_failure: false,
  channel_ids: [17], cooldown_minutes: 60, updated_at: '2026-01-01T13:00:00Z'
}
const page = <T>(items: T[], total = items.length, n = 1) => ({ items, total, page: n, page_size: 20, pages: Math.ceil(total / 20) })
let wrapper: VueWrapper | undefined

async function view(section: NoticeSection, query: Record<string, string> = {}, locale = 'en') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }]
  })
  await router.push({ path: '/admin/account-ops', query })
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en' })
  wrapper = mount(AccountOpsView, {
    props: { section },
    global: { plugins: [router, i18n], stubs: { BaseDialog: slotDialog, Pagination: pagination } }
  })
  return wrapper
}

function button(root: VueWrapper, value: string) {
  const match = root.findAll('button').find((candidate) => candidate.text() === value)
  if (!match) throw new Error('Button not found: ' + value)
  return match
}

beforeEach(() => {
  vi.resetAllMocks()
  api.overview.mockResolvedValue({
    config: { enabled: false, revision: 1 }, channels: 1, enabled_channels: 0, rules: 1, enabled_rules: 1,
    active_incidents: 0, queued: 0, uncertain: 0
  })
  api.channels.mockResolvedValue(page([channel]))
  api.rules.mockResolvedValue(page([rule]))
  api.targets.mockResolvedValue(page([{ id: 42, name: 'Fixture account' }]))
  api.records.mockResolvedValue(page([]))
})
afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('account notifications view', () => {
  it('reads the overview without writing and requires consent to turn on automatic delivery', async () => {
    const ui = await view('overview')
    await flushPromises()
    expect(ui.text()).toContain('Automatic notifications')
    expect(ui.text()).toContain('Disabled')
    expect(api.settings).not.toHaveBeenCalled()
    await button(ui, 'Enable automatic notifications').trigger('click')
    expect(api.settings).not.toHaveBeenCalled()
    api.settings.mockResolvedValue({ revision: 2, enabled: true })
    await ui.get('[role="dialog"]').findAll('button')[1].trigger('click')
    await flushPromises()
    expect(api.settings).toHaveBeenCalledWith(1, true)
    expect(ui.text()).toContain('Automatic notification settings saved.')
  })

  it('communicates loading, an empty result, a sanitized error, and a successful retry', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    let reject!: (reason: unknown) => void
    api.channels.mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail }))
    const ui = await view('channels')
    await vi.advanceTimersByTimeAsync(139)
    expect(ui.find('[role="status"]').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(1)
    expect(ui.get('[role="status"]').text()).toContain('Loading')
    reject({ message: 'secret text from a transport' })
    await flushPromises()
    expect(ui.get('[role="alert"]').text()).toContain('Could not load')
    expect(ui.text()).not.toContain('secret text')
    api.channels.mockResolvedValueOnce(page([]))
    await button(ui, 'Retry').trigger('click')
    await flushPromises()
    expect(ui.text()).toContain('No channels match')
  })

  it('uses API pagination and filter state without echoing write-only fields', async () => {
    api.channels.mockResolvedValue(page([channel], 31))
    const ui = await view('channels')
    await flushPromises()
    await ui.get('[data-test="next"]').trigger('click')
    await flushPromises()
    expect(api.channels.mock.lastCall?.[0]).toMatchObject({ page: 2, page_size: 20 })
    await ui.get('input[aria-label="Find by channel name"]').setValue('QA')
    await ui.get('select[aria-label="Type"]').setValue('webhook')
    await ui.get('form').trigger('submit')
    await flushPromises()
    expect(api.channels.mock.lastCall?.[0]).toMatchObject({ page: 1, q: 'QA', kind: 'webhook' })
    await button(ui, 'Edit').trigger('click')
    expect(ui.get('[role="dialog"]').findAll('input[type="password"]').map((input) => input.element.value)).toEqual(['', ''])
    api.saveChannel.mockResolvedValue(channel)
    await ui.get('[role="dialog"] form').trigger('submit')
    await flushPromises()
    expect(api.saveChannel).toHaveBeenCalledWith(17, {
      name: 'QA reception', kind: 'webhook', revision: 2, enabled: false
    })
  })

  it('keeps the same explicit test request across step-up and a network-unknown retry', async () => {
    vi.stubGlobal('crypto', { randomUUID: () => '11111111-1111-4111-8111-111111111111' })
    api.testChannel.mockRejectedValueOnce({ reason: 'STEP_UP_REQUIRED' })
      .mockRejectedValueOnce({ message: 'unknown' }).mockResolvedValueOnce({ id: '101', status: 'pending' })
    const ui = await view('channels')
    await flushPromises()
    await button(ui, 'Send test').trigger('click')
    expect(api.testChannel).not.toHaveBeenCalled()
    const submit = () => ui.get('[role="dialog"]').findAll('button').at(-1)!.trigger('click')
    await submit()
    await flushPromises()
    await ui.get('[data-test="totp"]').trigger('click')
    await flushPromises()
    expect(ui.get('[role="alert"]').text()).toContain('Submission is unconfirmed')
    await submit()
    await flushPromises()
    expect(api.testChannel.mock.calls).toEqual(Array.from({ length: 3 }, () => [17, 2, '11111111-1111-4111-8111-111111111111']))
    expect(ui.get('[role="status"]').text()).toContain('Test queued.')
  })

  it('loads scoped targets and selected channels and sends a normalized rule', async () => {
    api.targets.mockResolvedValue(page([{ id: 21, name: 'Fixture group' }]))
    const ui = await view('rules')
    await flushPromises()
    expect(ui.text()).toContain('Fixture account')
    await button(ui, 'New rule').trigger('click')
    await flushPromises()
    const modal = ui.get('[role="dialog"]')
    await modal.get('select').setValue('group')
    await flushPromises()
    expect(api.targets.mock.lastCall?.[0]).toMatchObject({ scope: 'group', metric: 'balance', page: 1 })
    await modal.findAll('button').find((el) => el.text().includes('Fixture group'))!.trigger('click')
    await modal.get('input[inputmode="decimal"]').setValue('4.20')
    await modal.get('input[maxlength="16"]').setValue('TEST')
    await modal.get('input[type="checkbox"][value="17"]').setValue(true)
    api.saveRule.mockResolvedValue(rule)
    await modal.get('form').trigger('submit')
    await flushPromises()
    expect(api.saveRule).toHaveBeenCalledWith(0, {
      scope: 'group', target_id: 21, metric: 'balance', threshold: '4.20', unit: 'TEST', revision: 0,
      enabled: false, notify_recovery: false, notify_failure: false, cooldown_minutes: 60, channel_ids: [17]
    })
  })

  it('uses the records filters and localizes the legacy wallet source and uncertainty', async () => {
    api.records.mockResolvedValue(page([{
      id: 'wallet:fixture', source: 'wallet', event: 'alert', status: 'uncertain',
      metric: 'balance', subject_key: 'wallet:fixture', attempts: 1, created_at: '2026-01-01T13:00:00Z',
      updated_at: '2026-01-01T13:00:00Z'
    }]))
    const ui = await view('records', { status: 'uncertain', channel_id: '17' }, 'zh')
    await flushPromises()
    expect(api.records.mock.lastCall?.[0]).toMatchObject({ status: 'uncertain', channel_id: '17' })
    expect(ui.text()).toContain('原有钱包邮件')
    expect(ui.text()).toContain('待核对')
    await ui.get('input[aria-label="账号编号"]').setValue('42')
    await ui.get('form').trigger('submit')
    await flushPromises()
    expect(api.records.mock.lastCall?.[0]).toMatchObject({ account_id: '42' })
  })
})

it('preserves navigation and rejects late data across sections while retaining same-page refresh rows', async () => {
  const ui = await view('channels')
  await flushPromises()
  const nav = ui.get('nav').element
  let finish!: (value: unknown) => void
  api.channels.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  await button(ui, 'Refresh').trigger('click')
  expect(ui.text()).toContain(channel.name)
  let resolveRules!: (value: unknown) => void
  api.rules.mockImplementationOnce(() => new Promise(resolve => { resolveRules = resolve }))
  await ui.setProps({ section: 'rules' })
  expect(ui.get('nav').element).toBe(nav)
  expect(ui.get('nav [aria-current="page"]').text()).toBe('Rules')
  expect(ui.find('thead').exists()).toBe(true)
  expect(ui.findAll('table').find(table => table.isVisible())?.text()).not.toContain(channel.name)
  resolveRules(page([rule]))
  await flushPromises()
  finish(page([channel]))
  await flushPromises()
  expect(ui.text()).toContain(rule.target_name)
  expect(ui.findAll('table').find(table => table.isVisible())?.text()).not.toContain(channel.name)
})

it('keeps each table and revalidates only matching recent results without a skeleton', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] })
  const ui = await view('channels')
  await flushPromises()
  const table = ui.get('table').element
  await ui.setProps({ section: 'overview' })
  await flushPromises()
  const heading = ui.get('h2').element
  api.channels.mockImplementationOnce(() => new Promise(() => {}))
  await ui.setProps({ section: 'channels' })
  expect(api.channels).toHaveBeenCalledTimes(2)
  expect(ui.get('table').element).toBe(table)
  expect(ui.get('table').isVisible()).toBe(true)
  expect(ui.get('table').text()).toContain(channel.name)
  await vi.advanceTimersByTimeAsync(200)
  expect(ui.find('[role="status"]').exists()).toBe(false)
  await ui.setProps({ section: 'overview' })
  expect(ui.get('h2').element).toBe(heading)
  await vi.advanceTimersByTimeAsync(15_000)
  api.channels.mockImplementationOnce(() => new Promise(() => {}))
  await ui.setProps({ section: 'channels' })
  expect(ui.get('table').text()).not.toContain(channel.name)
  expect(ui.find('[role="status"]').exists()).toBe(false)
})

it('cancels skeleton timers on switching, fast errors and unmount', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  api.overview.mockImplementationOnce(() => new Promise(() => {}))
  const ui = await view('overview')
  await vi.advanceTimersByTimeAsync(100)
  api.rules.mockRejectedValueOnce(new Error())
  await ui.setProps({ section: 'rules' })
  await flushPromises()
  expect(ui.get('[role="alert"]').isVisible()).toBe(true)
  expect(vi.getTimerCount()).toBe(0)
  api.channels.mockImplementationOnce(() => new Promise(() => {}))
  await ui.setProps({ section: 'channels' })
  expect(vi.getTimerCount()).toBe(1)
  ui.unmount()
  wrapper = undefined
  expect(vi.getTimerCount()).toBe(0)
})

it('never shows previous rows while a different filter is pending', async () => {
  const ui = await view('channels')
  await flushPromises()
  api.channels.mockImplementationOnce(() => new Promise(() => {}))
  await ui.get('input[aria-label="Find by channel name"]').setValue('Other')
  await ui.get('form').trigger('submit')
  expect(ui.get('table').text()).not.toContain(channel.name)
  expect(ui.find('[role="status"]').exists()).toBe(false)
})
