import { flushPromises, mount, shallowMount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ProfileView from '@/views/user/ProfileView.vue'

const {
  fetchPublicSettingsMock,
  refreshUserMock,
  authState
} = vi.hoisted(() => ({
  fetchPublicSettingsMock: vi.fn(),
  refreshUserMock: vi.fn(),
  authState: {
    user: null as Record<string, unknown> | null,
    refreshUser: vi.fn()
  }
}))

const query = vi.hoisted(() => ({ tab: '' }))
vi.mock('vue-router', async (load) => ({
  ...await load<typeof import('vue-router')>(),
  useRoute: () => ({ query })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authState
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    fetchPublicSettings: fetchPublicSettingsMock,
    cachedPublicSettings: { contact_info: 'Support', passkey_enabled: true }
  })
}))

vi.mock('@/utils/format', () => ({
  formatDate: () => 'April 2026'
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      locale: { value: 'zh' },
      t: (key: string) => key
    })
  }
})

describe('ProfileView', () => {
  beforeEach(() => {
    query.tab = ''
    refreshUserMock.mockReset()
    fetchPublicSettingsMock.mockReset()
    refreshUserMock.mockResolvedValue(undefined)
    authState.refreshUser = refreshUserMock
    authState.user = {
      id: 1,
      username: 'alice',
      email: 'alice@example.com',
      role: 'user',
      balance: 10,
      concurrency: 2,
      status: 'active',
      allowed_groups: null,
      balance_notify_enabled: true,
      balance_notify_threshold: null,
      balance_notify_extra_emails: [],
      created_at: '2026-04-20T00:00:00Z',
      updated_at: '2026-04-20T00:00:00Z'
    }
    fetchPublicSettingsMock.mockResolvedValue({
      contact_info: '',
      balance_low_notify_enabled: false,
      balance_low_notify_threshold: 0,
      linuxdo_oauth_enabled: true,
      wechat_oauth_enabled: true,
      wechat_oauth_open_enabled: true,
      wechat_oauth_mp_enabled: false,
      oidc_oauth_enabled: true,
      oidc_oauth_provider_name: 'OIDC'
    })
  })

  it.each([
    { fresh: { passkey_enabled: true }, enabled: true },
    { fresh: { passkey_enabled: false }, enabled: false },
    { fresh: null, enabled: false }
  ])('uses the current Passkey switch on profile entry ($fresh)', async ({ fresh, enabled }) => {
    fetchPublicSettingsMock.mockImplementation(async (force) => force ? fresh : { passkey_enabled: !enabled })
    const wrapper = shallowMount(ProfileView, {
      global: { stubs: { AppLayout: { template: '<div><slot /></div>' } } }
    })
    await flushPromises()

    expect(wrapper.getComponent({ name: 'ProfilePasskeyCard' }).props('enabled')).toBe(enabled)
    if (!fresh) expect(wrapper.text()).toContain('Support')
  })

  it('opens the notifications tab without mounting the password form', async () => {
    query.tab = 'notifications'
    const wrapper = mount(ProfileView, { global: { stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      RouterLink: true,
      BalanceForecast: { template: '<div data-testid="forecast" />' },
      ProfilePasswordForm: { template: '<form />' },
      ProfileBalanceNotifyCard: true
    } } })
    await flushPromises()
    expect(wrapper.find('[data-testid="forecast"]').exists()).toBe(true)
    expect(wrapper.find('form').exists()).toBe(false)
    wrapper.unmount()
  })

  it('renders the simplified single-column profile shell without separate stat cards', async () => {
    const wrapper = mount(ProfileView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          RouterLink: true,
          StatCard: { template: '<div class="stat-card" />' },
          ProfileInfoCard: { template: '<div data-testid="profile-info-card" />' },
          ProfileBalanceNotifyCard: { template: '<div data-testid="profile-balance-notify-card" />' },
          ProfilePasswordForm: { template: '<div data-testid="profile-password-form" />' },
          ProfileTotpCard: { template: '<div data-testid="profile-totp-card" />' },
          Icon: true
        }
      }
    })

    await flushPromises()

    expect(wrapper.findAll('.stat-card')).toHaveLength(0)
    expect(wrapper.get('[data-testid="profile-shell"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="profile-shell"]').html()).toContain('profile-info-card')
    expect(wrapper.get('[data-testid="profile-shell"]').html()).toContain('profile-password-form')
    expect(wrapper.get('[data-testid="profile-shell"]').html()).toContain('profile-totp-card')
  })
})
