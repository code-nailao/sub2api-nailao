import { enableAutoUnmount, mount } from '@vue/test-utils'
import { h, nextTick, ref, Teleport } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import BaseDialog from '../BaseDialog.vue'
import ProxySelector from '../ProxySelector.vue'

vi.mock('@/api/admin', () => ({ adminAPI: {} }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

enableAutoUnmount(afterEach)
afterEach(() => document.body.replaceChildren())

function opener() {
  const button = document.body.appendChild(document.createElement('button'))
  button.focus()
  return button
}

function press(key: string, options: KeyboardEventInit = {}) {
  const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...options })
  document.activeElement!.dispatchEvent(event)
  return event
}

describe('BaseDialog keyboard focus', () => {
  it('wraps from the header to the last enabled footer control and back, leaving interior Tab native', async () => {
    mount(BaseDialog, {
      props: { show: true, title: 'Editor' },
      slots: { default: '<input>', footer: '<button>Cancel</button><button type="submit">Save</button>' }
    })
    await nextTick()
    const close = document.querySelector('.modal-header button')
    const [cancel, save] = document.querySelectorAll<HTMLButtonElement>('.modal-footer button')
    expect(document.activeElement).toBe(close)
    expect(press('Tab', { shiftKey: true }).defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(save)
    expect(press('Tab').defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(close)
    cancel.focus()
    expect(press('Tab').defaultPrevented).toBe(false)
    save.disabled = true
    expect(press('Tab').defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(close)
  })

  it('skips unavailable controls on entry and while cycling, including hidden ancestors', async () => {
    mount(BaseDialog, {
      props: { show: true, title: 'Options', showCloseButton: false },
      slots: { default: `
        <input type="hidden"><button disabled tabindex="0">Disabled</button>
        <div hidden><input></div><div style="display: none"><input></div>
        <input id="first"><a href="#details">Details</a>
        <div inert><button>Inactive</button></div><div aria-hidden="true"><input></div>
        <input style="visibility: hidden"><fieldset disabled><input></fieldset>
        <button tabindex="-1">Skip</button>` }
    })
    await nextTick()
    expect(document.activeElement).toBe(document.getElementById('first'))
    press('Tab', { shiftKey: true })
    expect(document.activeElement).toBe(document.querySelector('a'))
    press('Tab')
    expect(document.activeElement).toBe(document.getElementById('first'))
  })

  it('keeps focus on the dialog while controls are unavailable and recovers when one appears', async () => {
    mount(BaseDialog, {
      props: { show: true, title: 'Loading', showCloseButton: false },
      slots: { default: '<button disabled>Continue</button>' }
    })
    await nextTick()
    expect(document.activeElement).toBe(document.querySelector('[role="dialog"]'))
    expect(press('Tab').defaultPrevented).toBe(true)
    const button = document.querySelector('button')!
    button.disabled = false
    press('Tab', { shiftKey: true })
    expect(document.activeElement).toBe(button)
    expect(press('Tab').defaultPrevented).toBe(true)
    button.disabled = true
    expect(press('Tab').defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(document.querySelector('[role="dialog"]'))
  })

  it('wraps at the checked radio even when the group has more options', async () => {
    mount(BaseDialog, {
      props: { show: true, title: 'Mode' },
      slots: { default: '<input type="radio" name="mode" checked><input type="radio" name="mode">' }
    })
    await nextTick()
    press('Tab', { shiftKey: true })
    expect(document.activeElement).toBe(document.querySelector('input:checked'))
    press('Tab')
    expect(document.activeElement).toBe(document.querySelector('.modal-header button'))
  })

  it('keeps a closing panel out of the tab order while the leave transition runs', async () => {
    const trigger = opener()
    const wrapper = mount(BaseDialog, {
      props: { show: true, title: 'Details' },
      global: { stubs: { transition: false } }
    })
    await nextTick()
    const panel = document.querySelector('[role="dialog"]')!
    await wrapper.setProps({ show: false })
    expect(panel.classList.contains('modal-leave-active')).toBe(true)
    expect(panel.hasAttribute('inert')).toBe(true)
    expect(document.activeElement).toBe(trigger)
    expect(press('Tab').defaultPrevented).toBe(false)
    await wrapper.setProps({ show: true })
    await nextTick()
    expect(document.querySelector('[role="dialog"]')!.hasAttribute('inert')).toBe(false)
    expect(document.activeElement).toBe(document.querySelector('.modal-header button'))
  })

  it('limits wrapping to the newest dialog and restores each opener on close or unmount', async () => {
    const trigger = opener()
    const child = mount(BaseDialog, { props: { show: false, title: 'Confirm' }, slots: { default: '<input>' } })
    const parent = mount(BaseDialog, { props: { show: true, title: 'Editor' }, slots: { default: '<button>Review</button>' } })
    await nextTick()
    const review = document.querySelector<HTMLButtonElement>('.modal-body button')!
    review.focus()
    await child.setProps({ show: true })
    await nextTick()
    const close = document.activeElement
    press('Tab', { shiftKey: true })
    expect(document.activeElement).toBe(document.querySelector('input'))
    press('Tab')
    expect(document.activeElement).toBe(close)
    review.focus()
    expect(press('Tab').defaultPrevented).toBe(false)
    document.querySelector('input')!.focus()
    await child.setProps({ show: false })
    expect(document.activeElement).toBe(review)
    parent.unmount()
    expect(document.activeElement).toBe(trigger)
  })

  it('does not steal focus when a lower dialog disappears before its child', async () => {
    const trigger = opener()
    const parent = mount(BaseDialog, { props: { show: true, title: 'Parent' } })
    await nextTick()
    const child = mount(BaseDialog, { props: { show: true, title: 'Child' } })
    await nextTick()
    const focused = document.activeElement
    await parent.setProps({ show: false })
    expect(document.activeElement).toBe(focused)
    await child.setProps({ show: false })
    expect(document.activeElement).toBe(trigger)
  })

  it('falls back inside the parent when the child trigger disappears', async () => {
    mount(BaseDialog, { props: { show: true, title: 'Parent' }, slots: { default: '<input>' } })
    await nextTick()
    const trigger = document.querySelector('input')!
    trigger.focus()
    const child = mount(BaseDialog, { props: { show: true, title: 'Child' } })
    await nextTick()
    trigger.remove()
    child.unmount()
    expect(document.activeElement).toBe(document.querySelector('.modal-header button'))
  })

  it('preserves the original opener when a loading dialog is replaced by the editor', async () => {
    const trigger = opener()
    const ready = ref(false)
    const host = mount({
      render: () => ready.value
        ? h(BaseDialog, { key: 'editor', show: true, title: 'Editor' })
        : h(BaseDialog, { key: 'pending', show: true, title: 'Loading' })
    })
    await nextTick()
    ready.value = true
    await nextTick()
    await nextTick()
    expect(document.activeElement).toBe(document.querySelector('.modal-header button'))
    host.unmount()
    expect(document.activeElement).toBe(trigger)
  })

  it.each(['disabled', 'removed'])('skips a %s opener', async state => {
    const trigger = opener()
    const focus = vi.spyOn(trigger, 'focus')
    const dialog = mount(BaseDialog, { props: { show: true, title: 'Editor' } })
    await nextTick()
    if (state === 'disabled') trigger.disabled = true
    else trigger.remove()
    await dialog.setProps({ show: false })
    expect(focus).not.toHaveBeenCalled()
  })

  it('lets the inline proxy dropdown handle Escape before the account dialog', async () => {
    const dialog = mount(BaseDialog, {
      props: { show: true, title: 'Editor' },
      slots: { default: () => h(ProxySelector, { modelValue: null, proxies: [] }) }
    })
    await nextTick()
    document.querySelector<HTMLButtonElement>('.select-trigger')!.click()
    await nextTick()
    await nextTick()
    expect(document.activeElement).toBe(document.querySelector('.select-search-input'))
    press('Escape')
    await nextTick()
    expect(document.querySelector('.select-dropdown')).toBeNull()
    expect(dialog.emitted('close')).toBeUndefined()
    press('Escape')
    expect(dialog.emitted('close')).toHaveLength(1)
  })

  it('respects handled keys, composition, shortcuts and a separately teleported popup', async () => {
    const dialog = mount(BaseDialog, {
      props: { show: true, title: 'Editor' },
      slots: { default: () => [
        h('input'),
        h(Teleport, { to: 'body' }, h('div', { role: 'listbox', tabindex: -1 }))
      ] }
    })
    await nextTick()
    const input = document.querySelector('input')!
    input.focus()
    input.addEventListener('keydown', event => event.preventDefault(), { once: true })
    press('Tab')
    expect(document.activeElement).toBe(input)
    expect(press('Tab', { isComposing: true }).defaultPrevented).toBe(false)
    expect(press('Tab', { ctrlKey: true }).defaultPrevented).toBe(false)
    const popup = document.querySelector<HTMLElement>('[role="listbox"]')!
    popup.focus()
    expect(press('Tab').defaultPrevented).toBe(false)
    press('Escape')
    expect(document.activeElement).toBe(popup)
    expect(dialog.emitted('close')).toBeUndefined()
  })
})
