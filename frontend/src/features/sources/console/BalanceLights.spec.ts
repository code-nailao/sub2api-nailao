import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import BalanceLights from './BalanceLights.vue'

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function setupTab(reduced = false) {
  let state: DocumentVisibilityState = 'hidden'
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => state)
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => state === 'hidden')
  vi.stubGlobal('matchMedia', () => ({ matches: reduced }))
  const observers = new Map<Element, (ratio: number) => void>()
  vi.stubGlobal('IntersectionObserver', class {
    private element?: Element
    constructor(private notify: (entries: { target: Element; isIntersecting: boolean; intersectionRatio: number }[]) => void) {}
    observe(target: Element) {
      this.element = target
      observers.set(target, ratio => this.notify([{ target, isIntersecting: ratio > 0, intersectionRatio: ratio }]))
    }
    disconnect() { if (this.element) observers.delete(this.element) }
  })
  const sidebar = mount(BalanceLights, { props: { placement: 'sidebar' } })
  const wallet = mount(BalanceLights, { props: { placement: 'wallet' } })
  const visible = async (show: boolean, drawer = true) => {
    state = show ? 'visible' : 'hidden'
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    observers.get(sidebar.get('.balance-halo').element)?.(drawer ? 1 : 0)
    observers.get(wallet.get('.balance-halo').element)?.(1)
    await flushPromises()
  }
  return { sidebar, wallet, visible, observers }
}

describe('balance lights on tab return', () => {
  it('replays the welcome once per visible transition without remounting the moving edges', async () => {
    const { sidebar, wallet, visible, observers } = setupTab()
    const surfaces = [sidebar, wallet]
    const trails = surfaces.map(w => w.get('.balance-trail').element)
    const welcomes = () => surfaces.map(w => w.find('.balance-welcome').exists())
    expect(welcomes()).toEqual([false, false])
    await visible(true)
    const first = surfaces.map(w => w.get('.balance-welcome').element)
    await visible(true)
    surfaces.forEach((w, i) => expect(w.get('.balance-welcome').element).toBe(first[i]))
    await visible(false)
    expect(welcomes()).toEqual([false, false])
    await visible(true)
    for (const [index, surface] of surfaces.entries()) {
      expect(surface.get('.balance-welcome').element).not.toBe(first[index])
      expect(surface.get('.balance-trail').element).toBe(trails[index])
      await surface.get('.balance-welcome').trigger('animationend')
    }
    window.dispatchEvent(new Event('focus'))
    await visible(true)
    expect(welcomes()).toEqual([false, false])
    expect(observers.size).toBe(0)
  })

  it('plays the wallet immediately and waits for the mobile drawer independently', async () => {
    const { sidebar, wallet, visible, observers } = setupTab()
    await visible(true, false)
    expect(wallet.find('.balance-welcome').exists()).toBe(true)
    expect(sidebar.find('.balance-welcome').exists()).toBe(false)
    await wallet.get('.balance-welcome').trigger('animationcancel')
    await visible(true)
    expect(wallet.find('.balance-welcome').exists()).toBe(false)
    expect(sidebar.find('.balance-welcome').exists()).toBe(true)
    await visible(false)
    await visible(true, false)
    sidebar.unmount()
    expect(observers.size).toBe(0)
  })

  it('does not queue a welcome with reduced motion', async () => {
    const { sidebar, wallet, visible, observers } = setupTab(true)
    await visible(true)
    expect(observers.size).toBe(0)
    for (const surface of [wallet, sidebar]) expect(surface.find('.balance-welcome').exists()).toBe(false)
  })
})
