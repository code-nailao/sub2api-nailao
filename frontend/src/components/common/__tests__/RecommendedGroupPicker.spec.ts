import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import RecommendedGroupPicker from '../RecommendedGroupPicker.vue'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const groups = [
  { id: 3, name: 'Third', platform: 'anthropic', sort_order: 5 },
  { id: 1, name: 'First', platform: 'openai', sort_order: 1 },
  { id: 2, name: 'Second', platform: 'openai', sort_order: 1 }
] as any

const mountPicker = (modelValue: number[] = []) =>
  mount(RecommendedGroupPicker, {
    props: { modelValue, groups },
    global: { stubs: { GroupBadge: { props: ['name'], template: '<span data-badge>{{ name }}</span>' }, Icon: true } }
  })

describe('RecommendedGroupPicker', () => {
  it('lists groups in group-management order with their position', () => {
    const wrapper = mountPicker()
    expect(wrapper.findAll('[data-badge]').map((node) => node.text())).toEqual(['First', 'Second', 'Third'])
    expect(wrapper.findAll('span.tabular-nums').map((node) => node.text())).toEqual(['1', '2', '3'])
  })

  it('keeps several quick ticks even before the parent passes the value back', async () => {
    const wrapper = mountPicker()
    const boxes = wrapper.findAll('input[type="checkbox"]')
    await boxes[0].setValue(true)
    await boxes[1].setValue(true)
    const emitted = wrapper.emitted('update:modelValue') as number[][][]
    expect(emitted[emitted.length - 1][0]).toEqual([1, 2])
  })

  it('reflects the incoming value and filters by search text', async () => {
    const wrapper = mountPicker([2])
    const boxes = wrapper.findAll('input[type="checkbox"]')
    expect((boxes[1].element as HTMLInputElement).checked).toBe(true)
    await wrapper.find('input[type="text"]').setValue('thi')
    expect(wrapper.findAll('[data-badge]').map((node) => node.text())).toEqual(['Third'])
  })
})
