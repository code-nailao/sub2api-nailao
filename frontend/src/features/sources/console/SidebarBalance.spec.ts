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

describe('console account shortcuts', () => {
  it('uses the daily actual charge, keeps the two links outside the summary and handles frozen amounts', async () => {
    getStats.mockResolvedValue({ total_cost: 3, total_actual_cost: 1 })
    const wrapper = render(1)
    await flushPromises()
    expect(getStats).toHaveBeenCalledWith('today')
    expect(wrapper.findAll('dd').map(item => item.text())).toEqual(['$0.00', '$1.00'])
    expect(wrapper.find('dl a').exists()).toBe(false)
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual(['/purchase', '/usage'])
    await wrapper.setProps({ frozen: 2 })
    expect(wrapper.findAll('dd').length).toBe(4)
    wrapper.unmount()
  })

  it('skips hidden actions and does not query usage when disabled', async () => {
    const wrapper = render(2, false, false)
    expect(wrapper.find('.console-shortcuts').exists()).toBe(false)
    expect(getStats).not.toHaveBeenCalled()
    await wrapper.setProps({ recharge: true })
    expect(wrapper.findAllComponents(RouterLinkStub)).toHaveLength(1)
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
