import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Editor from '../PlazaReferencePricesEditor.vue'
import { plazaRouter } from './plazaRouter'
import { referencePricesAPI, type ReferencePriceDocument, type ReferencePriceEntry } from '../referencePrices'

vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

const entry: ReferencePriceEntry = {
  platform: 'kimi', model: 'sample-model', currency: 'CNY', input_price: 2e-6,
  output_price: 1e-5, cache_read_price: 2e-7, cache_write_price: null,
  cache_write_1h_price: null, cache_write_12h_price: null, image_input_price: null,
  image_output_price: null, intervals: [], source_url: '', basis: '', verified_at: ''
}
const document = (): ReferencePriceDocument => ({ entries: [{ ...entry }], revision: 'r1' })

async function openEditor() {
  const wrapper = mount(Editor, { global: { plugins: [plazaRouter()], stubs: { Select: true } } })
  wrapper.get<HTMLDetailsElement>('details').element.open = true
  await wrapper.get('details').trigger('toggle')
  await flushPromises()
  return wrapper
}

describe('PlazaReferencePricesEditor', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    vi.spyOn(referencePricesAPI, 'get').mockResolvedValue(document())
    vi.spyOn(referencePricesAPI, 'put').mockImplementation(async payload => ({ ...payload, revision: 'r2' }))
  })

  it('focuses added and remaining models, labels the expanded fields, and makes no implicit saves', async () => {
    const wrapper = mount(Editor, {
      attachTo: window.document.body,
      global: { plugins: [plazaRouter()] }
    })
    const details = wrapper.get<HTMLDetailsElement>('details')
    details.element.open = true
    await details.trigger('toggle')
    await flushPromises()
    await wrapper.get('[data-test="reference-add"]').trigger('click')
    await flushPromises()
    const models = wrapper.findAll('input[id^="reference-model-"]')
    expect(window.document.activeElement).toBe(models[1].element)
    const second = wrapper.findAll('.reference-row')[1]
    const more = second.get('td:last-child button[aria-expanded]')
    await more.trigger('click')
    const extra = wrapper.get(`[id="${more.attributes('aria-controls')}"]`)
    const hint = extra.get('textarea').attributes('aria-describedby')
    expect(extra.get(`[id="${hint}"]`).text()).toContain('intervalsHint')
    await second.get('button[aria-label$=".remove"]').trigger('click')
    await flushPromises()
    expect(window.document.activeElement).toBe(models[0].element)
    expect(wrapper.get<HTMLButtonElement>('[data-test="reference-save"]').element.disabled).toBe(true)
    await details.trigger('toggle')
    expect(referencePricesAPI.get).toHaveBeenCalledOnce()
    expect(referencePricesAPI.put).not.toHaveBeenCalled()
  })

  it('loads lazily and uses per-million fields without touching prices until saved', async () => {
    const wrapper = mount(Editor, { global: { plugins: [plazaRouter()], stubs: { Select: true } } })
    expect(referencePricesAPI.get).not.toHaveBeenCalled()
    wrapper.get<HTMLDetailsElement>('details').element.open = true
    await wrapper.get('details').trigger('toggle')
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('input[id$="input_price"]').element.value).toBe('2')
    expect(wrapper.get<HTMLButtonElement>('[data-test="reference-save"]').element.disabled).toBe(true)
    await wrapper.get('input[id$="input_price"]').setValue('3.125')
    await wrapper.get('[data-test="reference-save"]').trigger('click')
    await flushPromises()
    expect(referencePricesAPI.put).toHaveBeenCalledWith(expect.objectContaining({
      revision: 'r1', entries: [expect.objectContaining({ input_price: 3.125e-6 })]
    }))
    expect(wrapper.get<HTMLButtonElement>('[data-test="reference-save"]').element.disabled).toBe(true)
  })

  it('does not expose save after an initial load failure', async () => {
    vi.mocked(referencePricesAPI.get).mockRejectedValue(new Error('failed'))
    const wrapper = await openEditor()
    expect(wrapper.get('[role="alert"]').text()).toContain('loadFailed')
    expect(wrapper.find('[data-test="reference-save"]').exists()).toBe(false)
    expect(referencePricesAPI.put).not.toHaveBeenCalled()
  })

  it('keeps drafts after conflict and requires an explicit discard before loading latest', async () => {
    vi.mocked(referencePricesAPI.put).mockRejectedValue({ status: 409 })
    const wrapper = await openEditor()
    await wrapper.get('input[id$="input_price"]').setValue('3')
    await wrapper.get('[data-test="reference-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('input[id$="input_price"]').element.value).toBe('3')
    expect(wrapper.get('[role="alert"]').text()).toContain('conflict')
    expect(wrapper.get<HTMLButtonElement>('[data-test="reference-save"]').element.disabled).toBe(true)
    await wrapper.get('[data-test="reference-reload"]').trigger('click')
    expect(referencePricesAPI.get).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-test="reference-confirm-reload"]').trigger('click')
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('input[id$="input_price"]').element.value).toBe('2')
    expect(referencePricesAPI.get).toHaveBeenCalledTimes(2)
  })

  it('preserves edits on an uncertain save failure and locks inputs while saving', async () => {
    let rejectSave!: (reason: unknown) => void
    vi.mocked(referencePricesAPI.put).mockImplementation(() => new Promise((_resolve, reject) => { rejectSave = reject }))
    const wrapper = await openEditor()
    await wrapper.get('input[id$="input_price"]').setValue('4')
    await wrapper.get('[data-test="reference-save"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('input[id$="input_price"]').element.disabled).toBe(true)
    expect(wrapper.get<HTMLButtonElement>('[data-test="reference-add"]').element.disabled).toBe(true)
    rejectSave(new Error('timeout'))
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('input[id$="input_price"]').element.value).toBe('4')
    expect(wrapper.get('[role="alert"]').text()).toContain('saveFailed')
  })
})
