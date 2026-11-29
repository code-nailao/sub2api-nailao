import { mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ModelPlazaGroup } from '@/api/modelPlaza'
import PlazaToolbar from '../PlazaToolbar.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, values?: { count?: number }) =>
      values?.count === undefined ? key : `${key}:${values.count}`
  })
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: null }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))

function groups(count: number): ModelPlazaGroup[] {
  return Array.from({ length: count }, (_, index) => ({
    id: index + 1,
    name: `Group ${index + 1}`,
    description: '',
    platform: 'openai',
    subscription_type: 'standard',
    rate_multiplier: 1,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    long_context_pricing_enabled: true,
    models: []
  }))
}

describe('PlazaToolbar measured group rows', () => {
  let wrapper: VueWrapper | undefined
  let containerWidth = 300
  let nextFrame = 0
  const frames = new Map<number, FrameRequestCallback>()
  const resizeCallbacks: (() => void)[] = []
  const disconnects: ReturnType<typeof vi.fn>[] = []

  beforeEach(() => {
    containerWidth = 300
    nextFrame = 0
    frames.clear()
    resizeCallbacks.length = 0
    disconnects.length = 0
    vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
      frames.set(++nextFrame, callback)
      return nextFrame
    })
    vi.spyOn(window, 'cancelAnimationFrame').mockImplementation((id) => { frames.delete(id) })
    vi.stubGlobal('ResizeObserver', class {
      disconnect = vi.fn()
      constructor(callback: () => void) {
        resizeCallbacks.push(callback)
        disconnects.push(this.disconnect)
      }
      observe() {}
      unobserve() {}
    })
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const width = this.hasAttribute('data-row-leading') ? 60
        : this.hasAttribute('data-row-more') ? 90
          : this.hasAttribute('data-row-id') ? 70
            : containerWidth
      return { x: 0, y: 0, width, height: 30, top: 0, right: width, bottom: 30, left: 0, toJSON: () => ({}) }
    })
  })

  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  async function flushMeasurements() {
    for (let pass = 0; pass < 5; pass++) {
      await nextTick()
      await Promise.resolve()
      if (frames.size === 0) return
      const callbacks = [...frames.values()]
      frames.clear()
      callbacks.forEach((callback) => callback(0))
    }
    throw new Error('group measurement did not settle')
  }

  async function mountToolbar(count: number, width = 300) {
    containerWidth = width
    wrapper = mount(PlazaToolbar, {
      props: {
        platforms: [], groups: groups(count), platform: 'all', groupId: 'all', search: '',
        modelCount: 0, totalModels: 0, group: null, rows: [], allRows: [], cnGroupIds: [],
        scope: 'all', recommendationAvailable: false, recommendationLabel: 'Recommended'
      },
      global: { stubs: { Icon: true, PlatformIcon: true } }
    })
    const measure = wrapper.get<HTMLElement>('[data-selected-id]')
    measure.element.style.columnGap = '8px'
    await flushMeasurements()
    return wrapper
  }

  it('shows all eight groups without a toggle when the complete list fits two rows', async () => {
    const toolbar = await mountToolbar(8, 400)
    expect(toolbar.findAll('[data-group-choice]')).toHaveLength(8)
    expect(toolbar.find('[data-row-toggle]').exists()).toBe(false)
    expect(toolbar.get('[data-selected-id]').attributes('aria-hidden')).toBe('true')
    expect(toolbar.get('[data-selected-id]').attributes()).toHaveProperty('inert')
  })

  it('reserves room for the toggle and expands an overflowing list', async () => {
    const toolbar = await mountToolbar(10)
    expect(toolbar.findAll('[data-group-choice]')).toHaveLength(5)
    expect(toolbar.get('[data-row-toggle]').attributes('aria-expanded')).toBe('false')
    expect(toolbar.get('[data-row-toggle]').text()).toBe('modelPlaza.toolbar.moreGroups:5')
    await toolbar.get('[data-row-toggle]').trigger('click')
    expect(toolbar.findAll('[data-group-choice]')).toHaveLength(10)
    expect(toolbar.get('[data-row-toggle]').attributes('aria-expanded')).toBe('true')
  })

  it('removes the toggle when resizing makes the complete list fit', async () => {
    const toolbar = await mountToolbar(10)
    await toolbar.get('[data-row-toggle]').trigger('click')
    containerWidth = 600
    resizeCallbacks.forEach((callback) => callback())
    await flushMeasurements()
    expect(toolbar.findAll('[data-group-choice]')).toHaveLength(10)
    expect(toolbar.find('[data-row-toggle]').exists()).toBe(false)
  })

  it('keeps the measured collapse when the same catalog is refreshed', async () => {
    const toolbar = await mountToolbar(10)
    await toolbar.setProps({ groups: groups(10) })
    resizeCallbacks.forEach((callback) => callback())
    await flushMeasurements()
    expect(toolbar.findAll('[data-group-choice]')).toHaveLength(5)
    expect(toolbar.get('[data-row-toggle]').attributes('aria-expanded')).toBe('false')
  })

  it('disconnects observation and cancels pending measurement on unmount', async () => {
    const toolbar = await mountToolbar(10)
    resizeCallbacks.forEach((callback) => callback())
    expect(frames.size).toBe(1)
    toolbar.unmount()
    wrapper = undefined
    expect(disconnects).toHaveLength(1)
    expect(disconnects[0]).toHaveBeenCalledOnce()
    expect(frames.size).toBe(0)
  })
})
