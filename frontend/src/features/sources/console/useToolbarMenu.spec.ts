import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { useToolbarMenu } from './useToolbarMenu'

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function mountMenu() {
  return mount({
    setup: () => useToolbarMenu(224),
    template: `<div ref="root">
      <button :aria-expanded="open" @click="open = !open">Menu</button>
      <div v-if="open" data-test="panel" :style="style"><button>Option</button></div>
    </div>`,
  }, { attachTo: document.body })
}

describe('admin toolbar menus', () => {
  it('fits a left-edge trigger and flips above it after the viewport shrinks', async () => {
    vi.stubGlobal('innerWidth', 320)
    vi.stubGlobal('innerHeight', 844)
    const wrapper = mountMenu()
    vi.spyOn(wrapper.element, 'getBoundingClientRect').mockReturnValue({ left: 128, right: 162, top: 210, bottom: 252 } as DOMRect)
    await wrapper.get('button').trigger('click')
    const panel = wrapper.get('[data-test="panel"]').element as HTMLElement
    expect(parseInt(panel.style.left) + 128).toBe(12)
    expect(panel.style.width).toBe('224px')
    expect(panel.style.top).not.toBe('')
    vi.stubGlobal('innerHeight', 320)
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(panel.style.bottom).not.toBe('')
    expect(panel.style.top).toBe('')
    expect(parseInt(panel.style.maxHeight)).toBeLessThan(210)
  })

  it('keeps internal clicks, dismisses on outside click and restores focus only on Escape', async () => {
    const wrapper = mountMenu()
    const trigger = wrapper.get('button')
    await trigger.trigger('click')
    const option = wrapper.findAll('button')[1]
    await option.trigger('click')
    expect(trigger.attributes('aria-expanded')).toBe('true')
    option.element.focus()
    await option.trigger('keydown', { key: 'Escape' })
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger.element)
    await trigger.trigger('click')
    document.body.click()
    await nextTick()
    expect(trigger.attributes('aria-expanded')).toBe('false')
  })
})
