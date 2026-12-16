import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import TotpLoginModal from '@/components/auth/TotpLoginModal.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp } from '@/composables/useStepUp'

enableAutoUnmount(afterEach)

const { showErrorMock, stepUp } = vi.hoisted(() => ({
  showErrorMock: vi.fn(),
  stepUp: vi.fn(),
}))

vi.mock('@/api', () => ({ totpAPI: { stepUp } }))

function dialog() {
  const modal = document.body.querySelector<HTMLElement>('[role="dialog"]')
  expect(modal).not.toBeNull()
  return new DOMWrapper(modal!)
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key,
  }),
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showError: (...args: any[]) => showErrorMock(...args),
  }),
}))

describe('TotpLoginModal', () => {
  beforeEach(() => {
    showErrorMock.mockReset()
  })

  it('sends verification errors to toast and does not render inline red text', async () => {
    const wrapper = mount(TotpLoginModal, {
      props: {
        tempToken: 'temp-token',
        userEmailMasked: 'u***@example.com',
      },
    })

    ;(wrapper.vm as unknown as { setError: (message: string) => void }).setError('Invalid code')
    await wrapper.vm.$nextTick()

    await flushPromises()
    expect(showErrorMock).toHaveBeenCalledWith('Invalid code')
    expect(dialog().text()).toContain('profile.totp.loginTitle')
    expect(dialog().text()).not.toContain('Invalid code')
    expect(dialog().find('.bg-red-50').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Invalid code')
    expect(wrapper.find('.bg-red-50').exists()).toBe(false)
  })

  it('keeps digit focus, paste, busy state, reset and cancellation on the login dialog', async () => {
    const wrapper = mount(TotpLoginModal, { props: { tempToken: 'test' } })
    await flushPromises()
    const modal = dialog()
    const cells = modal.findAll<HTMLInputElement>('input[maxlength="1"]')
    expect(cells).toHaveLength(6)
    expect(document.activeElement).toBe(cells[0].element)
    expect(cells[5].attributes('aria-label')).toContain('6 / 6')
    await cells[0].setValue('3')
    await flushPromises()
    expect(document.activeElement).toBe(cells[1].element)
    await cells[1].trigger('keydown', { key: 'Backspace' })
    expect(document.activeElement).toBe(cells[0].element)
    await cells[0].trigger('paste', { clipboardData: { getData: () => '102 938' } })
    await flushPromises()
    expect(wrapper.emitted('verify')).toEqual([['102938']])
    const exposed = wrapper.vm as unknown as {
      setVerifying: (value: boolean) => void
      setError: (message: string) => void
    }
    exposed.setVerifying(true)
    await flushPromises()
    expect(cells.every(cell => cell.element.disabled)).toBe(true)
    expect(modal.get('button').attributes('disabled')).toBeDefined()
    expect(modal.text()).toContain('common.verifying')
    exposed.setError('Invalid code')
    exposed.setVerifying(false)
    await flushPromises()
    expect(cells.every(cell => cell.element.value === '')).toBe(true)
    expect(document.activeElement).toBe(cells[0].element)
    await modal.get('button').trigger('click')
    expect(wrapper.emitted('cancel')).toHaveLength(1)
  })
})

describe('TotpStepUpDialog', () => {
  it('reopens with empty inputs, submits autofill and resolves the controller once', async () => {
    const controller = useStepUp()
    mount(TotpStepUpDialog, { props: { controller } })
    const cancelled = controller.prompt()
    await flushPromises()
    expect(dialog().text()).toContain('stepUp.title')
    await dialog().get('input[maxlength="1"]').setValue('1')
    await dialog().get('button').trigger('click')
    expect(await cancelled).toBe(false)
    await flushPromises()
    expect(document.body.querySelector('[role="dialog"]')).toBeNull()
    const verified = controller.prompt()
    await flushPromises()
    const modal = dialog()
    expect(modal.findAll<HTMLInputElement>('input[maxlength="1"]').every(cell => cell.element.value === '')).toBe(true)
    expect(document.activeElement).toBe(modal.get('input[maxlength="1"]').element)
    await modal.get('input[autocomplete="one-time-code"]').setValue('123456')
    await flushPromises()
    expect(stepUp).toHaveBeenCalledOnce()
    expect(stepUp).toHaveBeenCalledWith('123456')
    expect(await verified).toBe(true)
    expect(document.body.querySelector('[role="dialog"]')).toBeNull()
  })
})
