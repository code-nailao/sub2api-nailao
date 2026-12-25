import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it } from 'vitest'
import AutomationScopeSelect from './AutomationScopeSelect.vue'

it('keeps the list stable, respects limits and allows removing obsolete IDs', async () => {
  const view = mount(AutomationScopeSelect, {
    attachTo: document.body,
    props: {
      title: 'Groups', options: [{ id: 1, name: 'North' }, { id: 2, name: 'South' }],
      limit: 2, modelValue: [99],
      'onUpdate:modelValue': (modelValue: number[]) => { void view.setProps({ modelValue }) }
    },
    global: { plugins: [createI18n({ legacy: false, locale: 'en' })] }
  })
  try {
    const trigger = view.get('button')
    expect(trigger.text()).toContain('#99')
    await trigger.trigger('click')
    await flushPromises()
    const rows = () => Array.from(document.querySelectorAll<HTMLButtonElement>('[role=checkbox]'))
    const [first, second, legacy] = rows()
    first.focus()
    first.click()
    await flushPromises()
    expect(document.activeElement).toBe(first)
    expect(second.getAttribute('aria-disabled')).toBe('true')
    second.click()
    await flushPromises()
    expect(view.props('modelValue')).toEqual([99, 1])
    legacy.click()
    await flushPromises()
    expect(rows()[2]).toBe(legacy)
    expect(view.props('modelValue')).toEqual([1])
    const search = document.querySelector<HTMLInputElement>('input[type=search]')!
    const list = document.querySelector<HTMLElement>('[role=group]')!
    const height = list.style.height
    expect(height).toBe('8rem')
    search.focus()
    search.value = 'missing'
    search.dispatchEvent(new Event('input'))
    await flushPromises()
    expect(rows()).toHaveLength(0)
    expect(list.style.height).toBe(height)
    expect(document.activeElement).toBe(search)
    document.querySelector<HTMLButtonElement>('input[type=search] + button')!.click()
    await flushPromises()
    expect(view.props('modelValue')).toEqual([])
    await view.setProps({ disabled: true })
    expect(trigger.attributes('disabled')).toBeDefined()
    expect(trigger.attributes('aria-expanded')).toBe('false')
  } finally {
    view.unmount()
  }
})

it('leaves IME confirmation alone and consumes ordinary Enter to select one match', async () => {
  const view = mount(AutomationScopeSelect, {
    attachTo: document.body,
    props: { title: '分组', options: [{ id: 1, name: '北' }, { id: 2, name: '南' }], limit: 2, modelValue: [] },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh' })] }
  })
  try {
    await view.get('button').trigger('click')
    await flushPromises()
    const search = document.querySelector<HTMLInputElement>('input[type=search]')!
    search.value = '南'
    search.dispatchEvent(new Event('input'))
    await flushPromises()
    const enter = (init: KeyboardEventInit) => search.dispatchEvent(new KeyboardEvent('keydown', {
      key: 'Enter', bubbles: true, cancelable: true, ...init
    }))
    expect(enter({ isComposing: true })).toBe(true)
    expect(enter({ keyCode: 229 })).toBe(true)
    expect(view.emitted('update:modelValue')).toBeUndefined()
    expect(enter({})).toBe(false)
    expect(enter({ repeat: true })).toBe(false)
    expect(view.emitted('update:modelValue')).toEqual([[[2]]])
  } finally {
    view.unmount()
  }
})
