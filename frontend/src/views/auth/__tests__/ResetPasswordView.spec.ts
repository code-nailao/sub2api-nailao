import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ResetPasswordView from '../ResetPasswordView.vue'

const { route, resetPassword, showError, showSuccess } = vi.hoisted(() => ({
  route: { query: {} as Record<string, string> },
  resetPassword: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn()
}))
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/auth', () => ({ resetPassword }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('@/components/layout', () => ({
  AuthLayout: { template: '<div><slot/><slot name="footer"/></div>' }
}))

enableAutoUnmount(afterEach)

async function render() {
  const wrapper = mount(ResetPasswordView, {
    global: { stubs: { RouterLink: { template: '<a><slot/></a>' } } }
  })
  await flushPromises()
  return wrapper
}

describe('ResetPasswordView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    route.query = {}
  })

  it('keeps invalid links out of the password form', async () => {
    const wrapper = await render()
    expect(wrapper.get('[role="alert"]').text()).toContain('auth.invalidResetLink')
    expect(wrapper.find('form').exists()).toBe(false)
    expect(resetPassword).not.toHaveBeenCalled()
  })

  it('keeps independent visibility controls and validates a match before submission', async () => {
    route.query = { email: 'demo@example.invalid', token: 'test' }
    const wrapper = await render()
    expect(wrapper.get('#email').attributes('readonly')).toBeDefined()
    const password = wrapper.get('#password')
    const confirmation = wrapper.get('#confirmPassword')
    await password.setValue('sample-input')
    await confirmation.setValue('different')
    await wrapper.get('button[aria-controls="confirmPassword"]').trigger('click')
    expect(password.attributes('type')).toBe('password')
    expect(confirmation.attributes('type')).toBe('text')
    await wrapper.get('form').trigger('submit')
    expect(confirmation.attributes('aria-invalid')).toBe('true')
    expect(resetPassword).not.toHaveBeenCalled()
    await confirmation.setValue('sample-input')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(resetPassword).toHaveBeenCalledOnce()
    expect(resetPassword).toHaveBeenCalledWith({ ...route.query, new_password: 'sample-input' })
    expect(wrapper.get('[role="status"]').text()).toContain('auth.passwordResetSuccess')
    expect(wrapper.find('form').exists()).toBe(false)
  })
})
