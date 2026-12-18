import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import enCore from '@/i18n/locales/en/core'
import enPersonal from '@/i18n/locales/en/personal'
import zhCore from '@/i18n/locales/zh/core'
import zhPersonal from '@/i18n/locales/zh/personal'
import RebateRecords from './RebateRecords.vue'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get } }))
enableAutoUnmount(afterEach)

it.each(['zh', 'en'] as const)('applies date, status and source controls in %s', async locale => {
  const messages = {
    zh: { ...zhCore, ...zhPersonal },
    en: { ...enCore, ...enPersonal },
  }
  const { records } = messages[locale].affiliate
  const i18n = createI18n({ legacy: false, locale, messages })
  get.mockReset().mockResolvedValue({ data: {
    items: [{ amount: '0.00000001', created_at: '2026-01-01T00:00:00Z', source_type: 'order', status: 'frozen' }],
    total: 1, pages: 1, page: 1, page_size: 20,
  } })
  const wrapper = mount(RebateRecords, { props: { invitee: null }, global: { plugins: [i18n] } })
  await flushPromises()
  expect(wrapper.text()).toContain(records.allStatuses)
  expect(wrapper.text()).toContain(records.allSources)
  expect(wrapper.text()).toContain(records.unattributed)
  expect(wrapper.text()).not.toContain('affiliate.records.')
  await wrapper.get('.date-picker-trigger').trigger('click')
  await wrapper.get('.date-picker-preset').trigger('click')
  expect(get).toHaveBeenCalledOnce()
  await wrapper.get('.date-picker-apply').trigger('click')
  await flushPromises()
  expect(get).toHaveBeenCalledTimes(2)
  const { start_at, end_at } = get.mock.calls[1][1].params
  expect(start_at).toMatch(/^\d{4}-\d{2}-\d{2}$/)
  expect(end_at).toBe(start_at)
  for (const [index, label] of [records.statuses.frozen, records.sources.order].entries()) {
    await wrapper.findAll('.select-trigger')[index].trigger('click')
    await flushPromises()
    const options = Array.from(document.querySelectorAll<HTMLElement>('[role="option"]'))
    const option = options.find(node => node.textContent?.trim() === label)
    expect(option).toBeDefined()
    option!.click()
    await flushPromises()
  }
  expect(get.mock.lastCall?.[1].params).toMatchObject({ start_at, end_at, status: 'frozen', source_type: 'order', page: 1 })
  expect(wrapper.find('nav').exists()).toBe(true)
})
