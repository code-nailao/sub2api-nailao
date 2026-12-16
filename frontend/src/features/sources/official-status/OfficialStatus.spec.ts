import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import OfficialStatus from './OfficialStatus.vue'
import { platformPages, type OfficialPage } from './officialStatus'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { get } }))
const example: OfficialPage = {
  id: 'sample', name: 'Demo', group: 'global', platform: 'alpha', url: 'https://status.invalid/', state: 'unknown'
}
const response = (...items: OfficialPage[]) => ({ data: { items } })
const direct: OfficialPage = { ...example, id: 'local', name: 'Local', state: 'link', group: 'regional', platform: '' }
const live: OfficialPage = { ...example, state: 'operational', checked_at: new Date().toISOString() }

async function render(monitor = false) {
  const wrapper = mount(OfficialStatus, {
    props: { inline: !monitor, monitor },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh' })],
      stubs: { teleport: true }
    }
  })
  await flushPromises()
  return wrapper
}
enableAutoUnmount(afterEach)
beforeEach(() => get.mockReset())

describe('official status', () => {
  it('loads only the directory before a ticket opens the panel, and handles a disabled catalog', async () => {
    get.mockResolvedValueOnce(response())
    const view = await render()
    expect(get).toHaveBeenCalledOnce()
    expect(get).toHaveBeenCalledWith('/official-status', expect.objectContaining({ params: { catalog: 1 } }))
    expect(view.find('button').exists()).toBe(false)
  })
  it('shows direct links separately and removes old green badges on error', async () => {
    get.mockResolvedValueOnce(response(example, direct)).mockResolvedValueOnce(response(live, direct))
    const view = await render()
    expect(get).toHaveBeenCalledOnce()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.get('[data-state=operational]').text()).toBe('运行正常')
    expect(view.get('[data-state=link]').text()).toBe('仅公告')
    expect(view.findAll('.official-row')).toHaveLength(2)
    await view.findAll('.official-tabs button')[2].trigger('click')
    expect(view.findAll('.official-row')).toHaveLength(1)
    await view.findAll('.official-tabs button')[0].trigger('click')
    get.mockRejectedValueOnce(new Error())
    await view.get('[aria-label="刷新状态"]').trigger('click')
    await flushPromises()
    expect(view.find('[data-state=operational]').exists()).toBe(false)
    expect(view.get('[data-state=unknown]').text()).toBe('暂未获取')
    expect(view.findAll('a')).toHaveLength(2)
  })
  it('shares a live check with the monitor badges and preserves provider order', async () => {
    get.mockResolvedValueOnce(response(example)).mockResolvedValueOnce(response(direct, live))
    const view = await render(true)
    expect(view.emitted('update')?.at(-1)?.[0]).toEqual([direct, live])
    await view.get('button').trigger('click')
    expect(get).toHaveBeenCalledTimes(2)
    expect(view.get('.official-row').text()).toContain('Local')
  })
  it('preserves page order and skips duplicates and unrelated or unbound destinations', () => {
    const second = { ...live, id: 'second', url: 'https://another.invalid/' }
    const entries = [second, direct, example, { ...example, id: 'duplicate' }]
    expect(platformPages(entries, new Set(['alpha']))).toEqual([second, example])
    expect(platformPages(entries, new Set(['beta', '']))).toEqual([])
  })
})
