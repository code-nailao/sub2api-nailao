import { defineComponent } from 'vue'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Account } from '@/types'
import { getModelsByPlatform } from '@/composables/useModelWhitelist'
import CreateAccountModal from '../../CreateAccountModal.vue'
import EditAccountModal from '../../EditAccountModal.vue'
import AccountSchedulingFields from '../AccountSchedulingFields.vue'
import OAuthQuotaFields from '../OAuthQuotaFields.vue'
import AccountOption from '../AccountOption.vue'
import CustomErrorCodeFields from '../CustomErrorCodeFields.vue'
import PoolModeFields from '../PoolModeFields.vue'
import TempUnschedFields from '../TempUnschedFields.vue'
import TempUnschedRuleFields from '../TempUnschedRuleFields.vue'
import QuotaLimitCard from '../../QuotaLimitCard.vue'
import QuotaDimensionRow from '../../QuotaDimensionRow.vue'
import QuotaNotifyToggle from '../../QuotaNotifyToggle.vue'

const mocks = vi.hoisted(() => ({
  listProfiles: vi.fn(),
  defaultMappings: vi.fn(),
  getSettings: vi.fn(),
  create: vi.fn(),
  update: vi.fn(),
  showError: vi.fn(),
  showInfo: vi.fn()
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: mocks.showError, showInfo: mocks.showInfo, showSuccess: vi.fn(), showWarning: vi.fn()
  })
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: true }) }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
vi.mock('@/api/admin/accounts', () => ({ getAntigravityDefaultModelMapping: mocks.defaultMappings }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      create: mocks.create,
      exchangeCode: vi.fn().mockResolvedValue({ org_uuid: 'fixture' }),
      update: mocks.update,
      syncUpstreamModels: vi.fn().mockResolvedValue({ models: [] }),
      probeUpstreamBilling: vi.fn().mockResolvedValue({}),
      checkMixedChannelRisk: vi.fn().mockResolvedValue({ has_risk: false })
    },
    settings: {
      getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false, providers: [] }),
      getSettings: mocks.getSettings
    },
    tlsFingerprintProfiles: { list: mocks.listProfiles }
  }
}))

const whitelist = defineComponent({
  name: 'ModelWhitelistSelector',
  props: ['modelValue', 'modelMappings', 'platform', 'accountId'],
  template: '<div />'
})
const global = {
  stubs: {
    BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
    ModelWhitelistSelector: whitelist,
    Select: true, ConfirmDialog: true, Icon: true, PlatformIcon: true, OAuthAuthorizationFlow: {
      name: 'OAuthAuthorizationFlow',
      emits: ['cookie-auth'],
      methods: { reset: vi.fn() },
      template: `<button type="button" @click="$emit('cookie-auth', 'fixture')">Complete fixture</button>`
    },
    ProxySelector: true, ProxyAdBanner: true, GroupSelector: true
  }
}
const account = {
  id: 1, name: 'Fixture', notes: 'Draft', platform: 'anthropic', type: 'apikey',
  credentials_status: { has_api_key: true },
  credentials: { model_mapping: { 'fixture-model': 'fixture-model' } },
  proxy_id: null, status: 'active', concurrency: 7, load_factor: 4,
  priority: 2, rate_multiplier: 1, group_ids: [], expires_at: null
} as Account
const mounted: VueWrapper[] = []
function create(show = true) {
  const wrapper = mount(CreateAccountModal, { props: { show, proxies: [], groups: [] }, global })
  mounted.push(wrapper)
  return wrapper
}
function edit(overrides: Partial<Account> = {}) {
  const wrapper = mount(EditAccountModal, {
    props: { show: true, account: { ...account, ...overrides }, proxies: [], groups: [] }, global
  })
  mounted.push(wrapper)
  return wrapper
}
function button(wrapper: VueWrapper, text: string) {
  const found = wrapper.findAll('button').find(candidate => candidate.text().includes(text))
  expect(found, text).toBeDefined()
  return found!
}
beforeEach(() => {
  vi.clearAllMocks()
  mocks.create.mockResolvedValue(account)
  mocks.update.mockResolvedValue(account)
  mocks.defaultMappings.mockResolvedValue({})
  mocks.getSettings.mockResolvedValue({ account_quota_notify_enabled: true })
  mocks.listProfiles.mockResolvedValue([{ id: 3, name: 'Fixture profile' }])
})
afterEach(() => {
  mounted.splice(0).forEach(wrapper => wrapper.unmount())
  vi.unstubAllGlobals()
})

describe('account dialogs mounted on demand', () => {
  it('initializes the default platform and profiles when created already visible', async () => {
    const wrapper = create()
    await flushPromises()
    expect(mocks.listProfiles).toHaveBeenCalledOnce()
    await button(wrapper, 'admin.accounts.claudeConsole').trigger('click')
    const models = wrapper.getComponent(whitelist).props('modelValue')
    expect(models).toEqual(getModelsByPlatform('anthropic'))
    expect(models.length).toBeGreaterThan(0)
    expect(mocks.listProfiles).toHaveBeenCalledOnce()
  })

  it('keeps the default profile available when the initial profile list fails', async () => {
    mocks.listProfiles.mockRejectedValueOnce(new Error('fixture unavailable'))
    const wrapper = create()
    await flushPromises()
    await quotaSwitch(wrapper, 'tlsFingerprint').trigger('click')
    const profiles = wrapper.get('select[aria-label$="tlsFingerprint.label"]')
    expect(profiles.findAll('option')).toHaveLength(1)
    expect(profiles.text()).toContain('tlsFingerprint.defaultProfile')
    expect(mocks.create).not.toHaveBeenCalled()
  })

  it('skips reset on an initial hidden mount and resets after an actual close', async () => {
    const wrapper = create(false)
    await flushPromises()
    expect(mocks.listProfiles).not.toHaveBeenCalled()
    expect(mocks.defaultMappings).not.toHaveBeenCalled()
    await wrapper.setProps({ show: true })
    await wrapper.get('[data-tour="account-form-name"]').setValue('Draft')
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    expect(wrapper.get<HTMLInputElement>('[data-tour="account-form-name"]').element.value).toBe('')
    expect(mocks.listProfiles).toHaveBeenCalledTimes(2)
  })

  it('hydrates edit fields and saved mappings on the first visible mount', async () => {
    const wrapper = edit()
    await flushPromises()
    expect(mocks.listProfiles).toHaveBeenCalledOnce()
    expect(wrapper.get<HTMLInputElement>('[data-tour="edit-account-form-name"]').element.value).toBe(account.name)
    expect(wrapper.get<HTMLTextAreaElement>('textarea').element.value).toBe(account.notes)
    expect(wrapper.getComponent(whitelist).props('modelValue')).toEqual(['fixture-model'])
    expect(wrapper.get<HTMLInputElement>('[data-tour="account-form-priority"]').element.value).toBe('2')
    expect(mocks.update).not.toHaveBeenCalled()
  })
})

async function submit(wrapper: VueWrapper) {
  await wrapper.get('form').trigger('submit.prevent')
  await flushPromises()
}

function quotaSwitch(wrapper: VueWrapper, name: string) {
  const option = wrapper.findAllComponents(AccountOption).find(item =>
    item.props('label') === `admin.accounts.quotaControl.${name}.label`
  )
  return option!.get('button[role="switch"]')
}

async function fillApiKeyForm(wrapper: VueWrapper) {
  await button(wrapper, 'admin.accounts.claudeConsole').trigger('click')
  await wrapper.get('[data-tour="account-form-name"]').setValue('Fixture')
  await wrapper.get('input[type="password"]').setValue('fixture')
  await flushPromises()
}

describe('MiniMax request body passthrough', () => {
  function passthroughOption(wrapper: VueWrapper) {
    return wrapper.findAllComponents(AccountOption).find(option =>
      option.props('label') === 'admin.accounts.minimaxBodyPassthrough.label'
    )
  }

  function passthroughSwitch(wrapper: VueWrapper) {
    const option = passthroughOption(wrapper)
    expect(option).toBeDefined()
    return option!.get('button[role="switch"]')
  }

  it.each([false, true])('creates a MiniMax API key account with passthrough set to %s', async (enabled) => {
    const wrapper = create()
    expect(passthroughOption(wrapper)).toBeUndefined()
    await button(wrapper, 'MiniMax').trigger('click')
    await wrapper.get('[data-tour="account-form-name"]').setValue('Fixture')
    await wrapper.get('input[type="password"]').setValue('fixture')
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('X-Fixture-Id')
    expect(passthroughSwitch(wrapper).attributes('aria-checked')).toBe('false')

    if (enabled) {
      await passthroughSwitch(wrapper).trigger('click')
    }
    await submit(wrapper)

    expect(mocks.create).toHaveBeenCalledOnce()
    const [payload] = mocks.create.mock.lastCall!
    expect(payload).toMatchObject({
      platform: 'minimax',
      type: 'apikey',
      extra: { upstream_request_id_header: 'X-Fixture-Id' }
    })
    expect(payload.extra.minimax_body_passthrough).toBe(enabled ? true : undefined)
  })

  it('clears the draft when leaving MiniMax and omits the field for another platform', async () => {
    const wrapper = create()
    await button(wrapper, 'MiniMax').trigger('click')
    await passthroughSwitch(wrapper).trigger('click')

    await button(wrapper, 'Kimi').trigger('click')
    expect(passthroughOption(wrapper)).toBeUndefined()
    await button(wrapper, 'MiniMax').trigger('click')
    expect(passthroughSwitch(wrapper).attributes('aria-checked')).toBe('false')

    await passthroughSwitch(wrapper).trigger('click')
    await button(wrapper, 'Kimi').trigger('click')
    await wrapper.get('[data-tour="account-form-name"]').setValue('Fixture')
    await wrapper.get('input[type="password"]').setValue('fixture')
    await submit(wrapper)

    expect(mocks.create).toHaveBeenCalledOnce()
    const [payload] = mocks.create.mock.lastCall!
    expect(payload.platform).toBe('kimi')
    expect(payload.extra).not.toHaveProperty('minimax_body_passthrough')
  })

  it('loads true and saves false alongside existing and newly edited extra fields', async () => {
    const extra = { minimax_body_passthrough: true, fixture_tag: { keep: true } }
    const wrapper = edit({ platform: 'minimax', extra })
    expect(passthroughSwitch(wrapper).attributes('aria-checked')).toBe('true')

    await passthroughSwitch(wrapper).trigger('click')
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('X-Fixture-Id')
    await submit(wrapper)

    expect(mocks.update).toHaveBeenCalledOnce()
    const [, payload] = mocks.update.mock.lastCall!
    expect(payload.extra).toEqual(expect.objectContaining({
      minimax_body_passthrough: false,
      fixture_tag: { keep: true },
      upstream_request_id_header: 'X-Fixture-Id'
    }))
    expect(extra.minimax_body_passthrough).toBe(true)
    await wrapper.setProps({ account: { ...account, platform: 'minimax', extra: payload.extra } })
    expect(passthroughSwitch(wrapper).attributes('aria-checked')).toBe('false')
  })

  it.each([undefined, false, 'true'])('loads %s as off and can save a boolean opt-in', async (saved) => {
    const wrapper = edit({ platform: 'minimax', extra: { minimax_body_passthrough: saved } })
    expect(passthroughSwitch(wrapper).attributes('aria-checked')).toBe('false')
    await passthroughSwitch(wrapper).trigger('click')
    await submit(wrapper)

    expect(mocks.update).toHaveBeenCalledOnce()
    expect(mocks.update.mock.lastCall?.[1].extra.minimax_body_passthrough).toBe(true)
  })

  it.each([
    { platform: 'kimi', type: 'apikey' },
    { platform: 'minimax', type: 'oauth' }
  ] as const)('hides and omits the field for $platform $type after switching accounts', async (target) => {
    const wrapper = edit({ platform: 'minimax' })
    await passthroughSwitch(wrapper).trigger('click')
    const extra = { minimax_body_passthrough: true, fixture_tag: true }
    await wrapper.setProps({ account: { ...account, ...target, extra } })
    expect(passthroughOption(wrapper)).toBeUndefined()

    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('X-Fixture-Id')
    await submit(wrapper)

    expect(mocks.update).toHaveBeenCalledOnce()
    const [, payload] = mocks.update.mock.lastCall!
    expect(payload.extra).toMatchObject({ fixture_tag: true, upstream_request_id_header: 'X-Fixture-Id' })
    expect(payload.extra).not.toHaveProperty('minimax_body_passthrough')
    expect(extra.minimax_body_passthrough).toBe(true)
  })
})

async function createWithQuota() {
  const wrapper = create()
  await fillApiKeyForm(wrapper)
  await wrapper.getComponent(QuotaLimitCard).get('button').trigger('click')
  return wrapper
}

function quotaRow(wrapper: VueWrapper, dim: 'daily' | 'weekly' | 'total') {
  return wrapper.findAllComponents(QuotaDimensionRow).find(row => row.props('dim') === dim)!
}

describe('API key quota creation', () => {
  it('submits all three limits, fixed resets and an alert alongside platform and routing options', async () => {
    const wrapper = await createWithQuota()
    const scheme = wrapper.findAll('select').find(item => item.find('option[value="authorization_bearer"]').exists())!
    await scheme.setValue('authorization_bearer')
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('  X-Fixture-Id  ')
    await wrapper.get('[data-testid="account-non-streaming-toggle"]').trigger('click')
    await wrapper.get('[data-testid="upstream-billing-auto-probe"]').trigger('click')
    const total = quotaRow(wrapper, 'total')
    await total.get('input').setValue('12.5')
    const alert = total.getComponent(QuotaNotifyToggle)
    await alert.get('button').trigger('click')
    await alert.get('select').setValue('percentage')
    await alert.get('input').setValue('8')
    const daily = quotaRow(wrapper, 'daily')
    await daily.get('input').setValue('2')
    await daily.get('select').setValue('fixed')
    const [, hour, timezone] = daily.findAll('select')
    await hour.setValue('6')
    await timezone.setValue('Asia/Tokyo')
    const weekly = quotaRow(wrapper, 'weekly')
    await weekly.get('input').setValue('9')
    await weekly.get('select').setValue('fixed')
    // The daily fixed reset still uses the shared timezone while weekly is rolling.
    await weekly.get('select').setValue('rolling')
    await weekly.get('select').setValue('fixed')
    await weekly.findAll('select')[1].setValue('0')
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    const payload = mocks.create.mock.calls[0][0]
    expect(payload).toMatchObject({
      type: 'apikey', credentials: { api_key: 'fixture' },
      upstream_billing_probe_enabled: false, upstream_billing_group_sync_enabled: false
    })
    expect(payload.extra).toStrictEqual({
      anthropic_apikey_auth_scheme: 'authorization_bearer',
      upstream_request_id_header: 'X-Fixture-Id', supports_non_streaming: false,
      quota_limit: 12.5, quota_daily_limit: 2, quota_weekly_limit: 9,
      quota_daily_reset_mode: 'fixed', quota_daily_reset_hour: 6,
      quota_weekly_reset_mode: 'fixed', quota_weekly_reset_day: 0, quota_weekly_reset_hour: 0,
      quota_reset_timezone: 'Asia/Tokyo',
      quota_notify_total_enabled: true, quota_notify_total_threshold_type: 'percentage',
      quota_notify_total_threshold: 8
    })
  })

  it('omits empty and unlimited dimensions even when a fixed reset was selected', async () => {
    const wrapper = await createWithQuota()
    await quotaRow(wrapper, 'daily').get('select').setValue('fixed')
    await quotaRow(wrapper, 'weekly').get('input').setValue('0')
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    expect(mocks.create.mock.calls[0][0].extra).toStrictEqual({})
  })

  it('drops a cleared limit and its hidden alert without losing the remaining quota', async () => {
    const wrapper = await createWithQuota()
    await quotaRow(wrapper, 'total').get('input').setValue('7')
    const daily = quotaRow(wrapper, 'daily')
    await daily.get('input').setValue('3')
    await daily.get('select').setValue('fixed')
    const alert = daily.getComponent(QuotaNotifyToggle)
    await alert.get('button').trigger('click')
    await alert.get('input').setValue('1')
    await daily.get('input').setValue('')
    expect(daily.findComponent(QuotaNotifyToggle).exists()).toBe(false)
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    expect(mocks.create.mock.calls[0][0].extra).toStrictEqual({ quota_limit: 7 })
  })

  it('keeps quota limits available when global notifications are off', async () => {
    mocks.getSettings.mockResolvedValueOnce({ account_quota_notify_enabled: false })
    const wrapper = await createWithQuota()
    await quotaRow(wrapper, 'weekly').get('input').setValue('5')
    expect(wrapper.findComponent(QuotaNotifyToggle).exists()).toBe(false)
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    expect(mocks.create.mock.calls[0][0].extra).toStrictEqual({ quota_weekly_limit: 5 })
  })

  it('starts with fresh defaults when fixed resets and alerts are turned back on', async () => {
    const wrapper = await createWithQuota()
    const weekly = quotaRow(wrapper, 'weekly')
    await weekly.get('input').setValue('6')
    const mode = weekly.get('select')
    await mode.setValue('fixed')
    const [, day, hour, timezone] = weekly.findAll('select')
    await day.setValue('0')
    await hour.setValue('5')
    await timezone.setValue('Asia/Tokyo')
    await mode.setValue('rolling')
    await mode.setValue('fixed')
    const alert = weekly.getComponent(QuotaNotifyToggle)
    await alert.get('button').trigger('click')
    await alert.get('select').setValue('percentage')
    await alert.get('input').setValue('7')
    await alert.get('button').trigger('click')
    await alert.get('button').trigger('click')
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    expect(mocks.create.mock.calls[0][0].extra).toStrictEqual({
      quota_weekly_limit: 6, quota_weekly_reset_mode: 'fixed', quota_weekly_reset_day: 1,
      quota_weekly_reset_hour: 0, quota_reset_timezone: 'UTC',
      quota_notify_weekly_enabled: true, quota_notify_weekly_threshold_type: 'fixed'
    })
  })

  it.each(['oauth', 'bedrock'])('does not carry an API key quota into a new %s account', async type => {
    const wrapper = await createWithQuota()
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('X-Fixture-Id')
    const total = quotaRow(wrapper, 'total')
    await total.get('input').setValue('4')
    const alert = total.getComponent(QuotaNotifyToggle)
    await alert.get('button').trigger('click')
    await alert.get('input').setValue('1')
    if (type === 'bedrock') {
      await button(wrapper, 'admin.accounts.bedrockLabel').trigger('click')
      await wrapper.get('input[type="radio"][value="apikey"]').setValue(true)
      await wrapper.get('input[type="password"]').setValue('fixture')
      await submit(wrapper)
    } else {
      await button(wrapper, 'admin.accounts.claudeCode').trigger('click')
      expect(wrapper.findComponent(QuotaLimitCard).exists()).toBe(false)
      await submit(wrapper)
      await button(wrapper, 'Complete fixture').trigger('click')
      await flushPromises()
    }
    expect(mocks.create).toHaveBeenCalledOnce()
    const payload = mocks.create.mock.calls[0][0]
    expect(payload.type).toBe(type)
    expect(payload.extra).toStrictEqual({
      upstream_request_id_header: 'X-Fixture-Id',
      ...(type === 'oauth' ? { org_uuid: 'fixture' } : {})
    })
  })

  it.each(['disable', 'type', 'platform', 'reopen'])('discards the previous quota and alert on %s', async change => {
    const wrapper = await createWithQuota()
    const daily = quotaRow(wrapper, 'daily')
    await daily.get('input').setValue('4')
    await daily.get('select').setValue('fixed')
    const alert = daily.getComponent(QuotaNotifyToggle)
    await alert.get('button').trigger('click')
    await alert.get('select').setValue('percentage')
    await alert.get('input').setValue('9')

    if (change === 'disable') {
      await wrapper.getComponent(QuotaLimitCard).get('button').trigger('click')
    } else if (change === 'type') {
      await button(wrapper, 'admin.accounts.claudeCode').trigger('click')
      expect(wrapper.findComponent(QuotaLimitCard).exists()).toBe(false)
      await button(wrapper, 'admin.accounts.claudeConsole').trigger('click')
    } else if (change === 'platform') {
      await button(wrapper, 'OpenAI').trigger('click')
      await button(wrapper, 'Anthropic').trigger('click')
    } else {
      await button(wrapper, 'common.cancel').trigger('click')
      expect(wrapper.emitted('close')).toHaveLength(1)
      await wrapper.setProps({ show: false })
      await wrapper.setProps({ show: true })
      await fillApiKeyForm(wrapper)
    }
    expect(wrapper.findComponent(QuotaDimensionRow).exists()).toBe(false)
    await wrapper.getComponent(QuotaLimitCard).get('button').trigger('click')
    const fresh = quotaRow(wrapper, 'daily')
    await fresh.get('input').setValue('2')
    expect(fresh.getComponent(QuotaNotifyToggle).find('input').exists()).toBe(false)
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    expect(mocks.create.mock.calls[0][0].extra).toStrictEqual({ quota_daily_limit: 2 })
  })
})

describe('shared account fields and native payloads', () => {
  it('follows concurrency for an empty load factor, preserving explicit values until cleared', async () => {
    const wrapper = edit()
    const [concurrency, load, priority, multiplier] = wrapper.getComponent(AccountSchedulingFields)
      .findAll<HTMLInputElement>('input[type="number"]')
    expect(load.attributes('placeholder')).toBe('7')
    await concurrency.setValue('12')
    expect(load.attributes('placeholder')).toBe('12')
    expect(load.element.value).toBe('4')
    await load.setValue('0')
    expect(load.element.value).toBe('')
    await concurrency.setValue('0')
    expect(concurrency.element.value).toBe('1')
    await priority.setValue('8')
    await multiplier.setValue('0')
    await submit(wrapper)
    expect(mocks.update).toHaveBeenCalledOnce()
    const payload = mocks.update.mock.calls[0][1]
    expect(payload).toMatchObject({ load_factor: 0, concurrency: 1, priority: 8, rate_multiplier: 0 })
    expect(payload).not.toHaveProperty('name')
    expect(payload).not.toHaveProperty('notes')
  })

  it('collects a fixed weekly quota, timezone and notification in the same create request', async () => {
    const wrapper = create()
    await flushPromises()
    await button(wrapper, 'admin.accounts.bedrockLabel').trigger('click')
    await wrapper.get('[data-tour="account-form-name"]').setValue('Fixture')
    await wrapper.get('input[type="radio"][value="apikey"]').setValue(true)
    await wrapper.get('input[type="password"]').setValue('fixture')
    expect(wrapper.find('[data-testid="upstream-billing-rate-sync"]').exists()).toBe(false)
    const card = wrapper.getComponent(QuotaLimitCard)
    await card.get('button').trigger('click')
    const weekly = card.findAllComponents(QuotaDimensionRow).find(row => row.props('dim') === 'weekly')!
    await weekly.get('input').setValue('9')
    await weekly.get('select').setValue('fixed')
    expect(card.props()).toMatchObject({ weeklyResetMode: 'fixed', weeklyResetDay: 1, weeklyResetHour: 0, resetTimezone: 'UTC' })
    const [, day, hour, timezone] = weekly.findAll('select')
    await day.setValue('0')
    await hour.setValue('6')
    await timezone.setValue('Asia/Tokyo')
    const notification = weekly.getComponent(QuotaNotifyToggle)
    await notification.get('button').trigger('click')
    await notification.get('select').setValue('percentage')
    await notification.get('input').setValue('8')
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    const payload = mocks.create.mock.calls[0][0]
    expect(payload.load_factor).toBeUndefined()
    expect(payload.extra).toMatchObject({
      quota_weekly_limit: 9, quota_weekly_reset_mode: 'fixed', quota_weekly_reset_day: 0,
      quota_weekly_reset_hour: 6, quota_reset_timezone: 'Asia/Tokyo',
      quota_notify_weekly_enabled: true, quota_notify_weekly_threshold_type: 'percentage',
      quota_notify_weekly_threshold: 8
    })
    expect(payload.extra).not.toHaveProperty('quota_daily_limit')
  })

  it('preserves existing alerts on edit while global notifications are off', async () => {
    mocks.getSettings.mockResolvedValueOnce({ account_quota_notify_enabled: false })
    const extra = {
      quota_limit: 7, quota_notify_total_enabled: true,
      quota_notify_total_threshold: 3, quota_notify_total_threshold_type: 'percentage'
    }
    const wrapper = edit({ extra: { ...extra } })
    await flushPromises()
    expect(wrapper.findComponent(QuotaNotifyToggle).exists()).toBe(false)
    await submit(wrapper)
    expect(mocks.update).toHaveBeenCalledOnce()
    expect(mocks.update.mock.calls[0][1].extra).toMatchObject(extra)
  })

  it('clears all reset fields together while retaining unrelated metadata and lifetime usage', async () => {
    const extra = {
      quota_limit: 7, quota_used: 3, quota_daily_limit: 4, quota_daily_used: 2, quota_daily_start: 1,
      quota_weekly_limit: 6, quota_weekly_used: 3, quota_weekly_start: 1,
      quota_daily_reset_mode: 'fixed', quota_daily_reset_hour: 5, quota_weekly_reset_mode: 'fixed',
      quota_weekly_reset_day: 2, quota_weekly_reset_hour: 6, quota_reset_timezone: 'Asia/Tokyo',
      fixture_tag: true
    }
    const wrapper = edit({ extra })
    const card = wrapper.getComponent(QuotaLimitCard)
    expect(card.props('resetTimezone')).toBe('Asia/Tokyo')
    await card.get('button').trigger('click')
    await submit(wrapper)
    const saved = mocks.update.mock.calls[0][1].extra
    expect(saved).toMatchObject({ fixture_tag: true, quota_used: 3 })
    expect(Object.keys(saved).filter(key => key.startsWith('quota_'))).toEqual(['quota_used'])
    expect(extra.quota_daily_limit).toBe(4)
  })

  it('keeps advanced settings across the authorization step and writes queue mode independently of RPM', async () => {
    const wrapper = create()
    await flushPromises()
    await wrapper.get('[data-tour="account-form-name"]').setValue('Fixture')
    await quotaSwitch(wrapper, 'sessionLimit').trigger('click')
    await wrapper.get('input[placeholder$="maxSessionsPlaceholder"]').setValue('4')
    await quotaSwitch(wrapper, 'tlsFingerprint').trigger('click')
    const profiles = wrapper.get('select[aria-label$="tlsFingerprint.label"]')
    expect(profiles.text()).toContain('Fixture profile')
    await profiles.setValue('-1')
    await button(wrapper, 'umqModeSerialize').trigger('click')
    await submit(wrapper)
    await button(wrapper, 'common.back').trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[placeholder$="maxSessionsPlaceholder"]').element.value).toBe('4')
    expect(button(wrapper, 'umqModeSerialize').attributes('aria-pressed')).toBe('true')
    await submit(wrapper)
    await button(wrapper, 'Complete fixture').trigger('click')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledOnce()
    const { extra } = mocks.create.mock.calls[0][0]
    expect(extra).toMatchObject({
      max_sessions: 4, session_idle_timeout_minutes: 5, user_msg_queue_mode: 'serialize',
      enable_tls_fingerprint: true, tls_fingerprint_profile_id: -1, org_uuid: 'fixture'
    })
    expect(extra).not.toHaveProperty('base_rpm')
  })

  it('hydrates advanced overrides and trims only the submitted relay address', async () => {
    const wrapper = edit({
      type: 'oauth', custom_base_url_enabled: true, custom_base_url: 'PREVIOUS_ORIGIN',
      cache_ttl_override_enabled: true, cache_ttl_override_target: '1h'
    })
    await flushPromises()
    const address = wrapper.get<HTMLInputElement>('input[placeholder$="customBaseUrl.urlHint"]')
    const cache = wrapper.get<HTMLSelectElement>('select[id$="cacheTTLOverrideTarget"]')
    expect(address.element.value).toBe('PREVIOUS_ORIGIN')
    expect(cache.element.value).toBe('1h')
    await address.setValue('  YOUR_MAIN_ORIGIN  ')
    await cache.setValue('5m')
    await quotaSwitch(wrapper, 'sessionIdMasking').trigger('click')
    await submit(wrapper)
    expect(mocks.update.mock.calls[0][1].extra).toMatchObject({
      session_id_masking_enabled: true, cache_ttl_override_enabled: true,
      cache_ttl_override_target: '5m', custom_base_url_enabled: true, custom_base_url: 'YOUR_MAIN_ORIGIN'
    })
    expect(wrapper.props('account')?.custom_base_url).toBe('PREVIOUS_ORIGIN')
  })

  it.each(['oauth', 'setup-token'] as const)('preserves %s defaults and removes disabled settings only on edit', async type => {
    const wrapper = edit({
      type, window_cost_limit: 5, window_cost_sticky_reserve: 0,
      enable_tls_fingerprint: true, tls_fingerprint_profile_id: 3, user_msg_queue_mode: 'throttle',
      extra: { enable_tls_fingerprint: true, tls_fingerprint_profile_id: 3, user_msg_queue_enabled: true, fixture_tag: true }
    })
    await flushPromises()
    expect(wrapper.get<HTMLSelectElement>('select[aria-label$="tlsFingerprint.label"]').element.value).toBe('3')
    expect(wrapper.findComponent(QuotaLimitCard).exists()).toBe(false)
    await quotaSwitch(wrapper, 'tlsFingerprint').trigger('click')
    await quotaSwitch(wrapper, 'rpmLimit').trigger('click')
    await wrapper.get('input[placeholder$="stickyBufferPlaceholder"]').setValue('3')
    await button(wrapper, 'strategyStickyExempt').trigger('click')
    expect(wrapper.find('input[placeholder$="stickyBufferPlaceholder"]').exists()).toBe(false)
    await submit(wrapper)
    const { extra } = mocks.update.mock.calls[0][1]
    expect(extra).toMatchObject({
      window_cost_limit: 5, window_cost_sticky_reserve: 0, base_rpm: 15, rpm_strategy: 'sticky_exempt',
      rpm_sticky_buffer: 3, user_msg_queue_mode: 'throttle', fixture_tag: true
    })
    for (const key of ['enable_tls_fingerprint', 'tls_fingerprint_profile_id', 'user_msg_queue_enabled']) {
      expect(extra).not.toHaveProperty(key)
    }
    await wrapper.setProps({ account: { ...account, id: 2 } })
    expect(wrapper.findComponent(OAuthQuotaFields).exists()).toBe(false)
    expect(wrapper.findComponent(QuotaLimitCard).exists()).toBe(true)
  })
})

describe('account retry and temporary scheduling policies', () => {
  it('adds a manual code with Enter without submitting the form and confirms special codes', async () => {
    const confirm = vi.fn().mockReturnValue(false)
    vi.stubGlobal('confirm', confirm)
    const wrapper = create()
    await button(wrapper, 'admin.accounts.claudeConsole').trigger('click')
    await wrapper.get('[data-tour="account-form-name"]').setValue('Fixture')
    await wrapper.get('input[type="password"]').setValue('fixture')
    const fields = wrapper.getComponent(CustomErrorCodeFields)
    await fields.get('button[role="switch"]').trigger('click')
    const input = fields.get<HTMLInputElement>('input[type="number"]')
    await input.setValue('529')
    const event = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })
    input.element.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(true)
    await input.trigger('keyup.enter')
    expect(confirm).toHaveBeenCalledWith('admin.accounts.customErrorCodes529Warning')
    expect(input.element.value).toBe('529')
    confirm.mockReturnValue(true)
    await input.trigger('keyup.enter')
    expect(input.element.value).toBe('')
    await button(fields, '429').trigger('click')
    expect(confirm).toHaveBeenCalledWith('admin.accounts.customErrorCodes429Warning')
    await input.setValue('429')
    await input.trigger('keyup.enter')
    expect(mocks.showInfo).toHaveBeenCalledWith('admin.accounts.errorCodeExists')
    expect(mocks.create).not.toHaveBeenCalled()
    const pool = wrapper.getComponent(PoolModeFields)
    await pool.get('button[role="switch"]').trigger('click')
    await pool.get('input[type="number"]').setValue('0')
    await pool.get('input[type="text"]').setValue('503, 402 503 700 400.5 invalid')
    await submit(wrapper)
    expect(mocks.create).toHaveBeenCalledOnce()
    expect(mocks.create.mock.calls[0][0].credentials).toMatchObject({
      custom_error_codes_enabled: true, custom_error_codes: [429, 529],
      pool_mode: true, pool_mode_retry_count: 0, pool_mode_retry_status_codes: [402, 503]
    })
  })

  it.each(['apikey', 'bedrock'] as const)('clears stored %s retries without disturbing unrelated credentials', async type => {
    const wrapper = edit({
      type,
      credentials: {
        fixture_tag: true, pool_mode: true, pool_mode_retry_count: 12,
        pool_mode_retry_status_codes: [503, '401', 503, 0]
      }
    })
    const pool = wrapper.getComponent(PoolModeFields)
    expect(pool.get<HTMLInputElement>('input[type="number"]').element.value).toBe(type === 'apikey' ? '10' : '12')
    expect(pool.get<HTMLInputElement>('input[type="text"]').element.value).toBe('401, 503')
    expect(wrapper.findComponent(CustomErrorCodeFields).exists()).toBe(type === 'apikey')
    await pool.get('button[role="switch"]').trigger('click')
    await submit(wrapper)
    const { credentials } = mocks.update.mock.calls[0][1]
    expect(credentials.fixture_tag).toBe(true)
    expect(Object.keys(credentials).filter(key => key.startsWith('pool_mode'))).toEqual([])
  })

  it('blocks empty rules, then keeps edits, order and scope after moving and toggling the rules', async () => {
    const wrapper = edit()
    const section = wrapper.getComponent(TempUnschedFields)
    const toggle = section.get('button[role="switch"]')
    await toggle.trigger('click')
    await button(section, 'tempUnschedulable.addRule').trigger('click')
    await submit(wrapper)
    expect(mocks.update).not.toHaveBeenCalled()
    expect(mocks.showError).toHaveBeenCalledWith('admin.accounts.tempUnschedulable.rulesInvalid')
    const first = section.getComponent(TempUnschedRuleFields)
    await first.get('input[placeholder$="errorCodePlaceholder"]').setValue('403')
    await first.get('input[placeholder$="keywordsPlaceholder"]').setValue(' first, second ; ;third')
    await first.get('input[placeholder$="descriptionPlaceholder"]').setValue(' fixture ')
    await first.get('[data-testid="temp-unsched-scope-account"]').trigger('click')
    await button(section, 'presets.rateLimitLabel').trigger('click')
    await first.get('[aria-label$="moveDown"]').trigger('click')
    await toggle.trigger('click')
    expect(section.findComponent(TempUnschedRuleFields).exists()).toBe(false)
    await toggle.trigger('click')
    expect(section.findAllComponents(TempUnschedRuleFields)[1].props('errorCode')).toBe(403)
    await submit(wrapper)
    const { credentials } = mocks.update.mock.calls[0][1]
    expect(credentials.temp_unschedulable_enabled).toBe(true)
    expect(credentials.temp_unschedulable_rules).toEqual([
      expect.objectContaining({ error_code: 429, scope: 'model' }),
      { error_code: 403, keywords: ['first', 'second', 'third'], duration_minutes: 30, scope: 'account', description: 'fixture' }
    ])
  })
})
