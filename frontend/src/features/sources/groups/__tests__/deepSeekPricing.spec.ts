import { mount } from '@vue/test-utils'
import { describe, it, expect, vi } from 'vitest'
import { reactive } from 'vue'
import type { AdminGroup } from '@/types'
import GroupModelPricingFields from '../GroupModelPricingFields.vue'
import { createGroupPricing, groupPricingPayload, validateGroupPricing } from '../groupPricing'

vi.mock('@/api/admin/accounts', () => ({ list: vi.fn(async () => ({ items: [], total: 0 })) }))
const t = (key: string) => key
vi.mock('vue-i18n', async importOriginal => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string, p?: unknown) => key + JSON.stringify(p ?? {}) }) }))

function fixture(group?: AdminGroup) {
  const form = reactive(createGroupPricing(group))
  form.deepseek_tools.enabled = true
  const wrapper = mount(GroupModelPricingFields, {
    props: { platform: 'deepseek', mode: group ? 'edit' : 'create', modelValue: form },
    global: { stubs: { PricingEntryCard: true, Icon: true } }
  })
  const input = (tool: string) => wrapper.get<HTMLInputElement>(`[data-testid="price-${tool}"]`)
  const save = () => JSON.parse(JSON.stringify(groupPricingPayload(form, 'deepseek', !!group, t)))
  return { form, wrapper, input, save }
}

describe('DeepSeek group model prices', () => {
  it('saves unscaled units, distinguishes missing and zero and reopens without rounding', async () => {
    const { form, wrapper, input, save } = fixture()
    form.rate_multiplier = 2
    expect(validateGroupPricing(form, 'deepseek', t)?.message).toBe('deepseekTools.requiredPrices')
    const values = { search: '1.7', fetch: '1.9', ocr: '0', asr: '0.321', tts: '0.7654' }
    for (const [tool, value] of Object.entries(values)) {
      await input(tool).setValue('-1')
      expect(input(tool).element.validity.rangeUnderflow).toBe(true)
      expect(validateGroupPricing(form, 'deepseek', t)).toBeTruthy()
      await input(tool).setValue(value)
      expect(input(tool).element.checkValidity()).toBe(true)
    }
    expect(wrapper.text()).toContain('"price":"3.4"')
    expect(validateGroupPricing(form, 'deepseek', t)).toBeNull()
    const saved = save()
    expect(saved).not.toHaveProperty('toolPrices')
    expect(saved.deepseek_tools.fetch_price_per_1k).toBeNull()
    expect(saved.search_price_per_1k).toBeNull()
    expect(saved.model_pricing.map((p: { tool_price: number }) => p.tool_price)).toEqual([1.7, 1.9, 0, 0.321, 0.7654])
    expect(saved.model_pricing.map((p: { tool_unit: string }) => p.tool_unit)).toEqual(['per_1k_requests', 'per_1k_requests', 'per_1k_pages', 'per_hour', 'per_10k_chars'])
    const reopened = fixture({ ...saved, platform: 'deepseek' })
    for (const [tool, value] of Object.entries(values)) {
      expect(reopened.input(tool).element.value).toBe(value)
      await reopened.input(tool).setValue('')
      expect(reopened.input(tool).element.checkValidity()).toBe(!['search', 'fetch'].includes(tool))
    }
    expect(reopened.save().model_pricing).toEqual([])
    expect(save().model_pricing).toEqual(saved.model_pricing)
  })

  it('keeps legacy fixed prices on edit and converts only on request, preserving model entries', async () => {
    const group = {
      platform: 'deepseek', rate_multiplier: 2, search_price_per_1k: 6,
      deepseek_tools: { enabled: true, auto_inject: true, account_id: 12, fetch_price_per_1k: 4, ocr_price_per_1k_pages: 0 },
      model_pricing: [{ models: ['deepseek-*'], billing_mode: 'token', input_price: 0.000001 }]
    } as AdminGroup
    const { form, wrapper, input, save } = fixture(group)
    expect(input('search').element.readOnly).toBe(true)
    expect(save()).toMatchObject({ search_price_per_1k: 6, deepseek_tools: group.deepseek_tools })
    expect(save().model_pricing).toHaveLength(1)
    await wrapper.get('[data-testid="convert-tools"]').trigger('click')
    expect(input('search').element.value).toBe('3')
    expect(input('ocr').element.value).toBe('0')
    const saved = save()
    expect(saved).toMatchObject({ search_price_per_1k: -1,
      deepseek_tools: { enabled: true, auto_inject: true, account_id: 12, fetch_price_per_1k: null },
      model_pricing: [{ models: ['deepseek-*'], input_price: 0.000001 }, { tool_price: 3 }, { tool_price: 2 }, { tool_price: 0 }]
    })
    form.rate_multiplier = 0.5
    expect(save().model_pricing).toEqual(saved.model_pricing)
    form.model_pricing[0].models = ['DeepSeek-tools-search']
    expect(validateGroupPricing(form, 'deepseek', t)?.message).toBe('deepseekTools.reservedTool')
    expect(group.deepseek_tools?.fetch_price_per_1k).toBe(4)
  })
})
