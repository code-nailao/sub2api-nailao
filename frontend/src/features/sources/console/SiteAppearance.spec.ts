import { defineComponent, nextTick, reactive } from 'vue'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import { palettes, variablesFor } from '../../../../../extensions/sources-brand/tokens.mjs'
import { spyOnStorage } from '../__tests__/storageSpy'
import SiteAppearance from './SiteAppearance.vue'

const preview = '[data-test="site-appearance-preview"]'
const reset = '[data-test="site-appearance-reset"]'
const defaults = { color: 'tide-blue', neutral: 'auto', mode: 'system', customizable: true, radius: 8 }
const createLocale = () => createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
})

describe('SiteAppearance', () => {
  it('shows the default draft without emitting changes and localizes the controls in both languages', async () => {
    const i18n = createLocale()
    const wrapper = mount(SiteAppearance, { global: { plugins: [i18n] } })
    expect(wrapper.props()).toMatchObject(defaults)
    expect(wrapper.get('h2').text()).toBe('站点外观')
    expect(wrapper.get('input[value="tide-blue"]:checked').attributes('aria-label')).toBe('潮汐蓝')
    expect(wrapper.get('input[value="system"]:checked').element.closest('label')?.textContent).toContain('跟随系统')
    expect(wrapper.get('[role="switch"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.text()).toContain('管理员仍可自选')
    expect(wrapper.get<HTMLInputElement>('input[type="number"]').element.value).toBe('8')
    expect(wrapper.get<HTMLButtonElement>(reset).element.disabled).toBe(true)
    expect(wrapper.findAll('[data-test="theme-presets"] input')).toHaveLength(5)
    expect(wrapper.findAll('[data-test="theme-neutrals"] input')).toHaveLength(6)
    expect(wrapper.get('[data-test="theme-presets"] input:checked').attributes('value')).toBe('preset-sources')
    expect(wrapper.get('[data-test="theme-neutrals"] input:checked').attributes('value')).toBe('auto')
    expect(wrapper.findAll('button').every(button => button.element.type === 'button')).toBe(true)
    expect(wrapper.findAll('[data-test="radius-preview-card"]')).toHaveLength(1)
    for (const key of Object.keys(defaults)) expect(wrapper.emitted(`update:${key}`)).toBeUndefined()

    i18n.global.locale.value = 'en'
    await nextTick()
    expect(wrapper.get('h2').text()).toBe('Site appearance')
    expect(wrapper.text()).toContain('Admins can still choose their own')
    for (const option of palettes) {
      expect(wrapper.get(`input[value="${option.key}"]`).attributes('aria-label')).toBe(option.name)
    }
  })

  it('previews all shared palettes and their button contrast without touching the page or stored preferences', async () => {
    localStorage.setItem('theme-color', 'ink')
    localStorage.setItem('theme', 'dark')
    const reads = spyOnStorage('getItem')
    const writes = spyOnStorage('setItem')
    const pageState = () => [document.documentElement.className, document.documentElement.dataset.themeColor,
      document.documentElement.style.cssText, document.body.style.cssText]
    const before = pageState()
    const wrapper = mount(SiteAppearance, { global: { plugins: [createLocale()] } })
    const sample = wrapper.get<HTMLElement>(preview)
    expect(palettes).toHaveLength(10)
    for (const option of palettes) {
      await wrapper.get(`input[value="${option.key}"]`).setValue()
      expect(sample.attributes('data-theme-color')).toBe(option.key)
      const tokens = variablesFor(option.key)
      for (const name of ['--color-primary-500', '--sources-button-from', '--sources-button-foreground']) {
        expect(sample.element.style.getPropertyValue(name)).toBe(tokens[name])
      }
      expect(pageState()).toEqual(before)
    }
    await wrapper.get('input[value="light"]').setValue()
    await wrapper.get('input[type="range"]').setValue('0')
    await wrapper.get('[role="switch"]').trigger('click')
    expect(pageState()).toEqual(before)
    await wrapper.get(reset).trigger('click')
    expect(sample.attributes('data-theme-color')).toBe('tide-blue')
    expect(pageState()).toEqual(before)
    expect(reads).not.toHaveBeenCalled()
    expect(writes).not.toHaveBeenCalled()
    expect(localStorage.getItem('theme-color')).toBe('ink')
    expect(localStorage.getItem('theme')).toBe('dark')
  })

  it('binds the appearance fields, keeps both resets local to the form, and follows loaded settings', async () => {
    const form = reactive({ ...defaults })
    const save = vi.fn()
    const host = mount(defineComponent({
      components: { SiteAppearance },
      setup: () => ({ form, save }),
      template: `<form @submit.prevent="save"><SiteAppearance v-model:color="form.color" v-model:neutral="form.neutral" v-model:mode="form.mode"
        v-model:customizable="form.customizable" v-model:radius="form.radius" /></form>`,
    }), { global: { plugins: [createLocale()] } })
    const wrapper = host.getComponent(SiteAppearance)
    const card = wrapper.get<HTMLElement>('[data-test="radius-preview-card"]')
    const button = wrapper.get<HTMLElement>('[data-test="radius-preview-button"]')
    Object.assign(form, { color: 'ink', mode: 'light', customizable: false, radius: 0 })
    await nextTick()
    expect(wrapper.get(preview).attributes()).toMatchObject({ 'data-theme-color': 'ink', 'data-mode': 'light' })
    expect(wrapper.get('[role="switch"]').attributes('aria-checked')).toBe('false')
    expect(card.element.style.borderRadius).toBe('0px')
    expect(button.element.style.borderRadius).toBe('0px')
    await wrapper.get('input[value="teal"]').setValue()
    await wrapper.get('input[value="dark"]').setValue()
    await wrapper.get('input[type="number"]').setValue('16')
    expect(form).toEqual({ color: 'teal', neutral: 'auto', mode: 'dark', customizable: false, radius: 16 })
    expect(card.element.style.borderRadius).toBe('16px')
    expect(button.element.style.borderRadius).toBe('14px')
    await wrapper.get('[data-test="console-corner-radius"] button').trigger('click')
    expect(form).toEqual({ color: 'teal', neutral: 'auto', mode: 'dark', customizable: false, radius: 8 })
    await wrapper.get('input[type="range"]').setValue('0')
    await wrapper.get(reset).trigger('click')
    expect(form).toEqual(defaults)
    expect(button.element.style.borderRadius).toBe('7px')
    expect(wrapper.get<HTMLButtonElement>(reset).element.disabled).toBe(true)
    await wrapper.get('[role="switch"]').trigger('click')
    expect(form).toEqual({ ...defaults, customizable: false })
    expect(wrapper.get<HTMLButtonElement>(reset).element.disabled).toBe(false)
    expect(save).not.toHaveBeenCalled()
  })

  it.each([
    ['sources', 'tide-blue', 'auto', 'fog'],
    ['vercel', 'ink', 'neutral', 'neutral'],
    ['openrouter', 'tide-blue', 'cool', 'cool'],
    ['graphite', 'slate', 'graphite', 'graphite'],
    ['warm', 'warm-natural', 'warm', 'warm'],
  ])('applies %s only to the draft palette and neutrals and recognizes the saved combination', async (key, color, tone, resolved) => {
    const form = reactive({ ...defaults, color: 'orange', neutral: 'fog', mode: 'dark', radius: 0, customizable: false })
    const host = mount(defineComponent({
      components: { SiteAppearance }, setup: () => ({ form }),
      template: `<SiteAppearance v-model:color="form.color" v-model:neutral="form.neutral" v-model:mode="form.mode"
        v-model:customizable="form.customizable" v-model:radius="form.radius" />`,
    }), { global: { plugins: [createLocale()] } })
    const preset = `[data-preset="${key}"] input`
    expect(host.find('[data-preset] input:checked').exists()).toBe(false)
    expect(host.get('[data-test="theme-presets"]').text()).toContain('自定义')
    await host.get(preset).setValue()
    expect(form).toEqual({ color, neutral: tone, mode: 'dark', radius: 0, customizable: false })
    expect(host.get(preview).attributes()).toMatchObject({ 'data-neutral': resolved, 'data-theme-color': color, 'data-mode': 'dark' })
    await host.get('[data-preview-mode="light"]').trigger('click')
    expect(host.get(preview).attributes('data-mode')).toBe('light')
    expect(form.mode).toBe('dark')
    await host.get('input[value="fog"]').setValue()
    expect(host.find('[data-preset] input:checked').exists()).toBe(false)
    expect(form.color).toBe(color)
    form.neutral = tone
    await nextTick()
    expect(host.get<HTMLInputElement>(preset).element.checked).toBe(true)
    await host.get(reset).trigger('click')
    expect(form).toEqual(defaults)
  })

  it('follows OS changes only for system mode and releases the listener on unmount', async () => {
    const media = Object.assign(new EventTarget(), { matches: false })
    const remove = vi.spyOn(media, 'removeEventListener')
    vi.spyOn(window, 'matchMedia').mockReturnValue(media as MediaQueryList)
    const wrapper = mount(SiteAppearance, { global: { plugins: [createLocale()] } })
    const sample = wrapper.get(preview)
    const change = async (matches: boolean) => {
      media.matches = matches
      media.dispatchEvent(Object.assign(new Event('change'), { matches }))
      await nextTick()
    }
    expect(window.matchMedia).toHaveBeenCalledWith('(prefers-color-scheme: dark)')
    expect(sample.attributes('data-mode')).toBe('light')
    await change(true)
    expect(sample.attributes('data-mode')).toBe('dark')
    expect(wrapper.emitted('update:mode')).toBeUndefined()
    await wrapper.get('input[value="dark"]').setValue()
    await change(false)
    expect(sample.attributes('data-mode')).toBe('dark')
    await wrapper.get('input[value="light"]').setValue()
    await change(true)
    expect(sample.attributes('data-mode')).toBe('light')
    await wrapper.get('input[value="system"]').setValue()
    expect(sample.attributes('data-mode')).toBe('dark')
    expect(wrapper.emitted('update:mode')).toEqual([['dark'], ['light'], ['system']])
    remove.mockClear()
    wrapper.unmount()
    expect(remove).toHaveBeenCalledWith('change', expect.any(Function))
  })
})
