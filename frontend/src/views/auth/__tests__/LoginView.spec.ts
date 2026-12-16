import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import LoginView from '@/views/auth/LoginView.vue'

const { getPublicSettingsMock, loginMock, pushMock } = vi.hoisted(() => ({
  getPublicSettingsMock: vi.fn(),
  loginMock: vi.fn(),
  pushMock: vi.fn()
}))

const session = { admin: false, query: {} as { redirect?: string } }

const publicSettings = {
  registration_enabled: true,
  turnstile_enabled: false,
  turnstile_site_key: '',
  tencent_captcha_enabled: false,
  tencent_captcha_app_id: '',
  aliyun_captcha_enabled: false,
  aliyun_captcha_scene_id: '',
  aliyun_captcha_prefix: '',
  linuxdo_oauth_enabled: false,
  dingtalk_oauth_enabled: false,
  wechat_oauth_enabled: false,
  backend_mode_enabled: false,
  oidc_oauth_enabled: false,
  oidc_oauth_provider_name: 'OIDC',
  github_oauth_enabled: false,
  google_oauth_enabled: false,
  password_reset_enabled: false,
  passkey_enabled: false,
  login_agreement_enabled: false,
  login_agreement_documents: []
}

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({
    push: pushMock,
    currentRoute: { value: { query: session.query } }
  })
}))

vi.mock('vue-i18n', () => ({
  createI18n: () => ({
    global: {
      t: (key: string) => key
    }
  }),
  useI18n: () => ({
    t: (key: string) => key
  })
}))

vi.mock('@/stores', () => ({
  useAuthStore: () => ({
    get isAdmin() { return session.admin },
    login: loginMock,
    loginWithPasskey: vi.fn(),
    login2FA: vi.fn()
  }),
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showWarning: vi.fn()
  })
}))

vi.mock('@/api/auth', () => ({
  buildOAuthLoginStartURL: vi.fn(),
  getPublicSettings: (...args: unknown[]) => getPublicSettingsMock(...args),
  isTotp2FARequired: vi.fn(() => false),
  isWeChatWebOAuthEnabled: vi.fn(() => false),
  startOAuthLogin: vi.fn()
}))

function mountLogin(attachTo?: HTMLElement) {
  return mount(LoginView, {
    attachTo,
    global: {
      stubs: {
        AuthLayout: { template: '<div><slot /><slot name="footer" /></div>' },
        DingTalkOAuthSection: true,
        EmailOAuthButtons: true,
        Icon: true,
        LinuxDoOAuthSection: true,
        LoginAgreementPrompt: true,
        OidcOAuthSection: true,
        RouterLink: { template: '<a><slot /></a>' },
        TotpLoginModal: true,
        TurnstileWidget: true,
        WechatOAuthSection: true,
        transition: false
      }
    }
  })
}

describe('LoginView', () => {
  beforeEach(() => {
    session.admin = false
    session.query = {}
    getPublicSettingsMock.mockReset()
    loginMock.mockReset()
    pushMock.mockReset()
    getPublicSettingsMock.mockResolvedValue(publicSettings)
  })

  it('keeps the password masked until toggled and the submit gated while settings load', async () => {
    const wrapper = mountLogin()
    const password = wrapper.get('#password')
    const toggle = wrapper.get('button[aria-controls="password"]')
    const submit = wrapper.get('button[type="submit"]')
    expect(toggle.attributes('type')).toBe('button')
    expect(toggle.attributes('aria-label')).toContain('auth.passwordLabel')
    expect(toggle.attributes('disabled')).toBeDefined()
    expect(submit.attributes('disabled')).toBeDefined()
    await flushPromises()
    expect(submit.attributes('disabled')).toBeUndefined()
    expect(password.attributes('type')).toBe('password')
    expect(toggle.attributes('aria-pressed')).toBe('false')
    await toggle.trigger('click')
    expect(password.attributes('type')).toBe('text')
    expect(toggle.attributes('aria-pressed')).toBe('true')
    await toggle.trigger('click')
    expect(password.attributes('type')).toBe('password')
    expect(password.attributes('autocomplete')).toBe('current-password')
    expect(pushMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('submits once through the native form and stays busy until login resolves', async () => {
    let finish!: () => void
    loginMock.mockImplementationOnce(() => new Promise<void>(resolve => { finish = resolve }))
    const wrapper = mountLogin(document.body)
    try {
      await flushPromises()
      await wrapper.get('#email').setValue('demo@example.invalid')
      await wrapper.get('#password').setValue('sample-input')
      const submit = wrapper.get<HTMLButtonElement>('button[type="submit"]')
      submit.element.click()
      await flushPromises()
      expect(loginMock).toHaveBeenCalledOnce()
      expect(submit.element.disabled).toBe(true)
      expect(submit.attributes('aria-busy')).toBe('true')
      expect(submit.text()).toContain('auth.signingIn')
      submit.element.click()
      expect(loginMock).toHaveBeenCalledOnce()
      expect(pushMock).not.toHaveBeenCalled()
      finish()
      await flushPromises()
      expect(submit.element.disabled).toBe(false)
      expect(pushMock).toHaveBeenCalledWith('/dashboard')
    } finally {
      wrapper.unmount()
    }
  })

  it.each([
    [undefined, '/admin/dashboard'],
    ['/keys?tab=group', '/keys?tab=group'],
  ])('lands an administrator on the requested destination or admin dashboard (%s)', async (redirect, expected) => {
    session.admin = true
    session.query = { redirect }
    const wrapper = mountLogin()
    await flushPromises()
    await wrapper.get('#email').setValue('admin@example.invalid')
    await wrapper.get('#password').setValue('sample-input')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(pushMock).toHaveBeenCalledWith(expected)
    wrapper.unmount()
  })

  it('shows the registration entry when registration is enabled', async () => {
    const wrapper = mountLogin()
    await flushPromises()

    expect(wrapper.text()).toContain('auth.signUp')
  })

  it('hides the registration entry when registration is disabled', async () => {
    getPublicSettingsMock.mockResolvedValueOnce({
      ...publicSettings,
      registration_enabled: false
    })

    const wrapper = mountLogin()
    await flushPromises()

    expect(wrapper.text()).not.toContain('auth.signUp')
  })
})
