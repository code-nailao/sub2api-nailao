import { defineComponent, nextTick, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import DeepSeekToolsFields from '../DeepSeekToolsFields.vue'
import type { DeepSeekToolsConfig } from '@/types'
import { defaultDeepSeekTools } from '@/utils/deepseekTools'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/accounts', () => ({ list: vi.fn(async (page: number) => ({ items: [{ id: page, name: `Tool account ${page}` }], total: 2 })) }))

function fixture(initial = defaultDeepSeekTools()) {
  const config = ref<DeepSeekToolsConfig>({ ...initial })
  const eligible = ref(true)
  const host = defineComponent({
    components: { DeepSeekToolsFields },
    setup: () => ({ config, eligible }),
    template: '<DeepSeekToolsFields v-model="config" :eligible="eligible" />'
  })
  return { wrapper: mount(host), config, eligible }
}

describe('DeepSeek group tool settings', () => {
  it('offers independent tools without implicit chat injection and respects existing overrides', async () => {
    for (const initial of [defaultDeepSeekTools(), { ...defaultDeepSeekTools(), auto_inject: true }]) {
      const { wrapper, config } = fixture(initial)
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
  it('loads supplier account pages without writing a second set of prices', async () => {
    const { wrapper, config } = fixture()
    await wrapper.find('input[type=checkbox]').setValue(true)
    await flushPromises()
    expect(config.value.fetch_price_per_1k).toBeNull()
    expect(wrapper.findAll('input[type=number]')).toHaveLength(0)
    expect(wrapper.findAll('option')).toHaveLength(3)
    await wrapper.find('select').setValue('2')
    expect(config.value.account_id).toBe(2)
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
