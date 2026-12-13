import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import ConsoleCornerRadius from './ConsoleCornerRadius.vue'
import {
  DEFAULT_CONSOLE_CORNER_RADIUS,
  MAX_CONSOLE_CORNER_RADIUS,
  normalizeConsoleCornerRadius,
} from './cornerRadius'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('console corner radius contract', () => {
  it('preserves every integer from square corners to the maximum', () => {
    expect(DEFAULT_CONSOLE_CORNER_RADIUS).toBe(8)
    expect(MAX_CONSOLE_CORNER_RADIUS).toBe(16)
    for (let radius = 0; radius <= 16; radius++) {
      expect(normalizeConsoleCornerRadius(radius)).toBe(radius)
    }
  })

  it('defaults missing or malformed settings to 8 without coercion', () => {
    for (const value of [undefined, null, '', '0', false, [], {}, -1, 1.5, 17, NaN, Infinity]) {
      expect(normalizeConsoleCornerRadius(value)).toBe(8)
    }
  })
})

describe('ConsoleCornerRadius', () => {
  it('embeds just the controls and keeps the radius-only reset available', async () => {
    const wrapper = mount(ConsoleCornerRadius, { props: { embedded: true, modelValue: 16 } })
    expect(wrapper.classes()).not.toContain('card')
    expect(wrapper.find('[data-test="radius-preview-card"]').exists()).toBe(false)
    const slider = wrapper.get<HTMLInputElement>('input[type="range"]')
    const number = wrapper.get<HTMLInputElement>('input[type="number"]')
    expect(slider.attributes('aria-labelledby')).toBe(wrapper.get('h3').attributes('id'))
    expect(slider.attributes('aria-describedby')).toBe(wrapper.get('p').attributes('id'))
    await number.setValue('17')
    await number.trigger('blur')
    expect(number.element.value).toBe('16')
    await wrapper.get('button').trigger('click')
    expect(slider.element.value).toBe('8')
    expect(wrapper.emitted('update:modelValue')).toEqual([[8]])
    wrapper.unmount()
  })

  it('syncs both controls and the local preview, leaving circles and the page unchanged', async () => {
    const rootStyle = document.documentElement.getAttribute('style')
    const bodyStyle = document.body.getAttribute('style')
    const wrapper = mount(ConsoleCornerRadius)
    const slider = wrapper.get<HTMLInputElement>('input[type="range"]')
    const number = wrapper.get<HTMLInputElement>('input[type="number"]')
    const card = wrapper.get<HTMLElement>('[data-test="radius-preview-card"]')
    const button = wrapper.get<HTMLElement>('[data-test="radius-preview-button"]')
    const reset = wrapper.get<HTMLButtonElement>('button')

    for (const field of [slider, number]) {
      expect(field.attributes()).toMatchObject({ min: '0', max: '16', step: '1' })
      expect(field.element.value).toBe('8')
    }
    expect(reset.element.type).toBe('button')
    expect(reset.element.disabled).toBe(true)
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()

    await slider.setValue('0')
    expect(number.element.value).toBe('0')
    expect(card.element.style.borderRadius).toBe('0px')
    expect(button.element.style.borderRadius).toBe('0px')
    expect(card.findAll('.rounded-full')).toHaveLength(2)
    expect(card.findAll('.rounded-full[style]')).toHaveLength(0)

    await number.setValue('10')
    expect(slider.element.value).toBe('10')
    expect(card.element.style.borderRadius).toBe('10px')
    expect(button.element.style.borderRadius).toBe('9px')
    await slider.setValue('16')
    expect(button.element.style.borderRadius).toBe('14px')
    expect(wrapper.attributes('style')).toBeUndefined()
    expect(document.documentElement.getAttribute('style')).toBe(rootStyle)
    expect(document.body.getAttribute('style')).toBe(bodyStyle)

    await reset.trigger('click')
    expect(slider.element.value).toBe('8')
    expect(number.element.value).toBe('8')
    expect(button.element.style.borderRadius).toBe('7px')
    expect(wrapper.emitted('update:modelValue')).toEqual([[0], [10], [16], [8]])
    wrapper.unmount()
  })

  it('restores the last valid number on blur or Enter and follows external updates', async () => {
    const wrapper = mount(ConsoleCornerRadius, { props: { modelValue: 0 } })
    const number = wrapper.get<HTMLInputElement>('input[type="number"]')
    const slider = wrapper.get<HTMLInputElement>('input[type="range"]')
    expect(number.element.value).toBe('0')
    await wrapper.setProps({ modelValue: 12 })
    for (const value of ['', '-1', '3.5', '17']) {
      await number.setValue(value)
      expect(slider.element.value).toBe('12')
      await number.trigger('blur')
      expect(number.element.value).toBe('12')
    }
    await number.setValue('')
    await number.trigger('keydown', { key: 'Enter' })
    expect(number.element.value).toBe('12')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    wrapper.unmount()
  })
})
