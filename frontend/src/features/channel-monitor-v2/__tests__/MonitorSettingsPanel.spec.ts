import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import Select from '@/components/common/Select.vue'
import MonitorSettingsPanel from '../MonitorSettingsPanel.vue'
import { CONCRETE_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { MonitorConfig } from '@/api/channelMonitorV2'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  groups: vi.fn(),
  mode: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))
vi.mock('@/api/channelMonitorV2', () => ({
  getConfig: mocks.getConfig,
  updateConfig: mocks.updateConfig,
  MONITOR_ERROR_CATEGORIES: ['authentication', 'network'],
}))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAllIncludingInactive: mocks.groups } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  cachedPublicSettings: { channel_monitor_enabled: true },
  showError: mocks.showError,
  showSuccess: mocks.showSuccess,
}) }))
vi.mock('@/utils/featureFlags', () => ({
  getChannelMonitorMode: mocks.mode,
  isChannelMonitorV2Mode: () => mocks.mode() === 'v2',
}))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key, te: () => false }),
}))

function config(): MonitorConfig {
  return {
    version: 2,
    enabled: true,
    refresh_interval_seconds: 60,
    platforms: [
      { platform: 'openai', enabled: false, models: ['gpt-4'] },
      { platform: 'custom-provider', enabled: true, models: ['custom-model'] },
    ],
    group_ids: [42],
    ignored_error_categories: [],
    health_thresholds: {
      minimum_sample: 70, warning_error_rate: 0.1, critical_error_rate: 0.3,
      target_ttft_ms: 1500, warning_ttft_ms: 2000, critical_ttft_ms: 5000,
      warning_cache_rate: 0.7, critical_cache_rate: 0.4,
      error_weight: 0.5, ttft_weight: 0.3, cache_weight: 0.2,
    },
  }
}

function mountPanel(value = config()) {
  mocks.getConfig.mockResolvedValue(value)
  return mount(MonitorSettingsPanel, { global: { stubs: { RouterLink: true, teleport: true } } })
}

async function panel(value = config()) {
  const wrapper = mountPanel(value)
  await flushPromises()
  return wrapper
}

function button(wrapper: Awaited<ReturnType<typeof panel>>, key: string) {
  return wrapper.findAll('button').find((item) => item.text() === 'channelMonitorV2.settings.' + key)!
}

async function add(wrapper: Awaited<ReturnType<typeof panel>>, platform: string) {
  wrapper.findComponent(Select).vm.$emit('update:modelValue', platform)
  await flushPromises()
  await button(wrapper, 'addPlatform').trigger('click')
}

beforeEach(() => {
  vi.clearAllMocks()
  mocks.mode.mockReturnValue('v2')
  mocks.groups.mockResolvedValue([])
  mocks.updateConfig.mockImplementation(async (value) => JSON.parse(JSON.stringify(value)))
})

describe('MonitorSettingsPanel layout and controls', () => {
  it('keeps the heading in place as the loading card gives way to the aggregation controls', async () => {
    const wrapper = mountPanel()
    const header = wrapper.get('header.card').element
    expect(wrapper.attributes('aria-busy')).toBe('true')
    expect(header.nextElementSibling).toBe(wrapper.get('.card[role="status"]').element)
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()

    await flushPromises()
    expect(wrapper.attributes('aria-busy')).toBe('false')
    expect(wrapper.get('header.card').element).toBe(header)
    expect(wrapper.find('.card[role="status"]').exists()).toBe(false)
    const toggle = wrapper.get('[aria-label="channelMonitorV2.settings.enableTitle"]')
    expect(toggle.element.closest('.card')).toBe(header.nextElementSibling)
    await toggle.trigger('click')
    const intervals = wrapper.findAll('[role="group"] button')
    await intervals[1].trigger('click')
    expect(intervals.map(item => item.attributes('aria-pressed'))).toEqual(['false', 'true'])
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith({ ...config(), enabled: false, refresh_interval_seconds: 300 })
    wrapper.unmount()
  })

  it('keeps the mode notice and controls in place while saving V2 settings in V1 mode', async () => {
    mocks.mode.mockReturnValue('v1')
    let finishSave!: () => void
    mocks.updateConfig.mockImplementationOnce((value: MonitorConfig) => new Promise(resolve => {
      finishSave = () => resolve(JSON.parse(JSON.stringify(value)))
    }))
    const wrapper = await panel()
    const notice = wrapper.get('[role="status"]')
    expect(notice.text()).toContain('channelMonitorV2.settings.modeBanner')
    expect(wrapper.get('header').element.nextElementSibling).toBe(notice.element)
    const controls = wrapper.get('[role="group"]')
    expect(controls.element.closest('.card')).toBe(notice.element.nextElementSibling)

    await controls.findAll('button')[1].trigger('click')
    await button(wrapper, 'save').trigger('click')
    expect(wrapper.attributes('aria-busy')).toBe('true')
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[role="group"]').element).toBe(controls.element)
    finishSave()
    await flushPromises()
    expect(wrapper.attributes('aria-busy')).toBe('false')
    expect(wrapper.get('[role="status"]').element).toBe(notice.element)
    expect(mocks.showSuccess).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('keeps group and error selections in separate bounded scroll areas', async () => {
    mocks.groups.mockResolvedValue([{ id: 42, name: 'Test group', platform: 'custom-provider' }])
    const wrapper = await panel()
    const lists = wrapper.findAll('.overflow-y-auto')
    expect(lists).toHaveLength(2)
    for (const list of lists) {
      expect(list.classes().some(name => name.startsWith('max-h-[min(40vh,'))).toBe(true)
      expect(list.get('.grid').classes()).toEqual(expect.arrayContaining(['grid-cols-1', 'sm:grid-cols-2']))
    }
    await lists[0].get('input').setValue(false)
    await lists[1].get('input').setValue(true)
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith({ ...config(), group_ids: [], ignored_error_categories: ['authentication'] })
    wrapper.unmount()
  })
})

describe('MonitorSettingsPanel platform configuration', () => {
  it('adds a missing provider and saves its models without changing existing settings', async () => {
    const original = config()
    const wrapper = await panel(original)
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    expect(wrapper.findComponent(Select).props('options')).not.toContainEqual(expect.objectContaining({ value: 'openai' }))

    await wrapper.findComponent(Select).find('button').trigger('click')
    const option = wrapper.findAll('[role="option"]').find((item) => item.text() === 'DeepSeek')!
    await option.trigger('click')
    await button(wrapper, 'addPlatform').trigger('click')
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    expect(wrapper.findComponent(Select).props('options')).not.toContainEqual(
      expect.objectContaining({ value: 'deepseek' })
    )
    const models = wrapper.findAll('input[type="text"]').at(-1)!
    await models.setValue(' deepseek-chat, deepseek-reasoner, deepseek-chat ')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledWith({
      ...original,
      platforms: [...original.platforms, {
        platform: 'deepseek', enabled: true, models: ['deepseek-chat', 'deepseek-reasoner'],
      }],
    })
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    expect(original.platforms).toHaveLength(2)

    const persisted = mocks.updateConfig.mock.results[0].value
    wrapper.unmount()
    const reloaded = await panel(await persisted)
    expect((reloaded.findAll('input[type="text"]').at(-1)!.element as HTMLInputElement).value).toBe('deepseek-chat, deepseek-reasoner')
    expect(reloaded.findComponent(Select).props('options')).not.toContainEqual(
      expect.objectContaining({ value: 'deepseek' })
    )
    reloaded.unmount()
  })

  it('can start with no configured platforms and rejects duplicate additions', async () => {
    const wrapper = await panel({ ...config(), platforms: [] })
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    await add(wrapper, 'kimi')
    await add(wrapper, 'kimi')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig.mock.calls[0][0].platforms).toEqual([
      { platform: 'kimi', enabled: true, models: [] },
    ])
    wrapper.unmount()
  })

  it('restores the server config and available options when saving fails', async () => {
    const wrapper = await panel()
    mocks.updateConfig.mockRejectedValueOnce(new Error('save failed'))
    await add(wrapper, 'minimax')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalledOnce()
    expect(wrapper.findComponent(Select).props('options')).toContainEqual(
      expect.objectContaining({ value: 'minimax' })
    )
    expect(wrapper.findAll('input[type="text"]')).toHaveLength(2)
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('hides the add control after every supported platform is configured', async () => {
    const wrapper = await panel({
      ...config(),
      platforms: CONCRETE_PLATFORM_OPTIONS.map(({ value }) => ({ platform: value, enabled: true, models: [] })),
    })
    expect(wrapper.findComponent(Select).exists()).toBe(false)
    expect(button(wrapper, 'addPlatform')).toBeUndefined()
    wrapper.unmount()
  })
})
