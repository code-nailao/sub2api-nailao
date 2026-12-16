import { DOMWrapper, enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { nextTick } from 'vue'
import common from '@/i18n/locales/en/common'
import Input from '../Input.vue'
import TextArea from '../TextArea.vue'
import Toggle from '../Toggle.vue'
import Select from '../Select.vue'
import SearchInput from '../SearchInput.vue'

enableAutoUnmount(afterEach)
afterEach(() => {
  document.body.replaceChildren()
  vi.useRealTimers()
})

function selectPlugins() {
  return [
    createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: {} }] }),
    createI18n({ legacy: false, locale: 'en', messages: { en: common } })
  ]
}

describe('common form controls', () => {
  it('preserves the numeric input text, change payload and Enter event', async () => {
    const wrapper = mount(Input, {
      props: { modelValue: 0, type: 'number', id: 'quantity', label: 'Quantity', required: true }
    })
    const input = wrapper.get('input')
    expect(input.element.value).toBe('0')
    expect(input.element.required).toBe(true)
    expect(wrapper.get('label').attributes('for')).toBe('quantity')
    await input.setValue('3.50')
    await input.trigger('keyup', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')).toEqual([['3.50']])
    expect(wrapper.emitted('change')).toEqual([['3.50']])
    expect(wrapper.emitted('enter')?.[0][0]).toBeInstanceOf(KeyboardEvent)
    await wrapper.setProps({ modelValue: null })
    expect(input.element.value).toBe('')
  })

  it('keeps both input slots and exposes focus and selection on the native field', async () => {
    const wrapper = mount(Input, {
      attachTo: document.body,
      props: { modelValue: 'example', label: 'Name', hint: 'Hint', autocomplete: 'name' },
      slots: { prefix: '<span>Prefix</span>', suffix: '<button type="button">Suffix</button>' }
    })
    const input = wrapper.get('input')
    expect(input.element.autocomplete).toBe('name')
    expect(wrapper.get('label').attributes('for')).toBe(input.element.id)
    expect(wrapper.text()).toContain('Prefix')
    expect(wrapper.get('button').text()).toBe('Suffix')
    wrapper.vm.focus()
    expect(document.activeElement).toBe(input.element)
    wrapper.vm.select()
    expect([input.element.selectionStart, input.element.selectionEnd]).toEqual([0, 7])
    input.element.blur()
    expect(wrapper.emitted('focus')?.[0][0]).toBeInstanceOf(FocusEvent)
    expect(wrapper.emitted('blur')?.[0][0]).toBeInstanceOf(FocusEvent)
    const message = input.attributes('aria-describedby')!
    expect(document.getElementById(message)?.textContent).toBe('Hint')
    await wrapper.setProps({ error: 'Invalid', readonly: true })
    expect(document.getElementById(message)?.textContent).toBe('Invalid')
    expect(input.attributes('aria-invalid')).toBe('true')
    expect(input.element.readOnly).toBe(true)
    expect(wrapper.text()).not.toContain('Hint')
  })

  it('accepts string rows, preserves newlines and controls the textarea through its ref', async () => {
    const wrapper = mount(TextArea, {
      attachTo: document.body,
      props: { modelValue: null, rows: '5', label: 'Notes', required: true }
    })
    const field = wrapper.get('textarea')
    expect(field.element.rows).toBe(5)
    expect(field.element.required).toBe(true)
    expect(field.element.value).toBe('')
    expect(wrapper.get('label').attributes('for')).toBe(field.element.id)
    await field.setValue('A\nB')
    expect(wrapper.emitted('update:modelValue')).toEqual([['A\nB']])
    expect(wrapper.emitted('change')).toEqual([['A\nB']])
    await wrapper.setProps({ modelValue: 'A\nB' })
    wrapper.vm.focus()
    wrapper.vm.select()
    expect(document.activeElement).toBe(field.element)
    expect([field.element.selectionStart, field.element.selectionEnd]).toEqual([0, 3])
    field.element.blur()
    expect(wrapper.emitted('focus')).toHaveLength(1)
    expect(wrapper.emitted('blur')).toHaveLength(1)
    await wrapper.setProps({ disabled: true, error: 'Required', hint: 'Hint' })
    expect(field.element.disabled).toBe(true)
    expect(field.attributes('aria-invalid')).toBe('true')
    expect(wrapper.text()).not.toContain('Hint')
  })

  it('forwards switch attributes and emits one controlled boolean per activation', async () => {
    const wrapper = mount(Toggle, {
      props: { modelValue: false },
      attrs: { id: 'setting', 'aria-labelledby': 'label', 'aria-describedby': 'hint', 'data-testid': 'switch' }
    })
    const button = wrapper.get<HTMLButtonElement>('button[role="switch"]')
    expect(button.attributes()).toMatchObject({
      type: 'button', id: 'setting', 'aria-checked': 'false',
      'aria-labelledby': 'label', 'aria-describedby': 'hint', 'data-testid': 'switch'
    })
    await button.trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([[true]])
    expect(button.attributes('aria-checked')).toBe('false')
    await wrapper.setProps({ modelValue: true })
    expect(button.attributes('aria-checked')).toBe('true')
    await button.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')).toEqual([[true], [false]])
  })

  it('forwards the native disabled attribute to the switch button', () => {
    const wrapper = mount(Toggle, { props: { modelValue: false }, attrs: { disabled: true } })
    const button = wrapper.get<HTMLButtonElement>('button[role="switch"]').element
    expect(button.disabled).toBe(true)
    button.click()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })
})

describe('search and selection', () => {
  it('commits once when the browser sends both compositionend and a final input', async () => {
    vi.useFakeTimers()
    const wrapper = mount(SearchInput, { props: { modelValue: '' } })
    const field = wrapper.get('input')
    await field.trigger('compositionstart')
    field.element.value = '搜索'
    await field.trigger('compositionend')
    await field.trigger('input')
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.emitted('update:modelValue')).toEqual([['搜索']])
    expect(wrapper.emitted('search')).toEqual([['搜索']])
  })

  it('allows pasting the same search again after the parent clears committed text', async () => {
    vi.useFakeTimers()
    const wrapper = mount(SearchInput, { props: { modelValue: '' } })
    const field = wrapper.get('input')
    await field.trigger('compositionstart')
    field.element.value = '查找'
    await field.trigger('compositionend')
    await wrapper.setProps({ modelValue: '查找' })
    await vi.advanceTimersByTimeAsync(300)
    await wrapper.setProps({ modelValue: '' })
    await field.setValue('查找')
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.emitted('search')).toEqual([['查找'], ['查找']])
  })

  it('does not send a remote query until composition ends', async () => {
    vi.useFakeTimers()
    const wrapper = mount(Select, {
      props: { remote: true, modelValue: null, options: [] },
      global: { plugins: selectPlugins() }
    })
    await wrapper.get('.select-trigger').trigger('click')
    const field = new DOMWrapper(document.querySelector<HTMLInputElement>('.select-search-input')!)
    await field.trigger('compositionstart')
    field.element.value = 'sou'
    await field.trigger('input')
    await vi.advanceTimersByTimeAsync(400)
    expect(wrapper.emitted('search')).toBeUndefined()
    field.element.value = ' 搜索 '
    await field.trigger('compositionend')
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.emitted('search')).toEqual([['搜索']])
  })

  it('retains the IME draft when the search input rerenders without publishing it', async () => {
    vi.useFakeTimers()
    const wrapper = mount(SearchInput, { props: { modelValue: 'A' } })
    const field = wrapper.get('input')
    await field.trigger('compositionstart')
    field.element.value = 'Azhong'
    field.element.dispatchEvent(new InputEvent('input', { isComposing: true, bubbles: true }))
    await wrapper.setProps({ placeholder: 'Filter' })
    expect(field.element.value).toBe('Azhong')
    await vi.advanceTimersByTimeAsync(400)
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(wrapper.emitted('search')).toBeUndefined()

    field.element.value = 'A中'
    await field.trigger('compositionend')
    await field.trigger('input')
    expect(wrapper.emitted('update:modelValue')).toEqual([['A中']])
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.emitted('search')).toEqual([['A中']])
  })

  it.each(['hover', 'remote'])('keeps the unfiltered IME draft across a %s update', async (update) => {
    vi.useFakeTimers()
    const remote = update === 'remote'
    const wrapper = mount(Select, {
      attachTo: document.body,
      props: {
        modelValue: null, searchable: true, remote,
        options: [{ value: 'one', label: 'One' }, { value: 'two', label: '中文' }]
      },
      global: { plugins: selectPlugins() }
    })
    await wrapper.get('button').trigger('click')
    await nextTick()
    const field = new DOMWrapper(document.querySelector<HTMLInputElement>('.select-search-input')!)
    await field.trigger('compositionstart')
    field.element.value = 'zhong'
    field.element.dispatchEvent(new InputEvent('input', { isComposing: true, bubbles: true }))
    await nextTick()
    const items = document.querySelectorAll<HTMLElement>('[role="option"]')
    expect(items).toHaveLength(2)
    if (remote) {
      await wrapper.setProps({ options: [], loading: true })
    } else {
      items[1].dispatchEvent(new MouseEvent('mouseenter'))
      await nextTick()
      expect(field.attributes('aria-activedescendant')).toBe(items[1].id)
    }
    expect(document.activeElement).toBe(field.element)
    expect(field.element.value).toBe('zhong')
    await vi.advanceTimersByTimeAsync(400)
    expect(wrapper.emitted('search')).toBeUndefined()
    expect(wrapper.emitted('change')).toBeUndefined()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()

    field.element.value = '中'
    await field.trigger('compositionend')
    await field.trigger('input')
    await vi.advanceTimersByTimeAsync(300)
    if (remote) {
      expect(wrapper.emitted('search')).toEqual([['中']])
    } else {
      expect(document.querySelectorAll('[role="option"]')).toHaveLength(1)
      expect(document.querySelector('[role="option"]')?.textContent).toContain('中文')
      expect(wrapper.emitted('search')).toBeUndefined()
    }
  })

  it.each([false, true])('ignores a 229 Enter after compositionend (wait for Vue update: %s)', async (wait) => {
    const options = [{ value: 'one', label: 'One' }, { value: 'two', label: '中文' }]
    const wrapper = mount(Select, {
      attachTo: document.body,
      props: { modelValue: 'one', searchable: true, options },
      global: { plugins: selectPlugins() }
    })
    const trigger = wrapper.get('button')
    await trigger.trigger('click')
    await nextTick()
    const field = document.querySelector<HTMLInputElement>('.select-search-input')!
    field.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
    field.value = '中'
    field.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true }))
    if (wait) await nextTick()
    const confirmCandidate = new KeyboardEvent('keydown', {
      key: 'Enter', keyCode: 229, isComposing: false, bubbles: true, cancelable: true
    })
    field.dispatchEvent(confirmCandidate)
    await nextTick()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(wrapper.emitted('change')).toBeUndefined()
    expect(confirmCandidate.defaultPrevented).toBe(false)
    expect(trigger.attributes('aria-expanded')).toBe('true')
    expect(document.activeElement).toBe(field)

    field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }))
    await nextTick()
    expect(wrapper.emitted('update:modelValue')).toEqual([['two']])
    expect(wrapper.emitted('change')).toEqual([['two', options[1]]])
    expect(document.activeElement).toBe(trigger.element)
  })

  it('commits once on a change fallback, then accepts external search resets', async () => {
    vi.useFakeTimers()
    const wrapper = mount(SearchInput, { props: { modelValue: '' } })
    const field = wrapper.get('input')
    await field.trigger('compositionstart')
    field.element.value = 'zhong'
    await field.trigger('input')
    await wrapper.setProps({ modelValue: 'previous' })
    expect(field.element.value).toBe('zhong')
    field.element.value = '中'
    await field.trigger('change')
    await field.trigger('compositionend')
    await field.trigger('input')
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.emitted('update:modelValue')).toEqual([['中']])
    expect(wrapper.emitted('search')).toEqual([['中']])
    await wrapper.setProps({ modelValue: '' })
    expect(field.element.value).toBe('')
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.emitted('search')).toHaveLength(1)
  })

  it('ignores an unflagged Enter during composition and discards the draft when disabled', async () => {
    vi.useFakeTimers()
    const wrapper = mount(Select, {
      attachTo: document.body,
      props: { remote: true, modelValue: null, options: [{ value: 0, label: 'Zero' }] },
      global: { plugins: selectPlugins() }
    })
    const trigger = wrapper.get('button')
    await trigger.trigger('click')
    await nextTick()
    const field = new DOMWrapper(document.querySelector<HTMLInputElement>('.select-search-input')!)
    await field.trigger('compositionstart')
    field.element.value = 'ling'
    await field.trigger('input')
    await field.trigger('keydown', { key: 'Enter', isComposing: false })
    expect(trigger.attributes('aria-expanded')).toBe('true')
    expect(wrapper.emitted('change')).toBeUndefined()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()

    await wrapper.setProps({ disabled: true })
    expect(trigger.attributes('aria-expanded')).toBe('false')
    field.element.value = '零'
    await field.trigger('compositionend')
    await field.trigger('input')
    await vi.advanceTimersByTimeAsync(400)
    expect(wrapper.emitted('search')).toBeUndefined()
    await wrapper.setProps({ disabled: false })
    await trigger.trigger('click')
    await nextTick()
    const reopened = document.querySelector<HTMLInputElement>('.select-search-input')!
    expect(reopened.value).toBe('')
    reopened.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
    expect(wrapper.emitted('update:modelValue')).toEqual([[0]])
  })

  it('preserves custom keys, false values, option slots, clear and focus return', async () => {
    const options = [{ code: false, title: 'Off' }, { code: 0, title: 'Zero' }]
    const wrapper = mount(Select, {
      attachTo: document.body,
      props: { modelValue: false, options, clearable: true, valueKey: 'code', labelKey: 'title' },
      slots: {
        selected: '<template #selected="{ option }">Current {{ option.title }}</template>',
        option: '<template #option="{ option, selected }">{{ option.title }} {{ selected }}</template>'
      },
      global: { plugins: selectPlugins() }
    })
    const button = wrapper.get('.select-trigger')
    expect(button.text()).toContain('Current Off')
    await wrapper.get('.select-clear').trigger('click')
    expect(wrapper.emitted('change')).toEqual([[null, null]])
    expect(button.attributes('aria-expanded')).toBe('false')
    await button.trigger('click')
    const items = document.querySelectorAll<HTMLElement>('[role="option"]')
    expect(items[0].textContent).toBe('Off true')
    expect(items[1].textContent).toBe('Zero false')
    items[1].click()
    await nextTick()
    expect(wrapper.emitted('update:modelValue')).toEqual([[null], [0]])
    expect(wrapper.emitted('change')?.[1]).toEqual([0, options[1]])
    expect(document.activeElement).toBe(button.element)
  })
})
