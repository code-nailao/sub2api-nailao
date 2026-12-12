import { mount } from '@vue/test-utils'
import { h } from 'vue'
import { describe, expect, it } from 'vitest'
import MetricCell from './MetricCell.vue'
import MetricGrid from './MetricGrid.vue'

describe('MetricGrid', () => {
  it.each([3, 4, 5] as const)('reserves %i cells before showing data without remounting the grid', async columns => {
    const wrapper = mount(MetricGrid, {
      props: { columns, loading: true },
      slots: { default: () => Array.from({ length: columns }, (_, i) => h(MetricCell, { label: `Metric ${i}`, value: i })) },
    })
    const grid = wrapper.get('.metric-cells').element
    expect(wrapper.attributes('aria-busy')).toBe('true')
    expect(wrapper.findAll('.metric-cell[aria-hidden="true"]')).toHaveLength(columns)
    expect(wrapper.text()).toBe('')
    await wrapper.setProps({ loading: false })
    expect(wrapper.get('.metric-cells').element).toBe(grid)
    expect(wrapper.findAll('.metric-cell')).toHaveLength(columns)
    expect(wrapper.get('.metric-value').text()).toBe('0')
    expect(wrapper.attributes('aria-busy')).toBe('false')
  })

  it('keeps the simple dashboard at seven cells during a failed initial load', async () => {
    const wrapper = mount(MetricGrid, { props: { count: 7, loading: true } })
    expect(wrapper.findAll('.metric-cell')).toHaveLength(7)
    await wrapper.setProps({ failed: true })
    expect(wrapper.attributes('aria-hidden')).toBe('true')
    expect(wrapper.attributes('aria-busy')).toBe('false')
    expect(wrapper.findAll('.metric-cell')).toHaveLength(7)
  })
})
