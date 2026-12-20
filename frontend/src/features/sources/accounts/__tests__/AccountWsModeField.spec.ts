import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/admin/accounts'
import zh from '@/i18n/locales/zh/admin/accounts'
import AccountWsModeField from '../AccountWsModeField.vue'

enableAutoUnmount(afterEach)

const messages = { en: { admin: en }, zh: { admin: zh } }

function mountField(mode: 'create' | 'edit', locale: 'en' | 'zh') {
  return mount(AccountWsModeField, {
    attachTo: document.body,
    props: { mode, modelValue: 'off' },
    global: { plugins: [createI18n({ legacy: false, locale, messages })] }
  })
}

async function press(key: string) {
  document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }))
  await flushPromises()
}

describe('AccountWsModeField', () => {
  it('stacks the select by default and allows the long configuration name to wrap', () => {
    const field = mountField('create', 'en')
    expect(field.classes()).toContain('grid-cols-1')
    expect(field.classes()).toContain('sm:grid-cols-[minmax(0,1fr)_16rem]')
    expect(field.get('label').element.parentElement?.classList.contains('[overflow-wrap:anywhere]')).toBe(true)
    expect(field.get('[data-testid="create-openai-ws-mode-select"]').classes()).toContain('min-w-0')
  })

  it.each(['zh', 'en'] as const)('keeps the %s label, description and current mode hint together', async locale => {
    const field = mountField('edit', locale)
    const copy = messages[locale].admin.accounts.openai
    const trigger = field.get('button')
    expect(field.get('label').attributes('for')).toBe(trigger.attributes('id'))
    expect(trigger.attributes('aria-label')).toBe(copy.wsMode)
    const description = field.get(`#${trigger.attributes('aria-describedby')}`)
    expect(description.text()).toBe(copy.wsModeDesc)
    for (const [modelValue, label, hint] of [
      ['ctx_pool', copy.wsModeCtxPool, copy.wsModeCtxPoolHint],
      ['passthrough', copy.wsModePassthrough, copy.wsModePassthroughHint],
      ['http_bridge', copy.wsModeHttpBridge, copy.wsModeHttpBridgeHint],
      ['off', copy.wsModeOff, '']
    ] as const) {
      await field.setProps({ modelValue })
      expect(trigger.text()).toBe(label)
      expect(description.text()).toBe(copy.wsModeDesc + hint)
    }
  })

  it('selects with the keyboard and restores focus without changing the value on Escape', async () => {
    const field = mountField('create', 'en')
    const trigger = field.get('button')
    const copy = en.accounts.openai
    trigger.element.focus()
    await press('ArrowDown')
    const list = document.getElementById(trigger.attributes('aria-controls'))
    expect(document.activeElement).toBe(list)
    expect([...list!.querySelectorAll('[role="option"]')].map(option => option.textContent?.trim()))
      .toEqual([copy.wsModeOff, copy.wsModeCtxPool, copy.wsModePassthrough, copy.wsModeHttpBridge])
    await press('ArrowUp')
    await press('Escape')
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger.element)
    expect(field.emitted('update:modelValue')).toBeUndefined()

    await press('ArrowDown')
    await press('ArrowDown')
    await press('Enter')
    expect(field.emitted('update:modelValue')).toEqual([['ctx_pool']])
    expect(document.activeElement).toBe(trigger.element)
    expect(trigger.attributes('aria-expanded')).toBe('false')
  })
})
