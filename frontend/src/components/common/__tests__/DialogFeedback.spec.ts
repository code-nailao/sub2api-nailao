import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { h, nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import UApp from '@nuxt/ui/components/App.vue'
import common from '@/i18n/locales/en/common'
import dashboard from '@/i18n/locales/en/dashboard'
import { useAppStore } from '@/stores/app'
import BaseDialog from '../BaseDialog.vue'
import ConfirmDialog from '../ConfirmDialog.vue'
import EmptyState from '../EmptyState.vue'
import HelpTooltip from '../HelpTooltip.vue'
import Select from '../Select.vue'
import Toast from '../Toast.vue'

enableAutoUnmount(afterEach)
afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
})

function plugins() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/', component: {} }, { path: '/list', name: 'list', component: {} }]
  })
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, ...dashboard } } })
  return [router, i18n] as const
}

function press(key: string, overrides: KeyboardEventInit = {}) {
  document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', {
    bubbles: true, cancelable: true, key, ...overrides
  }))
}

describe('dialog surfaces', () => {
  it('keeps a single drawer, wraps focus through its footer and returns focus on close', async () => {
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    const wrapper = mount(BaseDialog, {
      props: { show: true, placement: 'right', title: 'Details', zIndex: 72, bodyClass: 'custom-body' },
      slots: { default: '<input>', footer: '<button>Done</button>' },
      global: { plugins: [...plugins()] }
    })
    await nextTick()
    const dialogs = document.querySelectorAll<HTMLElement>('[role="dialog"]')
    expect(dialogs).toHaveLength(1)
    const panel = dialogs[0].querySelector('.sources-drawer-panel')!
    expect(dialogs[0].style.zIndex).toBe('72')
    expect(panel.querySelector('.modal-body.custom-body input')).not.toBeNull()
    const close = panel.querySelector('.modal-header button')
    const done = panel.querySelector('.modal-footer button')
    expect(document.activeElement).toBe(close)
    press('Tab', { shiftKey: true })
    expect(document.activeElement).toBe(done)
    press('Tab')
    expect(document.activeElement).toBe(close)
    dialogs[0].click()
    expect(wrapper.emitted('close')).toBeUndefined()
    await wrapper.setProps({ closeOnClickOutside: true })
    dialogs[0].click()
    expect(wrapper.emitted('close')).toHaveLength(1)
    await wrapper.setProps({ show: false })
    expect(document.activeElement).toBe(opener)
  })

  it('lets Escape dismiss a select before the containing dialog', async () => {
    const wrapper = mount(BaseDialog, {
      props: { show: true, title: 'Edit' },
      slots: { default: () => h(Select, { modelValue: null, searchable: true, options: [] }) },
      global: { plugins: [...plugins()] }
    })
    const trigger = document.querySelector<HTMLButtonElement>('.select-trigger')!
    trigger.click()
    await nextTick()
    await nextTick()
    expect(document.activeElement).toBe(document.querySelector('.select-search-input'))
    press('Escape', { isComposing: true })
    expect(trigger.getAttribute('aria-expanded')).toBe('true')
    press('Escape')
    await nextTick()
    expect(document.activeElement).toBe(trigger)
    expect(trigger.getAttribute('aria-expanded')).toBe('false')
    expect(wrapper.emitted('close')).toBeUndefined()
    press('Escape')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('passes through confirmation content and emits only the chosen action', async () => {
    const wrapper = mount(ConfirmDialog, {
      props: { show: true, title: 'Confirm', message: 'Continue?', danger: true, confirmText: 'Remove' },
      slots: { default: '<strong>Additional context</strong>' },
      global: { plugins: [...plugins()] }
    })
    const panel = document.querySelector('[role="dialog"]')!
    expect(panel.textContent).toContain('Continue?')
    expect(panel.querySelector('strong')?.textContent).toBe('Additional context')
    const actions = panel.querySelectorAll<HTMLButtonElement>('.modal-footer button')
    expect([...actions].map(action => action.textContent)).toEqual(['Cancel', 'Remove'])
    actions[1].click()
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    expect(wrapper.emitted('cancel')).toBeUndefined()
    actions[0].click()
    panel.querySelector<HTMLButtonElement>('[aria-label="Close modal"]')!.click()
    expect(wrapper.emitted('cancel')).toHaveLength(2)
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    await wrapper.setProps({ show: false })
    await vi.waitFor(() => expect(document.querySelector('[role="dialog"]')).toBeNull())
  })

  it('opens the default help trigger on keyboard focus and dismisses it with Escape', async () => {
    const wrapper = mount(HelpTooltip, {
      attachTo: document.body,
      props: { content: 'More information' },
      global: { plugins: [...plugins()] }
    })
    const button = wrapper.get('button')
    button.element.focus()
    await nextTick()
    const tip = document.getElementById(button.attributes('aria-describedby')!)!
    expect(tip.textContent).toContain('More information')
    expect(tip.style.display).not.toBe('none')
    press('Escape')
    await nextTick()
    expect(tip.style.display).toBe('none')
    expect(document.activeElement).toBe(button.element)
  })
})

describe('feedback', () => {
  it('uses one live region and the store timers with the app toaster disabled', async () => {
    vi.useFakeTimers()
    const pinia = createPinia()
    mount(UApp, {
      props: { toaster: null },
      slots: { default: () => h(Toast) },
      global: { plugins: [...plugins(), pinia] }
    })
    const store = useAppStore(pinia)
    store.showToast('success', 'Saved', 500)
    store.showToast('warning', 'Review')
    await nextTick()
    const regions = document.querySelectorAll('[aria-live="polite"]')
    expect(regions).toHaveLength(1)
    const region = regions[0]
    expect(region.textContent).toContain('Saved')
    expect(region.querySelector<HTMLElement>('.toast-progress')?.style.animationDuration).toBe('500ms')
    expect(region.querySelectorAll('button')).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(500)
    expect(store.toasts.map(toast => toast.message)).toEqual(['Review'])
    await vi.waitFor(() => expect(region.textContent).not.toContain('Saved'))
    expect(region.textContent).toContain('Review')
    region.querySelector<HTMLButtonElement>('[aria-label="Close notification"]')!.click()
    await nextTick()
    expect(store.toasts).toHaveLength(0)
    await vi.waitFor(() => expect(region.textContent).toBe(''))
  })

  it('supports a local action, custom icon and router destination without double activation', async () => {
    const [router, i18n] = plugins()
    const wrapper = mount(EmptyState, {
      props: { description: 'Nothing here', actionText: 'Create' },
      slots: { icon: '<span>Custom icon</span>' },
      global: { plugins: [router, i18n] }
    })
    await router.isReady()
    expect(wrapper.get('h3').text()).toBe('No data')
    expect(wrapper.text()).toContain('Nothing here')
    expect(wrapper.text()).toContain('Custom icon')
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('action')).toHaveLength(1)
    await wrapper.setProps({ actionTo: { name: 'list' } })
    expect(wrapper.get('a').attributes('href')).toBe('/list')
    await wrapper.get('a').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('list')
    expect(wrapper.emitted('action')).toHaveLength(1)
  })
})
