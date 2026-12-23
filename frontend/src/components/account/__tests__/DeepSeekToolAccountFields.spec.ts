import { defineComponent, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import DeepSeekToolAccountFields from '../DeepSeekToolAccountFields.vue'
import { deepSeekMediaTools, deepSeekToolAccountForm } from '@/utils/deepseekTools'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function fixture() {
  const form = ref(deepSeekToolAccountForm({ deepseek_tools_enabled: true, deepseek_search_cost_per_call: 0.005 }))
  const host = defineComponent({
    components: { DeepSeekToolAccountFields },
    setup: () => ({ form }),
    template: '<DeepSeekToolAccountFields v-model="form" base-url="https://provider.example/v1" />'
  })
  return { wrapper: mount(host), form }
}

describe('DeepSeek tool supplier costs', () => {
  it('accepts precise unit costs without rounding them or changing the zero / empty distinction', async () => {
    const { wrapper, form } = fixture()
    const inputs = wrapper.findAll<HTMLInputElement>('input[type=number]')
    const fields = [
      'deepseek_search_cost_per_call', 'deepseek_fetch_cost_per_call',
      ...deepSeekMediaTools.map(item => item.cost)
    ] as const
    expect(inputs).toHaveLength(fields.length)
    for (const [i, input] of inputs.entries()) {
      for (const value of ['0.00125', '0.1234567891', '0.0000000001', '0']) {
        await input.setValue(value)
        expect(input.element.checkValidity(), fields[i] + ': ' + value).toBe(true)
        expect(deepSeekToolAccountForm(JSON.parse(JSON.stringify(form.value)))[fields[i]]).toBe(Number(value))
      }
      await input.setValue('-0.001')
      expect(input.element.validity.rangeUnderflow).toBe(true)
      await input.setValue('')
      expect(input.element.checkValidity()).toBe(true)
      expect(form.value[fields[i]]).toBeNull()
    }
    wrapper.unmount()
  })

  it('renders saved small prices as plain decimals without rounding invalid values into valid ones', async () => {
    const { wrapper, form } = fixture()
    const input = wrapper.get<HTMLInputElement>('input[type=number]')
    form.value.deepseek_search_cost_per_call = 1e-10
    await wrapper.vm.$nextTick()
    expect(input.element.value).toBe('0.0000000001')
    form.value.deepseek_search_cost_per_call = 0.00000012
    await wrapper.vm.$nextTick()
    expect(input.element.value).toBe('0.00000012')
    await input.setValue('0.00000000009')
    expect(input.element.validity.stepMismatch).toBe(true)
    expect(form.value.deepseek_search_cost_per_call).toBe(9e-11)
    wrapper.unmount()
  })

  it('are optional for all five tools and empty back to null', async () => {
    const { wrapper, form } = fixture()
    const inputs = wrapper.findAll('input[type=number]')
    expect(inputs).toHaveLength(5)
    expect(inputs.every(input => !(input.element as HTMLInputElement).required)).toBe(true)
    await inputs[0].setValue('')
    expect(form.value.deepseek_search_cost_per_call).toBe(null)
    await inputs[3].setValue('0.2')
    expect(form.value.deepseek_asr_cost_per_hour).toBe(0.2)
    expect(wrapper.text()).toContain('deepseekTools.costHint')
    expect(wrapper.text()).toContain('https://provider.example/v1/tools')
    // The native tool switch is gone: tools always run through the gateway.
    expect(wrapper.findAll('input[type=checkbox]')).toHaveLength(1)
    expect(wrapper.text()).not.toContain('nativeHint')
    wrapper.unmount()
  })
})
