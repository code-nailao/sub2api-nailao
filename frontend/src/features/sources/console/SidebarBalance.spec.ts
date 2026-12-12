import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import SidebarBalance from './SidebarBalance.vue'
import { readTodayCost } from './todayCost'

const { getStats } = vi.hoisted(() => ({ getStats: vi.fn() }))
vi.mock('@/api/usage', () => ({ usageAPI: { getStats } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const render = (userId: number, usage = true, recharge = true) => mount(SidebarBalance, {
  props: { userId, usage, recharge, balance: 0, frozen: 0 },
  global: { stubs: { RouterLink: RouterLinkStub } },
})

afterEach(() => { vi.useRealTimers(); getStats.mockReset() })

describe('console account summary', () => {
  it('links the complete summary to recharge and displays actual daily and frozen amounts', async () => {
    getStats.mockResolvedValue({ total_cost: 3, total_actual_cost: 1 })
    const wrapper = render(1)
    await flushPromises()
    expect(getStats).toHaveBeenCalledWith('today')
    expect(wrapper.findAll('dd').map(item => item.text())).toEqual(['$0.00', '$1.00'])
    const link = wrapper.findAllComponents(RouterLinkStub)[0]
    expect(link.props('to')).toBe('/purchase')
    expect(link.findAll('dt')).toHaveLength(2)
    await link.findAll('dt')[0].trigger('click')
    await link.findAll('dt')[1].trigger('click')
    expect(wrapper.emitted('navigate')).toHaveLength(2)
    expect(wrapper.findAllComponents(RouterLinkStub).map(item => item.props('to'))).toEqual(['/purchase', '/purchase', '/usage'])
    expect(wrapper.emitted('navigate')).toEqual([['/purchase'], ['/purchase']])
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
      await card.trigger('animationend')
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

  it('skips hidden actions and does not query usage when disabled', async () => {
    const wrapper = render(2, false, false)
    expect(wrapper.findComponent(RouterLinkStub).exists()).toBe(false)
    expect(wrapper.find('.balance-trail').exists()).toBe(false)
    await wrapper.get('dl').trigger('click')
    expect(wrapper.emitted('navigate')).toBeUndefined()
    expect(getStats).not.toHaveBeenCalled()
    await wrapper.setProps({ recharge: true })
    expect(wrapper.findAllComponents(RouterLinkStub)).toHaveLength(2)
    expect(getStats).not.toHaveBeenCalled()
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
