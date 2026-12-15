import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { routeLocationKey, START_LOCATION } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import SetupWizardView from '../SetupWizardView.vue'

const api = vi.hoisted(() => ({ testDatabase: vi.fn(), testRedis: vi.fn(), install: vi.fn() }))
vi.mock('@/api/setup', () => api)
vi.mock('@/api/client', () => ({ buildGatewayUrl: (path: string) => path }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

enableAutoUnmount(afterEach)

function render() {
  const wrapper = mount(SetupWizardView, {
    attachTo: document.body,
    global: { provide: { [routeLocationKey]: START_LOCATION } }
  })
  const button = (key: string) => wrapper.findAll('button').find(item => item.text().includes(key))!
  function checkStep(title: string) {
    expect(wrapper.get('[aria-current="step"]').text()).toContain(title)
    expect(wrapper.get('h2').text()).toBe(title)
    for (const label of wrapper.findAll('label[for]')) {
      expect(wrapper.get('#' + label.attributes('for')).element).toBe(label.element.control)
    }
  }
  return { wrapper, button, checkStep }
}

describe('SetupWizardView', () => {
  beforeEach(() => vi.resetAllMocks())

  it('requires successful connection tests and a matching confirmation before review', async () => {
    const { wrapper, button, checkStep } = render()
    checkStep('setup.database.title')
    const next = () => button('common.next')
    expect(next().element.disabled).toBe(true)
    await wrapper.get('#setup-database-port').setValue('1234')
    await button('setup.status.testConnection').trigger('click')
    await flushPromises()
    expect(api.testDatabase).toHaveBeenCalledWith(expect.objectContaining({ port: 1234 }))
    await next().trigger('click')
    checkStep('setup.redis.title')
    expect(document.activeElement).toBe(wrapper.get('h2').element)
    expect(next().element.disabled).toBe(true)
    const toggle = wrapper.get('[role="switch"]')
    expect(toggle.attributes('aria-labelledby')).toBe('setup-tls-label')
    await toggle.trigger('click')
    await button('setup.status.testConnection').trigger('click')
    await flushPromises()
    expect(api.testRedis).toHaveBeenCalledWith(expect.objectContaining({ enable_tls: true }))
    await next().trigger('click')
    checkStep('setup.admin.title')
    await wrapper.get('#setup-admin-email').setValue('admin@example.invalid')
    await wrapper.get('#setup-admin-password').setValue('sample-input')
    const confirm = wrapper.get('#setup-admin-confirmPassword')
    await confirm.setValue('different')
    expect(confirm.attributes('aria-invalid')).toBe('true')
    expect(wrapper.get('#' + confirm.attributes('aria-describedby')).text()).toBe('setup.admin.passwordMismatch')
    expect(next().element.disabled).toBe(true)
    await confirm.setValue('sample-input')
    expect(confirm.attributes('aria-invalid')).toBe('false')
    await next().trigger('click')
    checkStep('setup.ready.title')
    expect(wrapper.text()).toContain('admin@example.invalid')
    expect(wrapper.text()).not.toContain('sample-input')
    expect(api.install).not.toHaveBeenCalled()
    await button('common.back').trigger('click')
    checkStep('setup.admin.title')
    expect(document.activeElement).toBe(wrapper.get('h2').element)
  })

  it('announces a failed connection and leaves the user on the same step', async () => {
    api.testDatabase.mockRejectedValueOnce(new Error('Unavailable'))
    const { wrapper, button, checkStep } = render()
    await button('setup.status.testConnection').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Unavailable')
    expect(button('common.next').element.disabled).toBe(true)
    checkStep('setup.database.title')
    expect(api.testRedis).not.toHaveBeenCalled()
    expect(api.install).not.toHaveBeenCalled()
  })
})
