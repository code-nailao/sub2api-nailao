import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, expect, it, vi } from 'vitest'
import HealthRetest from '../HealthRetest.vue'
import type { WalletOverviewMember } from '../overview'

vi.mock('@/api/client', () => ({ buildApiUrl: (path: string) => path }))
afterEach(() => vi.unstubAllGlobals())

it('deduplicates filtered channels and sends a single cost-confirmed check without retry', async () => {
  const fetch = vi.fn(async (_url: string, options: RequestInit) => ({
    ok: true, json: async () => ({ data: { ticket: 'consent', route_id: 'fixture', model: 'example', protocol: 'responses',
      health: options.method === 'POST' ? { status: 'unknown', timed_out: true, duration_ms: 10 } : undefined } })
  }))
  vi.stubGlobal('localStorage', { getItem: () => 'fixture' })
  vi.stubGlobal('fetch', fetch)
  const wrapper = mount(HealthRetest, { global: {
    plugins: [createI18n({ legacy: false, locale: 'zh' })],
    stubs: { BaseDialog: { template: '<div><slot /></div>' } }
  } })
  const member = { account_id: 1, name: 'A', retest_model: 'example' } as WalletOverviewMember
  wrapper.vm.open([member, member, { ...member, account_id: 2, retest_model: undefined }])
  await flushPromises()
  expect(fetch).toHaveBeenCalledTimes(1)
  expect(wrapper.findAll('button')[1].attributes('disabled')).toBeDefined()
  await wrapper.findAll('input')[1].setValue(true)
  await wrapper.findAll('button')[1].trigger('click')
  await flushPromises()
  expect(fetch).toHaveBeenCalledTimes(2)
  expect(JSON.parse(fetch.mock.calls[1][1].body as string)).toMatchObject({
    mode: 'capability', capability: 'health', confirm_cost: true, confirm_max_turns: 1, route_id: 'fixture'
  })
  expect(wrapper.text()).toContain('超时，结果未知')
  expect(wrapper.text()).toContain('可能已计费，请先核验')
  wrapper.unmount()
})

it('keeps per-channel uncertainty, checks consent and never replays partial failures', async () => {
  let active = 0
  let peak = 0
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    active++
    peak = Math.max(peak, active)
    await Promise.resolve()
    active--
    if (options.method === 'POST') {
      if (url.includes('/1/')) return { ok: false, status: 409, json: async () => ({ reason: 'CAPABILITY_RESULT_STALE' }) }
      if (url.includes('/2/')) throw new Error('interrupted')
      if (url.includes('/3/')) return { ok: false, status: 409, json: async () => ({ reason: 'CAPABILITY_ROUTE' }) }
      if (url.includes('/4/')) return { ok: false, status: 429, json: async () => ({ reason: 'RETEST_LIMIT' }) }
      return { ok: true, json: async () => ({ data: { health: { status: 'passed' } } }) }
    }
    return { ok: true, json: async () => ({ data: { ticket: 'one-turn', route_id: 'fixture', previous_unknown: url.includes('/1/') } }) }
  })
  vi.stubGlobal('localStorage', { getItem: () => 'fixture' })
  vi.stubGlobal('fetch', fetch)
  const wrapper = mount(HealthRetest, { global: {
    plugins: [createI18n({ legacy: false, locale: 'zh' })],
    stubs: { BaseDialog: { template: '<div><slot /></div>' } }
  } })
  const members = Array.from({ length: 8 }, (_, i) => ({ account_id: i + 1, name: 'fixture', retest_model: 'example' } as WalletOverviewMember))
  wrapper.vm.open([...members, ...members])
  await flushPromises()
  expect(fetch).toHaveBeenCalledTimes(8)
  for (const box of wrapper.findAll('input').slice(0, 5)) await box.setValue(true)
  const boxes = wrapper.findAll('input')
  expect(boxes[5].attributes('disabled')).toBeDefined()
  expect(boxes[9].attributes('disabled')).toBeDefined()
  await boxes[8].setValue(true)
  await boxes[9].setValue(true)
  const run = wrapper.findAll('button')[1]
  await Promise.all([run.trigger('click'), run.trigger('click')])
  await flushPromises()
  const posts = fetch.mock.calls.filter(([, options]) => options.method === 'POST')
  expect(posts).toHaveLength(5)
  expect(new Set(posts.map(([url]) => url)).size).toBe(5)
  expect(peak).toBe(2)
  expect(JSON.parse(posts[0][1].body as string)).toMatchObject({ ticket: 'one-turn', reviewed_previous: true })
  const labels = wrapper.findAll('label')
  expect(labels[0].text()).toContain('请求发出后配置变化')
  expect(labels[0].text()).toContain('可能已计费')
  expect(labels[1].text()).toContain('可能已计费')
  expect(labels[2].text()).toContain('配置或状态变化')
  expect(labels[2].text()).not.toContain('可能已计费')
  expect(labels[3].text()).toContain('达到全站上限')
  expect(labels[4].text()).toContain('通过')
  wrapper.unmount()
})
