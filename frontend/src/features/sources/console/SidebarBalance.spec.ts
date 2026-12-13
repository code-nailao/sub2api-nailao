import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import SidebarBalance from './SidebarBalance.vue'
import { readTodayCost } from './todayCost'

const { getStats } = vi.hoisted(() => ({ getStats: vi.fn() }))
vi.mock('@/api/usage', () => ({ usageAPI: { getStats } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const render = (userId: number, usage = true, recharge = true, orders = true) => mount(SidebarBalance, {
  props: { userId, usage, recharge, orders, balance: 0, frozen: 0 },
  global: { stubs: { RouterLink: RouterLinkStub } },
})

afterEach(() => { vi.useRealTimers(); getStats.mockReset() })

describe('console account summary', () => {
  it('keeps an uninterrupted breathing phase across routes, with a single welcome once visible', async () => {
    let intersection: ((ratio: number) => void) | undefined
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private notify: (entries: { target: Element; intersectionRatio: number; isIntersecting: boolean }[]) => void) {}
      observe(target: Element) {
        intersection = ratio => this.notify([{ target, intersectionRatio: ratio, isIntersecting: ratio > 0 }])
      }
      disconnect() { intersection = undefined }
    })
    const clock = vi.spyOn(performance, 'now').mockReturnValue(20000)
    try {
      const first = render(9, false)
      await flushPromises()
      const rim = first.get('.balance-halo')
      expect(rim.attributes('style')).toContain('-20000ms')
      const trail = first.get('.balance-trail')
      expect(trail.attributes('style')).toContain('-20000ms')
      expect(trail.attributes('aria-hidden')).toBe('true')
      expect(intersection).toBeDefined()
      intersection?.(.1)
      await flushPromises()
      expect(first.find('.balance-welcome').exists()).toBe(false)
      intersection?.(1)
      await flushPromises()
      expect(first.get('.balance-trail').element).toBe(trail.element)
      await first.get('.balance-welcome').trigger('animationend')
      expect(first.find('.balance-welcome').exists()).toBe(false)
      expect(first.get('.balance-halo').element).toBe(rim.element)
      first.unmount()
      clock.mockReturnValue(21000)
      const next = render(9, false)
      await flushPromises()
      expect(next.get('.balance-halo').attributes('style')).toContain('-21000ms')
      expect(next.get('.balance-trail').attributes('style')).toContain('-21000ms')
      expect(next.find('.balance-welcome').exists()).toBe(false)
      expect(intersection).toBeUndefined()
      next.unmount()
    } finally {
      clock.mockRestore()
      vi.unstubAllGlobals()
    }
  })

  it('links the complete summary to orders and keeps recharge and usage shortcuts separate', async () => {
    getStats.mockResolvedValue({ total_cost: 3, total_actual_cost: 1 })
    const wrapper = render(1)
    await flushPromises()
    expect(getStats).toHaveBeenCalledWith('today')
    expect(wrapper.findAll('dd').map(item => item.text())).toEqual(['$0.00', '$1.00'])
    const link = wrapper.findAllComponents(RouterLinkStub)[0]
    expect(link.props('to')).toBe('/orders')
    expect(link.attributes('title')).toBe('nav.myOrders')
    expect(link.get('.sr-only').text()).toBe('nav.myOrders')
    expect(link.findAll('dt')).toHaveLength(2)
    await link.findAll('dt')[0].trigger('click')
    await link.findAll('dt')[1].trigger('click')
    await wrapper.get('.shortcut-recharge').trigger('click')
    await wrapper.get('.shortcut-usage').trigger('click')
    expect(wrapper.findAllComponents(RouterLinkStub).map(item => item.props('to'))).toEqual(['/orders', '/purchase', '/usage'])
    expect(wrapper.emitted('navigate')).toEqual([['/orders'], ['/orders'], ['/purchase'], ['/usage']])
    await wrapper.setProps({ frozen: 2 })
    expect(wrapper.findAll('dd').length).toBe(4)
    wrapper.unmount()
  })

  it('carries the whole-card press across navigation, without animating individual figures', async () => {
    const clock = vi.spyOn(performance, 'now').mockReturnValue(10000)
    try {
      const from = render(7, false)
      await from.get('dd').trigger('click')
      from.unmount()
      clock.mockReturnValue(10100)
      const to = render(7, false)
      const card = to.get('.console-balance')
      expect(card.classes()).toContain('balance-feedback')
      expect(card.attributes('style')).toContain('-100ms')
      expect(to.find('dl.balance-feedback, dd.balance-feedback').exists()).toBe(false)
      await to.get('dd').trigger('animationend')
      expect(card.classes()).toContain('balance-feedback')
      expect(to.get('.balance-halo').attributes('aria-hidden')).toBe('true')
      const flash = to.get('.balance-flash')
      expect(flash.attributes('aria-hidden')).toBe('true')
      await flash.trigger('animationend')
      expect(to.find('.balance-flash').exists()).toBe(false)
      expect(card.classes()).not.toContain('balance-feedback')
      to.unmount()
      clock.mockReturnValue(11000)
      const later = render(7, false)
      expect(later.get('.console-balance').classes()).not.toContain('balance-feedback')
      later.unmount()
    } finally {
      clock.mockRestore()
    }
  })

  it('restarts the light on repeated clicks without remounting the balance or reading usage again', async () => {
    getStats.mockResolvedValueOnce({ total_actual_cost: 0 })
    const wrapper = render(99)
    await flushPromises()
    const card = wrapper.get('.console-balance')
    const figure = card.get('dd').element
    await card.trigger('click')
    const first = card.get('.balance-flash').element
    const trail = card.get('.balance-trail').element
    await card.trigger('click')
    expect(card.get('.balance-flash').element).not.toBe(first)
    expect(card.get('dd').element).toBe(figure)
    expect(card.get('.balance-trail').element).toBe(trail)
    expect(getStats).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('skips hidden actions and does not query usage when disabled', async () => {
    const wrapper = render(2, false, false, false)
    expect(wrapper.findComponent(RouterLinkStub).exists()).toBe(false)
    expect(wrapper.find('.balance-trail, .balance-halo, .balance-flash').exists()).toBe(false)
    await wrapper.get('dl').trigger('click')
    expect(wrapper.emitted('navigate')).toBeUndefined()
    expect(getStats).not.toHaveBeenCalled()
    await wrapper.setProps({ recharge: true })
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual(['/purchase'])
    await wrapper.get('dd').trigger('click')
    expect(wrapper.emitted('navigate')).toBeUndefined()
    expect(getStats).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('opens order history from the balance amount even when balance recharge is disabled', async () => {
    const wrapper = render(8, false, false)
    expect(wrapper.find('.console-shortcuts').exists()).toBe(false)
    expect(wrapper.getComponent(RouterLinkStub).props('to')).toBe('/orders')
    await wrapper.get('dd').trigger('click')
    expect(wrapper.emitted('navigate')).toEqual([['/orders']])
    expect(wrapper.get('.console-balance').classes()).toContain('balance-feedback')
    wrapper.unmount()
  })

  it('cannot replace an unknown total with a late result from another identity', async () => {
    let resolve!: (value: unknown) => void
    getStats.mockImplementationOnce(() => new Promise(done => { resolve = done })).mockRejectedValueOnce(new Error('offline'))
    const wrapper = render(3)
    await wrapper.setProps({ userId: 4 })
    resolve({ total_actual_cost: 9 })
    await flushPromises()
    expect(wrapper.findAll('dd')[1].text()).toBe('—')
    wrapper.unmount()
  })

  it('renders a cached zero on the first render after navigation, only for the same balance', async () => {
    getStats.mockResolvedValueOnce({ total_actual_cost: 0 }).mockResolvedValueOnce({ total_actual_cost: 1 })
    const from = render(6)
    expect(from.findAll('dd')[1].text()).toBe('—')
    await flushPromises()
    from.unmount()

    const to = render(6)
    expect(to.findAll('dd')[1].text()).toBe('$0.00')
    expect(getStats).toHaveBeenCalledOnce()
    await to.setProps({ balance: 1 })
    expect(to.findAll('dd')[1].text()).toBe('—')
    await flushPromises()
    expect(to.findAll('dd')[1].text()).toBe('$1.00')
    to.unmount()
  })

  it('shares requests across page mounts and expires the subtotal on balance, day or age changes', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(2026, 0, 1, 23, 59, 55))
    getStats.mockResolvedValue({ total_actual_cost: 0 })
    await Promise.all([readTodayCost(5, 1), readTodayCost(5, 1)])
    expect(getStats).toHaveBeenCalledTimes(1)
    await readTodayCost(5, 2)
    vi.advanceTimersByTime(6000)
    await readTodayCost(5, 2)
    vi.advanceTimersByTime(61_000)
    await readTodayCost(5, 2)
    expect(getStats).toHaveBeenCalledTimes(4)
  })
})
