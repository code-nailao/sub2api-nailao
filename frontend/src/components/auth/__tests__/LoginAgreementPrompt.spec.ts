import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import LoginAgreementPrompt from '../LoginAgreementPrompt.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

const documents = [{ id: 'terms', title: 'Terms', content_md: '' }]

function render(mode: 'modal' | 'checkbox') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { template: '<div />' } },
      { path: '/legal/:documentId', name: 'LegalDocument', component: { template: '<div />' } }
    ]
  })
  return mount(defineComponent({
    components: { LoginAgreementPrompt },
    setup: () => ({ documents, mode, visible: ref(false), accepted: ref(false) }),
    template: `
      <form>
        <input type="email" :disabled="!accepted" />
        <LoginAgreementPrompt
          :mode="mode"
          :accepted="accepted"
          :visible="visible"
          :documents="documents"
          @open="visible = true"
          @accept="accepted = true; visible = false"
          @reject="accepted = false; visible = false"
        />
      </form>
    `
  }), { attachTo: document.body, global: { plugins: [router] } })
}

describe('LoginAgreementPrompt', () => {
  it('focuses the document before the decision and restores focus according to the choice', async () => {
    const wrapper = render('modal')
    const trigger = wrapper.get('button[aria-haspopup="dialog"]')
    await trigger.trigger('click')
    await flushPromises()
    const modal = new DOMWrapper(document.body.querySelector<HTMLElement>('[role="dialog"]')!)
    expect(modal.get('a').attributes('href')).toBe('/legal/terms')
    expect(modal.get('a').attributes('target')).toBe('_blank')
    expect(document.activeElement).toBe(modal.get('a').element)
    await modal.get('a').trigger('keydown', { key: 'Escape' })
    expect(trigger.attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('input').attributes('disabled')).toBeDefined()
    await modal.findAll('button')[0].trigger('click')
    await vi.waitFor(() => expect(document.activeElement).toBe(trigger.element))
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('input').attributes('disabled')).toBeDefined()

    await trigger.trigger('click')
    await flushPromises()
    const reopened = new DOMWrapper(document.body.querySelector<HTMLElement>('[role="dialog"]')!)
    await reopened.findAll('button')[1].trigger('click')
    await vi.waitFor(() => expect(document.activeElement).toBe(wrapper.get('input').element))
    expect(wrapper.get('input').attributes('disabled')).toBeUndefined()
    expect(document.body.querySelector('[role="dialog"]')).toBeNull()
  })

  it('keeps checkbox mode reversible and document links separate from consent', async () => {
    const wrapper = render('checkbox')
    const checkbox = wrapper.get('input[type="checkbox"]')
    expect(wrapper.get('label').attributes('for')).toBe(checkbox.attributes('id'))
    expect(wrapper.get('a').attributes('rel')).toBe('noopener noreferrer')
    expect(wrapper.get('input[type="email"]').attributes('disabled')).toBeDefined()
    await checkbox.setValue(true)
    expect(wrapper.get('input[type="email"]').attributes('disabled')).toBeUndefined()
    await checkbox.setValue(false)
    expect(wrapper.get('input[type="email"]').attributes('disabled')).toBeDefined()
    expect(document.body.querySelector('[role="dialog"]')).toBeNull()
  })
})
