import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import DingTalkCallbackView from '../DingTalkCallbackView.vue'
import DingTalkEmailCompletionView from '../DingTalkEmailCompletionView.vue'

const { exchange, replace, route, setPendingAuthSession } = vi.hoisted(() => ({
  exchange: vi.fn(),
  replace: vi.fn(),
  route: { query: {} as Record<string, string> },
  setPendingAuthSession: vi.fn()
}))

vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ replace }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/layout', () => ({ AuthLayout: { template: '<div><slot /></div>' } }))
vi.mock('@/stores', () => ({
  useAuthStore: () => ({ setPendingAuthSession, clearPendingAuthSession: vi.fn() }),
  useAppStore: () => ({ showError: vi.fn() })
}))
vi.mock('@/api/auth', () => ({
  exchangePendingOAuthCompletion: exchange,
  getPublicSettings: async () => ({})
}))
vi.mock('@/api/client', () => ({ apiClient: { post: vi.fn() } }))

enableAutoUnmount(afterEach)

describe('DingTalk callback and email completion', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    route.query = { redirect: '/dashboard' }
  })

  it('sends the selected profile options and preserves the email completion destination', async () => {
    exchange
      .mockResolvedValueOnce({
        adoption_required: true,
        suggested_display_name: 'Example',
        suggested_avatar_url: '/avatar.svg'
      })
      .mockResolvedValueOnce({ step: 'email_completion' })
    const wrapper = mount(DingTalkCallbackView)
    await flushPromises()
    const options = wrapper.get('[role="group"]').findAll('input[type="checkbox"]')
    expect(options).toHaveLength(2)
    await options[0].setValue(false)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(exchange).toHaveBeenLastCalledWith({ adoptDisplayName: false, adoptAvatar: true })
    expect(replace).toHaveBeenCalledWith('/auth/dingtalk/email-completion?redirect=%2Fdashboard')
  })

  it('carries the email and redirect back to the existing account form', async () => {
    const completion = mount(DingTalkEmailCompletionView)
    await flushPromises()
    const email = completion.get('input[type="email"]')
    expect(email.attributes('aria-label')).toBe('auth.emailLabel')
    await email.setValue('demo@example.invalid')
    await completion.findAll('button').find(button => button.text() === 'auth.alreadyHaveAccount')!.trigger('click')
    const query = { bind: '1', email: 'demo@example.invalid', redirect: '/dashboard' }
    expect(replace).toHaveBeenCalledWith({ path: '/auth/dingtalk/callback', query })
    completion.unmount()

    route.query = query
    exchange.mockResolvedValueOnce({ step: 'email_completion' })
    const callback = mount(DingTalkCallbackView)
    await flushPromises()
    expect(callback.get<HTMLInputElement>('input[type="email"]').element.value).toBe(query.email)
    expect(callback.get('input[type="password"]').attributes('autocomplete')).toBe('current-password')
    expect(callback.get('[data-testid="dingtalk-bind-login-submit"]').attributes('disabled')).toBeDefined()
    expect(setPendingAuthSession).toHaveBeenCalledWith(expect.objectContaining({ redirect: query.redirect }))
    expect(replace).toHaveBeenCalledOnce()
  })
})
