import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { AdminGroup } from '@/types'
import GroupRateMultipliersModal from '../GroupRateMultipliersModal.vue'

const mocks = vi.hoisted(() => ({ list: vi.fn(), getGroupRateMultipliers: vi.fn(), batchSetGroupRateMultipliers: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { users: { list: mocks.list }, groups: mocks } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
afterEach(() => vi.useRealTimers())
beforeEach(() => {
  vi.clearAllMocks()
  vi.useFakeTimers()
  mocks.getGroupRateMultipliers.mockResolvedValue([])
  mocks.list.mockResolvedValue({ items: [{ id: 7, email: 'user@example.com', status: 'active' }] })
  mocks.batchSetGroupRateMultipliers.mockResolvedValue(undefined)
})

async function openModal() {
  const wrapper = mount(GroupRateMultipliersModal, {
    props: { show: false, group: { id: 1, name: 'Group', platform: 'openai' } as AdminGroup },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
      Icon: true, PlatformIcon: true, Pagination: true
    } }
  })
  await wrapper.setProps({ show: true })
  await flushPromises()
  return wrapper
}

async function selectUser() {
  const wrapper = await openModal()
  await wrapper.get('input[type="text"]').setValue('user')
  await vi.advanceTimersByTimeAsync(300)
  await flushPromises()
  await wrapper.findAll('button').find(b => b.text().includes('user@example.com'))!.trigger('click')
  return wrapper
}

describe('GroupRateMultipliersModal new override validation', () => {
  it.each(['', '0', '-1', '0.00001', '0.000049', '1.00001', '1.00000000000000000001', '1000000'])('does not add invalid rate %j', async (value) => {
    const wrapper = await selectUser()
    const input = wrapper.get('input[placeholder="1.0"]')
    await input.setValue('100')
    await input.setValue(value)
    const add = wrapper.findAll('button').find(b => b.text() === 'common.add')!
    expect(add.attributes('disabled')).toBeDefined()
    await add.trigger('click')
    expect(wrapper.find('tbody tr').exists()).toBe(false)
    expect(mocks.batchSetGroupRateMultipliers).not.toHaveBeenCalled()
  })

  it.each([0.0001, 0.0003, 0.25, 0.3333, 0.375, 1, 999999.9999])('saves positive rate %s', async (value) => {
    const wrapper = await selectUser()
    await wrapper.get('input[placeholder="1.0"]').setValue(String(value))
    await wrapper.findAll('button').find(b => b.text() === 'common.add')!.trigger('click')
    await wrapper.findAll('button').find(b => b.text() === 'common.save')!.trigger('click')
    await flushPromises()
    expect(mocks.batchSetGroupRateMultipliers).toHaveBeenCalledWith(1, [{ user_id: 7, rate_multiplier: value }])
  })
})

describe('group override precision', () => {
  it.each(['-1', '0', '0.00001', '1.00001', '1.00000000000000000001', '1000000'])('blocks an invalid existing edit %s before replacing any users', async rate => {
    mocks.getGroupRateMultipliers.mockResolvedValue([{ user_id: 7, rate_multiplier: 2 }, { user_id: 8, rate_multiplier: 0.5 }])
    const wrapper = await openModal()
    const fields = wrapper.findAll('tbody input[type=number]')
    await fields[0].setValue('0.375')
    await fields[1].setValue(rate)
    expect(wrapper.findAll('button').some(b => b.text() === 'common.save')).toBe(false)
    expect(mocks.batchSetGroupRateMultipliers).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('admin.groups.ratePrecision')
  })

  it('keeps mixed batch edits atomic and preserves a historical zero without writing one', async () => {
    mocks.getGroupRateMultipliers.mockResolvedValue([{ user_id: 7, rate_multiplier: 2 }, { user_id: 8, rate_multiplier: 0.3333 }, { user_id: 9, rate_multiplier: 0 }])
    const wrapper = await openModal()
    const fields = wrapper.findAll<HTMLInputElement>('tbody input[type=number]')
    const factor = wrapper.get('input[placeholder="0.5"]')
    const apply = wrapper.findAll('button').find(b => b.text() === 'admin.groups.applyMultiplier')!
    await factor.setValue('0.5')
    await apply.trigger('click')
    expect(fields.map(field => field.element.valueAsNumber)).toEqual([2, 0.3333, 0])
    await factor.setValue('2')
    await apply.trigger('click')
    expect(fields.map(field => field.element.valueAsNumber)).toEqual([4, 0.6666, 0])
    await fields[0].setValue('0.375000')
    await wrapper.findAll('button').find(b => b.text() === 'common.save')!.trigger('click')
    expect(mocks.batchSetGroupRateMultipliers).toHaveBeenCalledWith(1, [
      { user_id: 7, rate_multiplier: 0.375 }, { user_id: 8, rate_multiplier: 0.6666 }, { user_id: 9, keep_existing: true }
    ])
  })
})
