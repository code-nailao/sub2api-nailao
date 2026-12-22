import { defineComponent, nextTick, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import DeepSeekToolsFields from '../DeepSeekToolsFields.vue'
import type { DeepSeekToolsConfig } from '@/types'
import { defaultDeepSeekTools } from '@/utils/deepseekTools'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/accounts', () => ({ list: vi.fn(async (page: number) => ({ items: [{ id: page, name: `Tool account ${page}` }], total: 2 })) }))

function fixture(searchPrice: number | null = null, fetchPrice: number | null = null, initial = defaultDeepSeekTools()) {
  const config = ref<DeepSeekToolsConfig>({ ...initial, fetch_price_per_1k: fetchPrice })
  const search = ref(searchPrice)
  const eligible = ref(true)
  const host = defineComponent({
    components: { DeepSeekToolsFields },
    setup: () => ({ config, search, eligible }),
    template: '<DeepSeekToolsFields v-model="config" v-model:search-price="search" :eligible="eligible" />'
  })
  return { wrapper: mount(host), config, search, eligible }
}

describe('DeepSeek group tool settings', () => {
  it('offers independent tools without implicit chat injection and respects existing overrides', async () => {
    for (const initial of [defaultDeepSeekTools(), { ...defaultDeepSeekTools(), auto_inject: true }]) {
      const { wrapper, config } = fixture(null, null, initial)
      await wrapper.get('input[type=checkbox]').setValue(true)
      await flushPromises()
      const toggle = wrapper.get('[role=switch]')
      expect(config.value.auto_inject).toBe(initial.auto_inject)
      expect(toggle.attributes('aria-checked')).toBe(String(initial.auto_inject))
      expect(wrapper.text()).toContain('deepseekTools.autoHint')
      await toggle.trigger('click')
      expect(config.value.auto_inject).toBe(!initial.auto_inject)
      expect(config.value.enabled).toBe(true)
      wrapper.unmount()
    }
  })
  it('initializes both missing prices to 0.006 per call and loads account pages', async () => {
    const { wrapper, config, search } = fixture()
    await wrapper.find('input[type=checkbox]').setValue(true)
    await flushPromises()
    expect(search.value).toBe(6)
    expect(config.value.fetch_price_per_1k).toBe(6)
    expect(wrapper.findAll('input[type=number]').map(el => (el.element as HTMLInputElement).value)).toEqual(['0.006', '0.006', '', '', ''])
    expect(wrapper.findAll('option')).toHaveLength(3)
    await wrapper.find('select').setValue('2')
    expect(config.value.account_id).toBe(2)
    wrapper.unmount()
  })
  it('preserves explicitly free prices and converts edits to per-thousand units', async () => {
    const { wrapper, config, search } = fixture(0, 0)
    await wrapper.find('input[type=checkbox]').setValue(true)
    expect(search.value).toBe(0)
    expect(config.value.fetch_price_per_1k).toBe(0)
    await wrapper.findAll('input[type=number]')[1].setValue('0.007')
    expect(config.value.fetch_price_per_1k).toBe(7)
    wrapper.unmount()
  })
  it('offers a standalone tool only once it has a price, and keeps 0 as free', async () => {
    const { wrapper, config } = fixture(6, 6)
    await wrapper.find('input[type=checkbox]').setValue(true)
    const [ocr, asr, tts] = wrapper.findAll('input[type=number]').slice(2)
    expect(config.value.ocr_price_per_1k_pages ?? null).toBe(null)
    await ocr.setValue('3')
    await asr.setValue('0')
    await tts.setValue('1.5')
    expect(config.value.ocr_price_per_1k_pages).toBe(3)
    expect(config.value.asr_price_per_hour).toBe(0)
    expect(config.value.tts_price_per_10k_chars).toBe(1.5)
    await ocr.setValue('')
    expect(config.value.ocr_price_per_1k_pages).toBe(null)
    expect(config.value.fetch_price_per_1k).toBe(6)
    wrapper.unmount()
  })
  it('keeps fractional prices valid and preserves the API values when reopening', async () => {
    const first = fixture()
    await first.wrapper.find('input[type=checkbox]').setValue(true)
    const inputs = first.wrapper.findAll('input[type=number]')
    const values = ['0.0017', '0.0019', '0.4567', '0.321', '0.7654']
    for (const [index, value] of values.entries()) {
      await inputs[index].setValue(value)
      const input = inputs[index].element as HTMLInputElement
      expect(input.validity.stepMismatch).toBe(false)
      expect(input.checkValidity()).toBe(true)
      expect(input.value).toBe(value)
    }
    const saved = JSON.parse(JSON.stringify({ search: first.search.value, config: first.config.value }))
    expect(saved.search).toBe(1.7)
    expect(saved.config.fetch_price_per_1k).toBe(1.9)
    expect(saved.config.ocr_price_per_1k_pages).toBe(0.4567)
    expect(saved.config.asr_price_per_hour).toBe(0.321)
    expect(saved.config.tts_price_per_10k_chars).toBe(0.7654)
    first.wrapper.unmount()

    const reopened = fixture(saved.search, saved.config.fetch_price_per_1k)
    reopened.config.value = saved.config
    await nextTick()
    expect(reopened.wrapper.findAll('input[type=number]').map(el => (el.element as HTMLInputElement).value)).toEqual(values)
    reopened.wrapper.unmount()
  })
  it('retains nonnegative validation, required web prices and optional empty media prices', async () => {
    const { wrapper, config, search } = fixture()
    await wrapper.find('input[type=checkbox]').setValue(true)
    const inputs = wrapper.findAll('input[type=number]')
    for (const field of inputs) {
      await field.setValue('-0.0001')
      expect((field.element as HTMLInputElement).validity.rangeUnderflow).toBe(true)
      await field.setValue('0')
      expect((field.element as HTMLInputElement).checkValidity()).toBe(true)
    }
    expect(search.value).toBe(0)
    expect(config.value.fetch_price_per_1k).toBe(0)
    for (const [index, field] of inputs.entries()) {
      await field.setValue('')
      expect((field.element as HTMLInputElement).checkValidity()).toBe(index >= 2)
    }
    expect(search.value).toBe(null)
    expect(config.value.fetch_price_per_1k).toBe(null)
    expect(config.value.ocr_price_per_1k_pages).toBe(null)
    expect(config.value.asr_price_per_hour).toBe(null)
    expect(config.value.tts_price_per_10k_chars).toBe(null)
    wrapper.unmount()
  })
  it('disables tool policy when the group stops using standard billing', async () => {
    const { wrapper, config, eligible } = fixture()
    await wrapper.find('input[type=checkbox]').setValue(true)
    eligible.value = false
    await nextTick()
    expect(config.value.enabled).toBe(false)
    expect((wrapper.find('input[type=checkbox]').element as HTMLInputElement).disabled).toBe(true)
    wrapper.unmount()
  })
})
