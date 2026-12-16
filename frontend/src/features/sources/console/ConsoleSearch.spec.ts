import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import ConsoleSearch from './ConsoleSearch.vue'

const setMode = vi.hoisted(() => vi.fn())
vi.mock('@/features/sources/useAppearance', async importOriginal => ({
  ...await importOriginal<typeof import('../useAppearance')>(),
  useAppearance: () => ({ mode: 'light', setMode }),
}))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/keys' }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const sections = [
  { name: 'workspace', items: [
    { label: 'API Keys', path: '/keys', icon: null },
    { label: 'Usage', path: '/usage', icon: null },
    { label: 'Models', path: '/model-plaza?embedded=1', icon: null },
  ] },
  { name: 'billing', items: [{ label: 'Store', path: '/custom/shop', icon: null }] },
]

function render() {
  const wrapper = mount(ConsoleSearch, { props: { sections, collapsed: false }, attachTo: document.body })
  // jsdom does not implement the browser dialog or its focus and scroll behavior.
  const dialog = wrapper.get('dialog').element as HTMLDialogElement
  dialog.showModal = () => { dialog.open = true }
  dialog.close = () => { dialog.open = false; dialog.dispatchEvent(new Event('close')) }
  return wrapper
}
let wrapper: ReturnType<typeof render>
beforeEach(() => { wrapper = render() })
afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  setMode.mockClear()
})

function shortcut(modifier: 'ctrlKey' | 'metaKey' = 'ctrlKey') {
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', [modifier]: true, cancelable: true }))
  return nextTick()
}

// jsdom does not run CSS transitions. Control the browser's completion signal
// instead of testing against a second copy of the CSS duration.
function pendingFade(dialog: HTMLDialogElement) {
  let finish!: () => void
  let cancel!: () => void
  const finished = new Promise<void>((resolve, reject) => { finish = resolve; cancel = reject })
  dialog.getAnimations = () => [{ transitionProperty: 'opacity', finished } as unknown as CSSTransition]
  return { finish, cancel }
}

describe('console navigation search', () => {
  it.each(['Escape', 'backdrop', 'close button', 'shortcut'])('keeps the list and scroll lock until %s finishes the exit', async source => {
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    const fade = pendingFade(dialog)
    await wrapper.get('.console-search').trigger('click')
    expect(dialog.classList.contains('is-visible')).toBe(true)
    if (source === 'Escape') {
      const cancel = new Event('cancel', { cancelable: true })
      dialog.dispatchEvent(cancel)
      expect(cancel.defaultPrevented).toBe(true)
    } else if (source === 'shortcut') await shortcut('metaKey')
    else await wrapper.get(source === 'backdrop' ? 'dialog' : '.search-close').trigger('click')

    expect(dialog.open).toBe(true)
    expect(dialog.classList.contains('is-visible')).toBe(false)
    expect(wrapper.find('[role=listbox]').exists()).toBe(true)
    expect(document.body.style.getPropertyValue('--console-search-padding')).not.toBe('')
    await wrapper.get('input').trigger('keydown', { key: 'Enter' })
    fade.finish()
    await flushPromises()
    expect(dialog.open).toBe(false)
    expect(wrapper.find('[role=listbox]').exists()).toBe(false)
    expect(document.body.style.getPropertyValue('--console-search-padding')).toBe('')
    expect(wrapper.emitted('navigate')).toBeUndefined()
  })

  it('reverses a pending selection in place and ignores its completion during the next exit', async () => {
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    const showModal = vi.spyOn(dialog, 'showModal')
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockImplementation(() => window.innerWidth - (dialog.open ? 0 : 13))
    await shortcut('metaKey')
    const input = wrapper.get('input')
    const list = wrapper.get('[role=listbox]').element
    const first = pendingFade(dialog)
    await input.trigger('keydown', { key: 'ArrowDown' })
    list.scrollTop = 90
    await input.trigger('keydown', { key: 'Enter' })
    await shortcut('metaKey')
    expect(showModal).toHaveBeenCalledTimes(1)
    expect(document.activeElement).toBe(input.element)
    expect(input.element.readOnly).toBe(false)
    expect(list.scrollTop).toBe(0)
    expect(wrapper.get('[aria-selected=true]').text()).toContain('API Keys')
    expect(document.body.style.getPropertyValue('--console-search-padding')).toBe('13px')

    const second = pendingFade(dialog)
    await input.trigger('keydown', { key: 'Enter' })
    await input.trigger('keydown', { key: 'Enter' })
    first.cancel()
    await flushPromises()
    expect(dialog.open).toBe(true)
    expect(wrapper.emitted('navigate')).toBeUndefined()
    second.finish()
    await flushPromises()
    expect(dialog.open).toBe(false)
    expect(wrapper.emitted('navigate')).toEqual([['/keys']])
  })

  it('closes immediately without a transition and releases the lock if motion stops mid-exit', async () => {
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    dialog.getAnimations = () => []
    await shortcut()
    dialog.dispatchEvent(new Event('cancel', { cancelable: true }))
    expect(dialog.open).toBe(false)
    await shortcut()
    const fade = pendingFade(dialog)
    await shortcut()
    fade.cancel()
    await flushPromises()
    expect(dialog.open).toBe(false)
    expect(document.body.style.getPropertyValue('--console-search-padding')).toBe('')
  })

  it('discards a pending command when the sidebar unmounts', async () => {
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    const fade = pendingFade(dialog)
    await shortcut()
    await wrapper.get('input').setValue('dark')
    await wrapper.get('[role=option]').trigger('click')
    wrapper.unmount()
    fade.finish()
    await flushPromises()
    expect(setMode).not.toHaveBeenCalled()
    expect(document.body.style.getPropertyValue('--console-search-padding')).toBe('')
  })

  it('compensates only the scrollbar present before opening and releases the lock on close or unmount', async () => {
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    const width = vi.spyOn(Element.prototype, 'clientWidth', 'get')
      .mockImplementation(() => window.innerWidth - (dialog.open ? 0 : 13))
    const padding = () => document.body.style.getPropertyValue('--console-search-padding')
    await shortcut()
    expect(padding()).toBe('13px')
    await wrapper.get('dialog').trigger('click')
    expect(dialog.open).toBe(false)
    expect(padding()).toBe('')

    width.mockReturnValue(window.innerWidth)
    await shortcut()
    expect(padding()).toBe('0px')
    wrapper.unmount()
    expect(padding()).toBe('')
  })

  it('reopens before a queued native close event and ignores that stale event', async () => {
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    await shortcut()
    await wrapper.get('input').setValue('usage')
    dialog.open = false
    await shortcut()
    dialog.dispatchEvent(new Event('close'))
    await nextTick()
    expect(dialog.open).toBe(true)
    expect(wrapper.get('.console-search').attributes('aria-expanded')).toBe('true')
    expect((wrapper.get('input').element as HTMLInputElement).value).toBe('')
    await shortcut()
    expect(dialog.open).toBe(false)
  })

  it('keeps the original page position through native dialog focus and dismissal', async () => {
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    const input = wrapper.get('input').element
    const focus = vi.spyOn(input, 'focus')
    const scroll = vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
    vi.stubGlobal('scrollY', 640)
    dialog.showModal = () => {
      dialog.open = true
      dialog.querySelector<HTMLElement>('[autofocus]')?.focus()
      vi.stubGlobal('scrollY', 0)
    }
    await shortcut()
    expect(focus).toHaveBeenCalledTimes(1)
    expect(focus).toHaveBeenCalledWith({ preventScroll: true })
    expect(document.activeElement).toBe(input)
    expect(scroll).toHaveBeenCalledWith({ left: 0, top: 640, behavior: 'instant' })
    vi.stubGlobal('scrollY', 560)
    dialog.close()
    expect(scroll).toHaveBeenCalledTimes(2)
    expect(scroll).toHaveBeenLastCalledWith({ left: 0, top: 640, behavior: 'instant' })
  })

  it('does not scroll a new route back when the native close event arrives after navigation', async () => {
    vi.stubGlobal('scrollY', 640)
    const scroll = vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
    const dialog = wrapper.get('dialog').element as HTMLDialogElement
    dialog.close = () => { dialog.open = false }
    await shortcut()
    await wrapper.get('input').trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('navigate')).toEqual([['/keys']])
    vi.stubGlobal('scrollY', 0)
    dialog.dispatchEvent(new Event('close'))
    expect(scroll).not.toHaveBeenCalled()
  })

  it('opens on click, matches aliases and paths, and preserves the original query string on selection', async () => {
    await wrapper.get('.console-search').trigger('click')
    const input = wrapper.get('[role=combobox]')
    expect(document.activeElement).toBe(input.element)
    await input.setValue('  用量 ')
    expect(wrapper.get('[role=option]').text()).toContain('Usage')
    await input.setValue('账单')
    expect(wrapper.findAll('[role=option]')).toHaveLength(0)
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('navigate')).toBeUndefined()
    await input.setValue('/MODEL-PLAZA')
    await input.trigger('keydown', { key: 'Enter', isComposing: true })
    // WebKit can send the candidate-confirming key after compositionend.
    await input.trigger('keydown', { key: 'Enter', isComposing: false, keyCode: 229 })
    expect(wrapper.emitted('navigate')).toBeUndefined()
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('navigate')).toEqual([['/model-plaza?embedded=1']])
    expect(wrapper.get('.console-search').attributes('aria-expanded')).toBe('false')
  })

  it('wraps keyboard selection, resets on reopen, and uses the current visible destinations', async () => {
    await wrapper.setProps({ collapsed: true })
    await shortcut()
    const input = wrapper.get('[role=combobox]')
    const list = wrapper.get('[role=listbox]').element
    const options = wrapper.findAll('[role=option]')
    vi.spyOn(list, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 100, 300, 160))
    vi.spyOn(options[options.length - 1].element, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 320, 300, 40))
    vi.spyOn(options[0].element, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 300, 40))
    await input.trigger('keydown', { key: 'ArrowUp' })
    expect(wrapper.get('[aria-selected=true]').text()).toContain('nav.appearanceSystem')
    expect(list.scrollTop).toBe(100)
    await input.trigger('keydown', { key: 'ArrowDown' })
    expect(wrapper.get('[aria-selected=true]').text()).toContain('API Keys')
    expect(list.scrollTop).toBe(0)
    await input.setValue('store')
    await wrapper.setProps({ sections: sections.slice(0, 1) })
    expect(wrapper.find('[role=option]').exists()).toBe(false)
    await shortcut()
    await shortcut()
    expect((input.element as HTMLInputElement).value).toBe('')
    expect(wrapper.get('[aria-selected=true]').text()).toContain('API Keys')
  })

  it('leaves existing dialogs alone and applies an appearance command without navigating', async () => {
    const modal = document.createElement('div')
    modal.setAttribute('aria-modal', 'true')
    document.body.append(modal)
    await shortcut()
    modal.remove()
    expect(wrapper.get('dialog').attributes('open')).toBeUndefined()
    await shortcut()
    await wrapper.get('[role=combobox]').setValue('dark')
    await wrapper.get('[role=option]').trigger('click')
    expect(setMode).toHaveBeenCalledWith('dark')
    expect(wrapper.emitted('navigate')).toBeUndefined()
  })
})
