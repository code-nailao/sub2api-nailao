import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n, loadScopes } from '@/i18n/runtime'
import type { HubCatalog, HubModel } from './api'
import { paramFields, validCeiling, validParams } from './settings'
import ModelHubDialog from './ModelHubDialog.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))

const endpoint = '/admin/model-hub/groups'
const ceiling = '0.000000000001'
const video: HubModel = {
  capability: 'video', id: 'fixture', name: 'Clip',
  available: true, verified: false, enabled: false, max_cost: '',
  params: { durations: [3, 6], max_images: 3, generate_audio: true },
  discovered_params: { durations: [3, 6], max_images: 3, generate_audio: true },
  pricing: { _digest: 'not-a-price', per_second: 'synthetic' }
}
const extended: HubModel = {
  ...video, enabled: true, verified: true, max_cost: ceiling,
  discovered_params: {
    durations: [3, 6, -1], inputs: ['text', 'image', 'audio', 'video'], frames: ['first_frame', 'last_frame']
  },
  params: {
    durations: [3, -1], inputs: ['text', 'image'], frames: ['first_frame'],
    max_images: 30, max_videos: 10, max_audios: 10
  },
  pricing: { video_tokens: '1', video_tokens_with_video_input: '1' }
}
const text: HubModel = {
  capability: 'text', id: 'fixture', name: 'Writer', available: true,
  enabled: false, verified: false, max_cost: '', params: {}
}
const group: HubCatalog = {
  group_id: 7, name: 'First', paused: true, revision: 2,
  models: [video, text, { ...video, id: 'retired', name: 'Hidden', available: false }]
}
const other = { ...group, name: 'Other', group_id: 8, models: [text] }

enableAutoUnmount(afterEach)
afterEach(() => vi.resetAllMocks())

async function open(data: HubCatalog[] = [group, other], locale: 'zh' | 'en' = 'zh') {
  await loadScopes(locale, ['core', 'admin/groups'])
  i18n.global.locale.value = locale
  api.get.mockResolvedValueOnce({ data })
  const panel = mount(ModelHubDialog, {
    global: {
      plugins: [i18n],
      stubs: {
        teleport: true, Icon: true,
        Select: {
          props: ['modelValue', 'options', 'disabled'],
          template: `<select :disabled="disabled" :value="modelValue" @change="$emit('update:modelValue', $event.target.value)">
            <option v-for="option in options" :value="option.value">{{ option.label }}</option>
          </select>`
        }
      }
    }
  })
  await flushPromises()
  expect(api.get).toHaveBeenCalledWith(endpoint)
  return panel
}

const cost = '[data-testid=hub-ceiling]'
const verify = '[data-testid=hub-verified]'
const save = '[data-testid=hub-save]'
const sync = '[data-testid=hub-sync]'
const first = '[data-index="0"] input'

describe('model hub group administration', () => {
  it('loads only the private binding list, without a sync or regular group edits', async () => {
    const panel = await open([], 'en')
    expect(panel.text()).toContain('No linked groups')
    expect(panel.find(save).exists()).toBe(false)
    expect(panel.find(sync).exists()).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
    expect(api.put).not.toHaveBeenCalled()
  })

  it('loads a new snapshot on manual sync, filters by name and capability and keeps withdrawn offers disabled', async () => {
    const panel = await open([{ ...group, revision: 0, models: [] }])
    expect(panel.get('[role=switch]').attributes('disabled')).toBeDefined()
    api.post.mockResolvedValueOnce({ data: { ...group, revision: 3 } })
    await panel.get(sync).trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith(endpoint + '/7/sync', undefined, { timeout: 95000 })
    expect(panel.get<HTMLInputElement>(first).element.checked).toBe(false)
    expect(panel.get('[data-index="2"] input').attributes('disabled')).toBeDefined()
    await panel.get('input[type=search]').setValue('wRit')
    expect(panel.findAll('[data-index]')).toHaveLength(1)
    await panel.findAll('select')[1].setValue('video')
    expect(panel.findAll('[data-index]')).toHaveLength(0)
    await panel.get('input[type=search]').setValue('FIX')
    expect(panel.findAll('[data-index]')).toHaveLength(1)
    expect(panel.text()).toContain('synthetic')
    expect(panel.text()).not.toContain('not-a-price')
    expect(api.put).not.toHaveBeenCalled()
  })

  it('saves only manually verified choices and rechecks after any parameter or cost change', async () => {
    const panel = await open()
    await panel.get(first).setValue(true)
    expect(panel.get(sync).attributes('disabled')).toBeDefined()
    expect(panel.get('select').attributes('disabled')).toBeDefined()
    for (const invalid of ['0', '-1', '1e2', '0.0000000000001']) {
      await panel.get(cost).setValue(invalid)
      expect(panel.get(verify).attributes('disabled')).toBeDefined()
      expect(panel.get(save).attributes('disabled')).toBeDefined()
    }
    await panel.get(cost).setValue('1')
    await panel.get(verify).setValue(true)
    await panel.get(cost).setValue(ceiling)
    expect(panel.get<HTMLInputElement>(verify).element.checked).toBe(false)
    await panel.get(verify).setValue(true)
    await panel.get('[name=max_images]').setValue('4')
    expect(panel.get(verify).attributes('disabled')).toBeDefined()
    await panel.get('[name=max_images]').setValue('2')
    expect(panel.get<HTMLInputElement>(verify).element.checked).toBe(false)
    const option = panel.get('details').findAll('label').find(el => el.text() === '6')!
    await option.get('input').setValue(false)
    await panel.get(verify).setValue(true)
    await panel.get('[role=switch]').trigger('click')
    await panel.get('input[type=search]').setValue('Writer')
    expect(panel.find(first).exists()).toBe(false)
    const params = { durations: [3], max_images: 2, generate_audio: true }
    const changes = { enabled: true, verified: true, max_cost: ceiling, params }
    api.put.mockResolvedValueOnce({
      data: { ...group, revision: 3, paused: false, models: [{ ...video, ...changes }, ...group.models.slice(1)] }
    })
    await panel.get(save).trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith(endpoint + '/7', {
      revision: 2, paused: false,
      models: [
        { id: video.id, capability: 'video', ...changes },
        { id: text.id, capability: 'text', enabled: false, verified: false, max_cost: '', params: {} },
        { id: 'retired', capability: 'video', enabled: false, verified: false, max_cost: '', params: video.params }
      ]
    })
    expect(panel.emitted('saved')).toHaveLength(1)
    expect(panel.get(save).attributes('disabled')).toBeDefined()
    expect(group.models[0].enabled).toBe(false)
  })

  it.each([['zh', '自动时长'], ['en', 'Automatic duration']] as const)(
    'keeps a fixed default and requires a new review after choosing automatic duration (%s)',
    async (locale, label) => {
      const offer = {
        ...video, enabled: true, verified: true, max_cost: ceiling,
        discovered_params: { ...video.discovered_params, durations: [3, 6, -1] }
      }
      const panel = await open([{ ...group, models: [offer, text] }], locale)
      const option = (name: string) => panel.get('details').findAll('label')
        .find(el => el.text() === name)!.get<HTMLInputElement>('input')
      expect(option(label).element.checked).toBe(false)
      await option('3').setValue(false)
      await option('6').setValue(false)
      expect(option(label).element.disabled).toBe(true)
      await option('6').setValue(true)
      await panel.get(verify).setValue(true)
      await option(label).setValue(true)
      expect(option('6').element.disabled).toBe(true)
      expect(panel.get<HTMLInputElement>(verify).element.checked).toBe(false)
      expect(panel.get(save).attributes('disabled')).toBeDefined()
      await panel.get(verify).setValue(true)
      await panel.get('input[type=search]').setValue('Writer')
      const selected = { ...offer, params: { ...offer.params, durations: [6, -1] } }
      api.put.mockResolvedValueOnce({ data: { ...group, revision: 3, models: [selected, text] } })
      await panel.get(save).trigger('click')
      await flushPromises()
      expect(api.put).toHaveBeenCalledWith(endpoint + '/7', expect.objectContaining({
        models: [expect.objectContaining({ params: selected.params, verified: true }), expect.objectContaining({ enabled: false })]
      }))
    }
  )

  it('preserves reviewed reference limits during an unrelated full-catalog save', async () => {
    const catalog = { ...group, models: [extended, text] }
    const panel = await open([catalog])
    for (const key of ['max_images', 'max_videos', 'max_audios'] as const) {
      const input = panel.get<HTMLInputElement>(`[name=${key}]`)
      expect(input.element.valueAsNumber).toBe(extended.params?.[key])
      expect(input.attributes('max')).toBeUndefined()
    }
    await panel.get('input[type=search]').setValue('Writer')
    await panel.get('[role=switch]').trigger('click')
    api.put.mockResolvedValueOnce({ data: { ...catalog, revision: 3, paused: false } })
    await panel.get(save).trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith(endpoint + '/7', expect.objectContaining({
      paused: false,
      models: [expect.objectContaining({ params: extended.params, verified: true }), expect.objectContaining({ id: text.id })]
    }))
  })

  it('clears saved reference counts without restoring historical or local defaults', async () => {
    const catalog = { ...group, models: [extended, text] }
    const panel = await open([catalog])
    for (const key of ['max_images', 'max_videos', 'max_audios']) {
      const input = panel.get<HTMLInputElement>(`[name=${key}]`)
      expect(input.attributes('placeholder')).toContain('上游')
      await input.setValue('150')
      expect(panel.get(verify).attributes('disabled')).toBeUndefined()
      await input.setValue('')
      expect(input.element.value).toBe('')
    }
    expect(panel.get<HTMLInputElement>(verify).element.checked).toBe(false)
    const params = { durations: [3, -1], inputs: ['text', 'image'], frames: ['first_frame'] }
    api.put.mockResolvedValueOnce({
      data: { ...catalog, revision: 3, models: [{ ...extended, params }, text] }
    })
    await panel.get(verify).setValue(true)
    await panel.get(save).trigger('click')
    await flushPromises()
    expect(api.put.mock.calls[0][1].models[0].params).toStrictEqual(params)
    for (const key of ['max_images', 'max_videos', 'max_audios']) {
      expect(panel.get<HTMLInputElement>(`[name=${key}]`).element.value).toBe('')
    }
  })

  it('shows upstream bounds and lets a stricter limit be cleared even if the server returns the upstream maximum', async () => {
    const limited = { ...extended, discovered_params: { ...extended.discovered_params, max_images: 48, min_images: 2 } }
    const catalog = { ...group, models: [limited] }
    const panel = await open([catalog], 'en')
    const input = () => panel.get<HTMLInputElement>('[name=max_images]')
    expect(input().attributes('max')).toBe('48')
    expect(input().attributes('min')).toBe('2')
    expect(panel.text()).toContain('Upstream maximum 48')
    await input().setValue('49')
    expect(panel.get(verify).attributes('disabled')).toBeDefined()
    await input().setValue('')
    expect(input().element.value).toBe('')
    await panel.get(verify).setValue(true)
    api.put.mockResolvedValueOnce({
      data: { ...catalog, revision: 3, models: [{ ...limited, params: { ...limited.params, max_images: 48 } }] }
    })
    await panel.get(save).trigger('click')
    await flushPromises()
    expect(api.put.mock.calls[0][1].models[0].params).not.toHaveProperty('max_images')
    expect(input().element.value).toBe('')
    expect(input().attributes('max')).toBe('48')
  })

  it('blocks save when a filtered-out selection is invalid and locates that item', async () => {
    const panel = await open()
    await panel.get(first).setValue(true)
    await panel.get('input[type=search]').setValue('writer')
    expect(panel.get(save).attributes('disabled')).toBeDefined()
    await panel.findAll('button').find(b => b.text() === '查看待核对项')!.trigger('click')
    expect(panel.get('[data-index="0"] button').attributes('aria-pressed')).toBe('true')
  })

  it('preserves drafts after concurrent saves and requires explicit confirmation to reload', async () => {
    const panel = await open()
    await panel.get(first).setValue(true)
    await panel.get(cost).setValue(ceiling)
    await panel.get(verify).setValue(true)
    api.put.mockRejectedValueOnce({ status: 409 })
    await panel.get(save).trigger('click')
    await flushPromises()
    expect(panel.get('[role=alert]').text()).toContain('草稿仍保留')
    expect(panel.get<HTMLInputElement>(cost).element.value).toBe(ceiling)
    expect(panel.get(save).attributes('disabled')).toBeDefined()
    await panel.get('[role=alert] button').trigger('click')
    expect(api.get).toHaveBeenCalledTimes(1)
    api.get.mockResolvedValueOnce({ data: [{ ...group, revision: 8, models: [text] }] })
    const dialogs = panel.findAll('[role=dialog]')
    await dialogs[1].findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenCalledTimes(2)
    expect(api.put).toHaveBeenCalledTimes(1)
    expect(panel.text()).not.toContain('Clip')
  })

  it('requires a fresh read after an uncertain save and prevents duplicate requests', async () => {
    const panel = await open()
    await panel.get('[role=switch]').trigger('click')
    let finish!: (response: unknown) => void
    api.put.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await panel.get(save).trigger('click')
    await panel.get(save).trigger('click')
    expect(api.put).toHaveBeenCalledTimes(1)
    finish({ data: group })
    await flushPromises()
    expect(panel.get('[role=alert]').text()).toContain('未确认保存结果')
    expect(panel.get(save).attributes('disabled')).toBeDefined()
    expect(panel.emitted('saved')).toBeUndefined()
  })

  it('rereads after a failed sync before switching groups without writing stale data', async () => {
    const panel = await open()
    api.post.mockRejectedValueOnce(new Error('offline'))
    await panel.get(sync).trigger('click')
    await flushPromises()
    expect(panel.get(sync).attributes('disabled')).toBeDefined()
    api.get.mockResolvedValueOnce({ data: [group, other] })
    await panel.get('select').setValue('8')
    await flushPromises()
    expect(api.get).toHaveBeenCalledTimes(2)
    expect(panel.get(sync).attributes('disabled')).toBeUndefined()
    expect(panel.text()).not.toContain('Clip')
    expect(api.post).toHaveBeenCalledTimes(1)
  })
})

describe('model hub parameter review', () => {
  it('accepts automatic duration only as an advertised, non-default option', () => {
    const check = (durations: number[], source?: number[]) => validParams({
      ...video, params: { durations }, discovered_params: source && { durations: source }
    })
    const options = [3, 6, -1]
    for (const durations of [[3, -1], [6, -1, 3], [3, 6]]) expect(check(durations, options)).toBe(true)
    for (const durations of [[-1], [-1, 3], [3, -1, -1], [0, -1], [3, -2]]) expect(check(durations, options)).toBe(false)
    expect(check([3, -1], [3, 6])).toBe(false)
    expect(check([3, -1])).toBe(false)
    expect(check([3, 120])).toBe(true)
    expect(check([121])).toBe(false)
    const all = [...Array.from({ length: 120 }, (_, i) => i + 1), -1]
    expect(check(all, all)).toBe(true)
  })

  it('only applies declared upstream reference limits, independently of prices and input roles', () => {
    for (const key of ['max_images', 'max_videos', 'max_audios']) {
      const check = (count: number, limit?: number) => validParams({
        ...video, pricing: undefined, discovered_params: { [key]: limit }, params: { [key]: count }
      })
      for (const count of [-1, 1.5, Infinity, NaN]) expect(check(count)).toBe(false)
      expect(check(0, 2)).toBe(true)
      expect(check(150)).toBe(true)
      expect(check(150, 0)).toBe(true)
      expect(check(150, 150)).toBe(true)
      expect(check(151, 150)).toBe(false)
    }
    for (const capability of ['image', 'video', 'text', 'embeddings', 'decisions', 'rerank']) {
      const model = { ...video, capability, discovered_params: { min_images: 2 } }
      expect(validParams({ ...model, params: { max_images: 1 } })).toBe(false)
      expect(validParams({ ...model, params: { max_images: 0 } })).toBe(true)
      expect(validParams({ ...model, params: { max_images: 150 } })).toBe(true)
    }
  })

  it('limits decimal precision without rounding or scientific notation', () => {
    expect(validCeiling(ceiling)).toBe(true)
    for (const invalid of ['0', '1e3', '1000000.000000000001', '.1', '1.', '+1', '1'.repeat(25)]) {
      expect(validCeiling(invalid)).toBe(false)
    }
  })

  it('allows subsetting discovered options and restricts manual values to protocol limits', () => {
    for (const params of [{ durations: [8] }, { durations: [3, 3] }, { durations: [] }, { max_images: 4 }]) {
      expect(validParams({ ...video, params })).toBe(false)
    }
    expect(validParams({ ...video, params: { durations: [6] } })).toBe(true)
    const frame = { ...video, discovered_params: { required_inputs: ['image'] } }
    expect(validParams({ ...frame, params: { frames: ['last_frame'] } })).toBe(false)
    expect(validParams({ ...frame, params: { frames: ['first_frame'] } })).toBe(true)
    expect(validParams({ ...text, params: { max_tokens: 131073 } })).toBe(false)
    expect(validParams({ ...text, params: { inputs: ['image'] } })).toBe(false)
    expect(paramFields({ ...video, discovered_params: { inputs: ['text'] } }).some(field => field.key === 'frames')).toBe(false)
    expect(paramFields(text).some(field => field.key === 'stream')).toBe(false)
    const image = { ...text, capability: 'image', discovered_params: { allow_size: true } }
    expect(validParams({ ...image, params: { sizes: ['010x10'] } })).toBe(false)
    expect(validParams({ ...image, params: { sizes: ['10x10'] } })).toBe(true)
    const speech = { ...text, capability: 'speech', discovered_params: { min_speed: 1, max_speed: 2 } }
    expect(validParams({ ...speech, params: { min_speed: 2, max_speed: 1 } })).toBe(false)
  })
})
