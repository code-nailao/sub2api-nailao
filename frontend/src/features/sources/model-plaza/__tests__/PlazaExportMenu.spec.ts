import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import PlazaExportMenu from '../PlazaExportMenu.vue'
import { plazaRouter } from './plazaRouter'
import { buildPlazaRows } from '../plazaDisplay'
import type { ModelPlazaGroup } from '@/api/modelPlaza'

const downloads = vi.hoisted(() => ({ csv: vi.fn(), text: vi.fn() }))
vi.mock('../plazaExport', async importOriginal => ({
  ...await importOriginal<typeof import('../plazaExport')>(),
  downloadCsv: downloads.csv,
  downloadText: downloads.text
}))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))

function group(id: number): ModelPlazaGroup {
  return {
    id, name: `Group ${id}`, description: '', platform: 'openai', subscription_type: 'standard',
    rate_multiplier: 1, peak_rate_enabled: false, peak_start: '', peak_end: '', peak_rate_multiplier: 1,
    is_exclusive: false, image_rate_independent: false, image_rate_multiplier: 1,
    video_rate_independent: false, video_rate_multiplier: 1, long_context_pricing_enabled: true,
    models: [{ name: `model-${id}`, platform: 'openai', pricing: null, official_pricing: null }]
  }
}

describe('PlazaExportMenu', () => {
  it('supports keyboard navigation, restores focus on dismissal, and closes on outside interaction', async () => {
    const wrapper = mount(PlazaExportMenu, {
      attachTo: document.body,
      props: { rows: [], allRows: [], filenameScope: 'view' },
      global: { plugins: [plazaRouter()], stubs: { Icon: true } }
    })
    const details = wrapper.get<HTMLDetailsElement>('details')
    const summary = wrapper.get('summary')
    const actions = wrapper.findAll('button')
    await summary.trigger('keydown', { key: 'ArrowDown' })
    await details.trigger('toggle')
    expect(details.element.open).toBe(true)
    expect(document.activeElement).toBe(actions[0].element)
    await actions[0].trigger('keydown', { key: 'ArrowUp' })
    expect(document.activeElement).toBe(actions[4].element)
    await actions[4].trigger('keydown', { key: 'Escape' })
    expect(details.element.open).toBe(false)
    expect(document.activeElement).toBe(summary.element)
    await summary.trigger('keydown', { key: 'ArrowDown' })
    await details.trigger('toggle')
    document.body.click()
    expect(details.element.open).toBe(false)
    await summary.trigger('keydown', { key: 'ArrowDown' })
    await actions[0].trigger('click')
    expect(details.element.open).toBe(false)
    expect(document.activeElement).toBe(summary.element)
    wrapper.unmount()
  })

  it('keeps current CSV filtered while full CSV, Markdown and JSON include every authorized group', async () => {
    downloads.csv.mockClear()
    downloads.text.mockClear()
    const groups = [group(1), group(2)]
    const response = { description: '', groups }
    const wrapper = mount(PlazaExportMenu, {
      props: { rows: buildPlazaRows(groups.slice(0, 1), 'all'), allRows: buildPlazaRows(groups, 'all'), response,
        filenameScope: 'one/group', toolRows: [], allToolRows: [] },
      global: { plugins: [plazaRouter()], stubs: { Icon: true } }
    })
    const buttons = wrapper.findAll('button')
    await buttons[0].trigger('click')
    expect(downloads.csv.mock.calls[0][0]).toContain('one-group')
    expect(downloads.csv.mock.calls[0][1]).toContain('model-1')
    expect(downloads.csv.mock.calls[0][1]).not.toContain('model-2')
    await buttons[1].trigger('click')
    expect(downloads.csv.mock.calls[1][1]).toContain('model-2')
    await buttons[2].trigger('click')
    expect(downloads.text.mock.calls[0][0]).toMatch(/\.md$/)
    expect(downloads.text.mock.calls[0][1]).toContain('Group 2')
    await buttons[3].trigger('click')
    expect(downloads.text.mock.calls[1][0]).toMatch(/\.json$/)
    const data = JSON.parse(downloads.text.mock.calls[1][1])
    expect(data.groups.map((g: ModelPlazaGroup) => g.id)).toEqual([1, 2])
    expect(data.groups.some((g: ModelPlazaGroup) => g.id === 999)).toBe(false)
    expect(wrapper.get('details').element.open).toBe(false)
    wrapper.unmount()
  })
})
