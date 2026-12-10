import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountLoadFactorCell from '../AccountLoadFactorCell.vue'
import { update } from '@/api/admin/accounts'
import en from '@/i18n/locales/en/admin/accounts'
import zh from '@/i18n/locales/zh/admin/accounts'
import type { Account } from '@/types'

vi.mock('@/api/admin/accounts', () => ({ update: vi.fn() }))

const account = (overrides: Partial<Account> = {}) => ({
  id: 7, name: 'Example account', platform: 'anthropic', type: 'oauth',
  concurrency: 8, priority: 3, load_factor: 4, ...overrides,
}) as Account

const selector = (part: string) => `[data-testid="account-load-factor-${part}"]`
const wrappers: VueWrapper[] = []

function mountCell(value = account(), locale: 'zh' | 'en' = 'zh') {
  const copy = (locale === 'zh' ? zh : en).accounts
  const wrapper = mount(AccountLoadFactorCell, {
    props: { account: value },
    global: {
      plugins: [createI18n({
        legacy: false,
        locale,
        messages: {
          [locale]: { admin: { accounts: {
            loadFactor: () => copy.loadFactor,
            loadFactorQuick: Object.fromEntries(Object.entries(copy.loadFactorQuick).map(([key, text]) => [key, () => text])),
          } } },
        },
      })],
    },
  })
  wrappers.push(wrapper)
  return wrapper
}

async function typeValue(wrapper: VueWrapper, value: string) {
  await wrapper.get(selector('value')).trigger('click')
  const input = wrapper.get(selector('input'))
  await input.setValue(value)
  return input
}

function deferred() {
  let resolve!: (value: Account) => void
  let reject!: (reason: Error) => void
  const promise = new Promise<Account>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise
    reject = rejectPromise
  })
  return { promise, resolve, reject }
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.mocked(update).mockReset().mockImplementation(async (id, request) =>
    account({ id, load_factor: request.load_factor === 0 ? null : request.load_factor }))
})

afterEach(async () => {
  wrappers.splice(0).forEach(wrapper => wrapper.unmount())
  await flushPromises()
  vi.clearAllTimers()
  vi.useRealTimers()
})

describe('AccountLoadFactorCell', () => {
  it('shows the configured factor with edit and hover controls', () => {
    const wrapper = mountCell()
    expect(wrapper.get(selector('value')).text()).toBe('4')
    expect(wrapper.find(selector('inherited')).exists()).toBe(false)
    expect(wrapper.get(selector('value')).attributes('title')).toContain('留空恢复跟随并发数')
    expect(wrapper.get(selector('increment')).classes()).toContain('opacity-0')
    expect(wrapper.get(selector('increment')).classes()).toContain('[@media(hover:none)]:opacity-100')
  })

  it.each([null, undefined, 0, -2])('shows effective concurrency for an inherited factor %s', load_factor => {
    const wrapper = mountCell(account({ load_factor }))
    expect(wrapper.get(selector('value')).text()).toBe('8')
    expect(wrapper.get(selector('inherited')).text()).toBe('跟随并发')
    expect(update).not.toHaveBeenCalled()
  })

  it.each([0, -1])('falls back to one when inherited concurrency is %s', concurrency => {
    const wrapper = mountCell(account({ load_factor: null, concurrency }))
    expect(wrapper.get(selector('value')).text()).toBe('1')
    expect(wrapper.get(selector('decrement')).attributes('disabled')).toBeDefined()
  })

  it('uses the English inheritance and edit copy', () => {
    const wrapper = mountCell(account({ load_factor: null }), 'en')
    expect(wrapper.get(selector('inherited')).text()).toBe('Follows concurrency')
    expect(wrapper.get(selector('value')).attributes('title')).toContain('leave empty to follow concurrency')
  })

  it('follows clean prop refreshes without saving', async () => {
    const wrapper = mountCell(account({ load_factor: null }))
    await wrapper.setProps({ account: account({ load_factor: null, concurrency: 15 }) })
    expect(wrapper.get(selector('value')).text()).toBe('15')
    await wrapper.setProps({ account: account({ load_factor: 6 }) })
    expect(wrapper.get(selector('value')).text()).toBe('6')
    expect(wrapper.find(selector('inherited')).exists()).toBe(false)
    expect(update).not.toHaveBeenCalled()
  })

  it('waits 450ms after the last click and sends only the factor once', async () => {
    const wrapper = mountCell()
    await wrapper.get(selector('increment')).trigger('click')
    await vi.advanceTimersByTimeAsync(400)
    await wrapper.get(selector('increment')).trigger('click')
    await wrapper.get(selector('decrement')).trigger('click')
    await vi.advanceTimersByTimeAsync(449)
    expect(wrapper.get(selector('value')).text()).toBe('5')
    expect(update).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 5 })
    expect(wrapper.emitted('updated')?.[0]?.[0]).toMatchObject({ id: 7, load_factor: 5 })
  })

  it('does not save clicks that return to the configured value', async () => {
    const wrapper = mountCell()
    await wrapper.get(selector('increment')).trigger('click')
    await wrapper.get(selector('decrement')).trigger('click')
    await vi.runAllTimersAsync()
    expect(update).not.toHaveBeenCalled()
  })

  it('uses inherited concurrency as the starting point for a manual factor', async () => {
    const wrapper = mountCell(account({ load_factor: null }))
    await wrapper.get(selector('increment')).trigger('click')
    expect(wrapper.get(selector('value')).text()).toBe('9')
    expect(wrapper.find(selector('inherited')).exists()).toBe(false)
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 9 })
  })

  it.each([1, 10000])('accepts typed boundary %i without using the priority limit', async value => {
    const wrapper = mountCell()
    const input = await typeValue(wrapper, String(value))
    await input.trigger('keydown', { key: 'Enter' })
    await input.trigger('blur')
    await flushPromises()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: value })
    expect(wrapper.get(selector('value')).text()).toBe(String(value))
  })

  it.each([
    { value: 1, button: 'decrement' },
    { value: 10000, button: 'increment' },
  ])('does not nudge past $value', async ({ value, button }) => {
    const wrapper = mountCell(account({ load_factor: value }))
    const control = wrapper.get(selector(button))
    expect(control.attributes('disabled')).toBeDefined()
    await control.trigger('click')
    await vi.runAllTimersAsync()
    expect(update).not.toHaveBeenCalled()
  })

  it('saves on blur and suppresses an unchanged edit even before parent refresh', async () => {
    const wrapper = mountCell()
    await (await typeValue(wrapper, '13')).trigger('blur')
    await flushPromises()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 13 })
    vi.mocked(update).mockClear()
    await (await typeValue(wrapper, '13')).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(update).not.toHaveBeenCalled()
  })

  it('clearing a manual value sends zero and restores inheritance', async () => {
    const wrapper = mountCell()
    await (await typeValue(wrapper, '  ')).trigger('blur')
    await flushPromises()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 0 })
    expect(wrapper.get(selector('value')).text()).toBe('8')
    expect(wrapper.get(selector('inherited')).exists()).toBe(true)
  })

  it('keeps blank inherited input unchanged but allows pinning the same effective number', async () => {
    const wrapper = mountCell(account({ load_factor: null }))
    await wrapper.get(selector('value')).trigger('click')
    const input = wrapper.get(selector('input'))
    expect((input.element as HTMLInputElement).value).toBe('')
    expect(input.attributes('placeholder')).toBe('8')
    await input.trigger('blur')
    expect(update).not.toHaveBeenCalled()
    await (await typeValue(wrapper, '8')).trigger('blur')
    await flushPromises()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 8 })
    expect(wrapper.find(selector('inherited')).exists()).toBe(false)
  })

  it.each(['0', '-1', '2.5', '12abc', 'abc', '1e3', '10001', 'Infinity', '+4'])('rejects invalid input %s instead of truncating or clamping', async value => {
    const wrapper = mountCell()
    const input = await typeValue(wrapper, value)
    await input.trigger('keydown', { key: 'Enter' })
    await input.trigger('blur')
    await vi.runAllTimersAsync()
    expect(update).not.toHaveBeenCalled()
    expect(wrapper.emitted('error')).toEqual([[zh.accounts.loadFactorQuick.invalid]])
    expect(wrapper.get(selector('value')).text()).toBe('4')
  })

  it('Escape cancels the draft and does not let blur commit it', async () => {
    const wrapper = mountCell()
    await wrapper.get(selector('increment')).trigger('click')
    const input = await typeValue(wrapper, '20')
    await input.trigger('keydown', { key: 'Escape' })
    await input.trigger('blur')
    await vi.runAllTimersAsync()
    expect(wrapper.get(selector('value')).text()).toBe('4')
    expect(update).not.toHaveBeenCalled()
  })

  it('nudges the typed value without truncating invalid input', async () => {
    const wrapper = mountCell()
    let input = await typeValue(wrapper, '15')
    await input.trigger('keydown', { key: 'ArrowUp' })
    expect((input.element as HTMLInputElement).value).toBe('16')
    await input.trigger('keydown', { key: 'ArrowDown' })
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 15 })
    vi.mocked(update).mockClear()
    input = await typeValue(wrapper, '15x')
    await input.trigger('keydown', { key: 'ArrowUp' })
    expect(update).not.toHaveBeenCalled()
    expect(wrapper.emitted('error')).toHaveLength(1)
  })

  it('coalesces a step clicked during text editing using the typed value', async () => {
    const wrapper = mountCell()
    await typeValue(wrapper, '20')
    await wrapper.get(selector('increment')).trigger('mousedown')
    await wrapper.get(selector('increment')).trigger('click')
    expect(wrapper.find(selector('input')).exists()).toBe(false)
    expect(wrapper.get(selector('value')).text()).toBe('21')
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 21 })
  })

  it.each([
    { initial: 1, button: 'decrement', expected: 19 },
    { initial: 10000, button: 'increment', expected: 21 },
  ])('steps from typed input instead of the saved boundary $initial', async ({ initial, button, expected }) => {
    const wrapper = mountCell(account({ load_factor: initial }))
    await typeValue(wrapper, '20')
    expect(wrapper.get(selector(button)).attributes('disabled')).toBeUndefined()
    await wrapper.get(selector(button)).trigger('click')
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: expected })
  })

  it('disables controls during save and does not duplicate Enter, blur or clicks', async () => {
    const request = deferred()
    vi.mocked(update).mockReturnValueOnce(request.promise)
    const wrapper = mountCell()
    const input = await typeValue(wrapper, '11')
    await input.trigger('keydown', { key: 'Enter' })
    await input.trigger('blur')
    for (const part of ['value', 'increment', 'decrement']) {
      expect(wrapper.get(selector(part)).attributes('disabled')).toBeDefined()
      await wrapper.get(selector(part)).trigger('click')
    }
    expect(wrapper.find(selector('saving')).exists()).toBe(true)
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    request.resolve(account({ load_factor: 11 }))
    await flushPromises()
    expect(wrapper.get(selector('value')).attributes('disabled')).toBeUndefined()
  })

  it('keeps a pending click through refresh and saves the confirmed draft', async () => {
    const wrapper = mountCell()
    await wrapper.get(selector('increment')).trigger('click')
    await wrapper.setProps({ account: account({ load_factor: 9 }) })
    expect(wrapper.get(selector('value')).text()).toBe('5')
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 5 })
  })

  it('does not overwrite typing with refresh and cancels to the refreshed value', async () => {
    const wrapper = mountCell()
    const input = await typeValue(wrapper, '18')
    await wrapper.setProps({ account: account({ load_factor: 9, concurrency: 12 }) })
    expect((input.element as HTMLInputElement).value).toBe('18')
    await input.trigger('keydown', { key: 'Escape' })
    expect(wrapper.get(selector('value')).text()).toBe('9')
    expect(update).not.toHaveBeenCalled()
  })

  it('reverts to the latest server props and emits the failure once', async () => {
    const request = deferred()
    vi.mocked(update).mockReturnValueOnce(request.promise)
    const wrapper = mountCell()
    await (await typeValue(wrapper, '11')).trigger('blur')
    await wrapper.setProps({ account: account({ load_factor: null, concurrency: 10 }) })
    request.reject(new Error('Save failed'))
    await flushPromises()
    expect(wrapper.get(selector('value')).text()).toBe('10')
    expect(wrapper.get(selector('inherited')).exists()).toBe(true)
    expect(wrapper.emitted('error')).toEqual([['Save failed']])
    expect(wrapper.emitted('updated')).toBeUndefined()
  })

  it.each([4, 40])('flushes an old click to its captured ID when reused for an account with factor %i', async load_factor => {
    const wrapper = mountCell()
    await wrapper.get(selector('increment')).trigger('click')
    await wrapper.setProps({ account: account({ id: 8, load_factor }) })
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 5 })
    expect(wrapper.get(selector('value')).text()).toBe(String(load_factor))
    expect(wrapper.emitted('updated')).toBeUndefined()
  })

  it('discards uncommitted typing when the account ID changes', async () => {
    const wrapper = mountCell()
    await typeValue(wrapper, '19')
    await wrapper.setProps({ account: account({ id: 8 }) })
    await vi.runAllTimersAsync()
    expect(wrapper.find(selector('input')).exists()).toBe(false)
    expect(update).not.toHaveBeenCalled()
  })

  it.each(['resolve', 'reject'] as const)('keeps A locked through A to B to A reuse until its %s', async outcome => {
    const old = deferred()
    vi.mocked(update).mockReturnValueOnce(old.promise)
    const wrapper = mountCell()
    await (await typeValue(wrapper, '11')).trigger('blur')
    await wrapper.setProps({ account: account({ id: 8, load_factor: 40 }) })
    await wrapper.setProps({ account: account({ load_factor: 6 }) })
    for (const part of ['value', 'increment', 'decrement']) {
      expect(wrapper.get(selector(part)).attributes('disabled')).toBeDefined()
      await wrapper.get(selector(part)).trigger('click')
    }
    expect(wrapper.find(selector('input')).exists()).toBe(false)
    expect(update).toHaveBeenCalledTimes(1)
    if (outcome === 'resolve') old.resolve(account({ load_factor: 11 }))
    else old.reject(new Error('Old failure'))
    await flushPromises()
    expect(wrapper.get(selector('value')).attributes('disabled')).toBeUndefined()
    expect(wrapper.get(selector('value')).text()).toBe(outcome === 'resolve' ? '11' : '6')
    await (await typeValue(wrapper, '21')).trigger('blur')
    await flushPromises()
    expect(update).toHaveBeenCalledTimes(2)
    expect(update).toHaveBeenNthCalledWith(2, 7, { load_factor: 21 })
    expect(wrapper.get(selector('value')).text()).toBe('21')
  })

  it('does not clear a newer account save when the old request finishes', async () => {
    const old = deferred()
    const fresh = deferred()
    vi.mocked(update).mockReturnValueOnce(old.promise).mockReturnValueOnce(fresh.promise)
    const wrapper = mountCell()
    await (await typeValue(wrapper, '11')).trigger('blur')
    await wrapper.setProps({ account: account({ id: 8 }) })
    await (await typeValue(wrapper, '22')).trigger('blur')
    old.resolve(account({ load_factor: 11 }))
    await flushPromises()
    expect(wrapper.get(selector('value')).attributes('disabled')).toBeDefined()
    expect(wrapper.get(selector('value')).text()).toBe('22')
    fresh.resolve(account({ id: 8, load_factor: 22 }))
    await flushPromises()
    expect(update).toHaveBeenNthCalledWith(1, 7, { load_factor: 11 })
    expect(update).toHaveBeenNthCalledWith(2, 8, { load_factor: 22 })
    expect(wrapper.emitted('updated')).toHaveLength(1)
  })

  it('flushes one pending click on unmount without waiting for its timer', async () => {
    const wrapper = mountCell()
    await wrapper.get(selector('increment')).trigger('click')
    wrapper.unmount()
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 5 })
  })

  it('does not save uncommitted text on unmount', async () => {
    const wrapper = mountCell()
    await typeValue(wrapper, '19')
    wrapper.unmount()
    await vi.runAllTimersAsync()
    expect(update).not.toHaveBeenCalled()
  })

  it('does not duplicate an in-flight save or emit stale errors after unmount', async () => {
    const request = deferred()
    vi.mocked(update).mockReturnValueOnce(request.promise)
    const wrapper = mountCell()
    await (await typeValue(wrapper, '11')).trigger('blur')
    wrapper.unmount()
    request.reject(new Error('Late failure'))
    await vi.runAllTimersAsync()
    expect(update).toHaveBeenCalledTimes(1)
    expect(update).toHaveBeenCalledWith(7, { load_factor: 11 })
    expect(wrapper.emitted('error')).toBeUndefined()
  })

  it('delegates persistence to the page without duplicate API requests or update events', async () => {
    const persist = vi.fn(async (id: number, load_factor: number | null) => account({ id, load_factor }))
    const wrapper = mountCell()
    await wrapper.setProps({ persist })
    await (await typeValue(wrapper, '15')).trigger('blur')
    await flushPromises()
    expect(persist).toHaveBeenCalledTimes(1)
    expect(persist).toHaveBeenCalledWith(7, 15)
    expect(update).not.toHaveBeenCalled()
    expect(wrapper.emitted('updated')).toBeUndefined()
    expect(wrapper.get(selector('value')).text()).toBe('15')
  })

  it('passes null resets to page persistence and avoids a second error toast', async () => {
    const persist = vi.fn().mockRejectedValue(new Error('Page already reported failure'))
    const wrapper = mountCell()
    await wrapper.setProps({ persist })
    await (await typeValue(wrapper, '')).trigger('blur')
    await flushPromises()
    expect(persist).toHaveBeenCalledWith(7, null)
    expect(wrapper.get(selector('value')).text()).toBe('4')
    expect(wrapper.emitted('error')).toBeUndefined()
    expect(update).not.toHaveBeenCalled()
  })

  it('respects page saving state when disabling cell controls', async () => {
    const wrapper = mountCell()
    const persist = vi.fn()
    await wrapper.setProps({ persist, saving: true })
    for (const part of ['value', 'increment', 'decrement']) {
      expect(wrapper.get(selector(part)).attributes('disabled')).toBeDefined()
      await wrapper.get(selector(part)).trigger('click')
    }
    expect(wrapper.find(selector('input')).exists()).toBe(false)
    expect(wrapper.find(selector('saving')).exists()).toBe(true)
    await vi.runAllTimersAsync()
    expect(persist).not.toHaveBeenCalled()
    await wrapper.setProps({ saving: false })
    expect(wrapper.get(selector('value')).attributes('disabled')).toBeUndefined()
  })

  it('disables an open editor and ignores commits while the page is saving', async () => {
    const wrapper = mountCell()
    const input = await typeValue(wrapper, '15')
    await wrapper.setProps({ saving: true })
    expect(input.attributes('disabled')).toBeDefined()
    await input.trigger('keydown', { key: 'ArrowUp' })
    await input.trigger('keydown', { key: 'Enter' })
    await input.trigger('blur')
    expect(update).not.toHaveBeenCalled()
    expect((input.element as HTMLInputElement).value).toBe('15')
  })

  it('lets page persistence finish and update its row after the cell unmounts', async () => {
    const request = deferred()
    let parentRow = account()
    const persist = vi.fn(async () => {
      parentRow = await request.promise
      return parentRow
    })
    const wrapper = mountCell()
    await wrapper.setProps({ persist })
    await wrapper.get(selector('increment')).trigger('click')
    wrapper.unmount()
    expect(persist).toHaveBeenCalledTimes(1)
    expect(persist).toHaveBeenCalledWith(7, 5)
    request.resolve(account({ load_factor: 5 }))
    await vi.runAllTimersAsync()
    expect(parentRow.load_factor).toBe(5)
    expect(wrapper.emitted('updated')).toBeUndefined()
    expect(update).not.toHaveBeenCalled()
  })
})
