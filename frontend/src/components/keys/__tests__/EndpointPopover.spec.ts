import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

const copyToClipboard = vi.fn().mockResolvedValue(true)

const messages: Record<string, string> = {
  'keys.endpoints.title': 'API 端点',
  'keys.endpoints.default': '默认',
  'keys.endpoints.copied': '已复制',
  'keys.endpoints.copiedHint': '已复制到剪贴板',
  'keys.endpoints.clickToCopy': '点击可复制此端点',
  'keys.endpoints.speedTest': '测速',
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => messages[key] ?? key,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

import EndpointPopover from '../EndpointPopover.vue'

describe('EndpointPopover', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('将说明提示渲染到 URL 上方而不是旧的 title 图标上', () => {
    const wrapper = mount(EndpointPopover, {
      props: {
        apiBaseUrl: 'https://default.example.com/v1',
        customEndpoints: [
          {
            name: '备用线路',
            endpoint: 'https://backup.example.com/v1',
            description: '自定义说明',
          },
        ],
      },
    })

    expect(wrapper.text()).toContain('自定义说明')
    expect(wrapper.text()).toContain('点击可复制此端点')
    expect(wrapper.find('[role="button"]').attributes('title')).toBeUndefined()
    expect(wrapper.find('[title="自定义说明"]').exists()).toBe(false)
  })

  it('点击 URL 后会复制并切换为已复制提示', async () => {
    const wrapper = mount(EndpointPopover, {
      props: {
        apiBaseUrl: 'https://default.example.com/v1',
        customEndpoints: [],
      },
    })

    await wrapper.find('[role="button"]').trigger('click')
    await flushPromises()

    expect(copyToClipboard).toHaveBeenCalledWith('https://default.example.com/v1', '已复制')
    expect(wrapper.text()).toContain('已复制到剪贴板')
    expect(wrapper.find('button[aria-label="已复制到剪贴板"]').exists()).toBe(true)
  })

  it.each([
    { key: 'Enter', keyCode: 13, isComposing: true },
    { key: 'Enter', keyCode: 229, isComposing: false },
    { key: ' ', keyCode: 229, isComposing: false },
  ])('leaves IME keys to the input method without copying ($key, $keyCode)', async init => {
    const wrapper = mount(EndpointPopover, {
      props: { apiBaseUrl: 'https://example.test/v1', customEndpoints: [] },
    })
    try {
      const url = wrapper.get('[role="button"]')
      const event = new KeyboardEvent('keydown', { ...init, bubbles: true, cancelable: true })
      url.element.dispatchEvent(event)
      expect(copyToClipboard).not.toHaveBeenCalled()
      expect(event.defaultPrevented).toBe(false)
      await url.trigger('keydown', { key: init.key })
      expect(copyToClipboard).toHaveBeenCalledOnce()
    } finally {
      wrapper.unmount()
    }
  })

  it('keeps keyboard copy feedback on the most recent endpoint if a prior copy completes late', async () => {
    let finish!: (success: boolean) => void
    copyToClipboard.mockReturnValueOnce(new Promise<boolean>(resolve => { finish = resolve }))
    const wrapper = mount(EndpointPopover, {
      props: {
        apiBaseUrl: 'https://example.test/v1',
        customEndpoints: [{ name: '备用', endpoint: 'https://other.example.test', description: '说明' }],
      },
    })
    const urls = wrapper.findAll('[role="button"]')
    await urls[0].trigger('keydown', { key: 'Enter' })
    await urls[1].trigger('keydown', { key: ' ' })
    await flushPromises()
    finish(true)
    await flushPromises()
    expect(copyToClipboard).toHaveBeenNthCalledWith(1, 'https://example.test/v1', '已复制')
    expect(copyToClipboard).toHaveBeenNthCalledWith(2, 'https://other.example.test', '已复制')
    const hints = wrapper.findAll('[role="tooltip"]')
    expect(hints[0].text()).toContain('点击可复制此端点')
    expect(hints[1].text()).toContain('已复制到剪贴板')
    expect(urls[1].attributes('aria-describedby')).toBe(hints[1].attributes('id'))
    wrapper.unmount()
  })
})
