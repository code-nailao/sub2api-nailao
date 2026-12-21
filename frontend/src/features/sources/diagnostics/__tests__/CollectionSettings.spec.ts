import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import CollectionSettings from '../CollectionSettings.vue'
import type { CollectionSettingsData } from '../settingsApi'

const { get, put } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, put } }))

const endpoint = '/admin/connections/collection'
const rules = {
  normal_percent: 1,
  slow_seconds: 10,
  critical_seconds: 30,
  retention_hours: 24,
  capacity: 500_000
}
const activeFocus = { focus_account_id: 42, focus_until: '2099-01-03T12:00:00Z' }
const updatedAt = '2099-01-03T11:30:00Z'

function response(overrides: Partial<CollectionSettingsData> = {}) {
  return {
    data: {
      ...rules,
      version: 3,
      focus_account_id: null,
      focus_until: null,
      stats: {
        filtered: 11, limited: 12, queue_dropped: 13, write_failed: 14,
        written: 12_345, evicted: 15, expired: 0, updated_at: updatedAt
      },
      ...overrides
    } satisfies CollectionSettingsData
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

function render(props: { show?: boolean; accountId?: number } = {}, teleportStub = true) {
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: {
      en: { common: { selectOption: 'Select', searchPlaceholder: 'Search', noOptionsFound: 'No options' } },
      zh: { common: { selectOption: '请选择', searchPlaceholder: '搜索', noOptionsFound: '无选项' } }
    }
  })
  const view = mount(CollectionSettings, {
    props: { show: true, ...props },
    attachTo: document.body,
    global: { plugins: [i18n], stubs: { teleport: teleportStub } }
  })
  return { view, i18n }
}

type View = ReturnType<typeof render>['view']

const field = (view: View, name: string) => view.get<HTMLInputElement>(`input[id$="-${name}"]`)

async function choose(view: View, name: string, label: string) {
  await view.get(`button[id$="-${name}"]`).trigger('click')
  const option = view.findAll('[role=option]').find(item => item.text() === label)
  expect(option).toBeDefined()
  await option!.trigger('click')
}

function press(target: EventTarget, key: string, shiftKey = false) {
  const event = new KeyboardEvent('keydown', { key, shiftKey, bubbles: true, cancelable: true })
  target.dispatchEvent(event)
  return event
}

enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())
afterEach(() => document.body.replaceChildren())

describe('collection settings', () => {
  it('loads only when shown and presents the settings and sitewide totals in both languages', async () => {
    const pending = deferred<ReturnType<typeof response>>()
    get.mockReturnValueOnce(pending.promise)
    const { view, i18n } = render({ show: false, accountId: 71 })
    expect(get).not.toHaveBeenCalled()
    expect(view.find('[role=dialog]').exists()).toBe(false)

    await view.setProps({ show: true })
    expect(get).toHaveBeenCalledTimes(1)
    expect(get).toHaveBeenCalledWith(endpoint, { signal: expect.any(AbortSignal) })
    expect(view.get('[role=status]').text()).toBe('Loading collection settings…')
    expect(view.get('button[type=submit]').attributes('disabled')).toBeDefined()
    expect(field(view, 'capacity').element.disabled).toBe(true)

    pending.resolve(response({ normal_percent: 0, capacity: 525_000 }))
    await flushPromises()
    expect(field(view, 'normal_percent').element.value).toBe('0')
    expect(field(view, 'capacity').element.value).toBe('525000')
    expect(field(view, 'focus_account_id').element.value).toBe('71')
    expect(field(view, 'focus_account_id').element.disabled).toBe(true)
    expect(view.get('dl').findAll('dd').map(value => value.text())).toEqual(['12,345', '11', '12', '13', '14', '15', '0'])
    expect(view.get('time').attributes('datetime')).toBe(updatedAt)
    expect(view.text()).toContain('Sitewide totals combine hourly counts for roughly the last 24 hours')
    expect(view.text()).toContain('HTTP POST Responses requests, including compact')

    i18n.global.locale.value = 'zh'
    await flushPromises()
    expect(view.get('h3').text()).toBe('采集设置')
    expect(view.text()).toContain('预算限流')
    expect(view.text()).toContain('概率未选中')
    expect(view.text()).toContain('通常延迟约 1 分钟')
    expect(view.get('button[type=submit]').text()).toBe('保存')
    expect(get).toHaveBeenCalledTimes(1)

    put.mockResolvedValueOnce(response({ version: 4, normal_percent: 0, capacity: 525_000 }))
    await view.get('form').trigger('submit')
    expect(put).toHaveBeenCalledWith(endpoint, {
      ...rules, version: 3, normal_percent: 0, capacity: 525_000
    }, { signal: expect.any(AbortSignal) })
  })

  it('omits both focus fields for an ordinary save and blocks duplicate writes while saving', async () => {
    const pending = deferred<ReturnType<typeof response>>()
    get.mockResolvedValueOnce(response(activeFocus))
    put.mockReturnValueOnce(pending.promise)
    const { view } = render({ accountId: 71 })
    await flushPromises()

    expect(field(view, 'focus_account_id').element.value).toBe('')
    expect(view.text()).toContain('Boosted account 42')
    expect(view.get(`time[datetime="${activeFocus.focus_until}"]`).exists()).toBe(true)
    await field(view, 'normal_percent').setValue('100')
    await view.get('button[type=submit]').trigger('click')
    await view.get('form').trigger('submit')
    expect(put).toHaveBeenCalledTimes(1)
    expect(put).toHaveBeenCalledWith(endpoint, {
      ...rules, version: 3, normal_percent: 100
    }, { signal: expect.any(AbortSignal) })
    expect(view.get('button[type=submit]').element).toHaveProperty('disabled', true)
    expect(view.get('.modal-footer .btn-secondary').element).toHaveProperty('disabled', true)
    press(document, 'Escape')
    expect(view.emitted('close')).toBeUndefined()

    pending.resolve(response({ ...activeFocus, version: 4, normal_percent: 100 }))
    await flushPromises()
    expect(view.emitted('saved')).toEqual([[]])
    expect(view.emitted('close')).toEqual([[]])
  })

  it('starts a boost only after choosing the action and sends the prefilled account and chosen duration', async () => {
    get.mockResolvedValueOnce(response())
    put.mockResolvedValueOnce(response({ ...activeFocus, version: 4, focus_account_id: 71 }))
    const { view } = render({ accountId: 71 })
    await flushPromises()
    expect(put).not.toHaveBeenCalled()

    await choose(view, 'focus_action', 'Start boost')
    expect(field(view, 'focus_account_id').element.disabled).toBe(false)
    await choose(view, 'focus_minutes', '60 min')
    await view.get('form').trigger('submit')
    await flushPromises()

    expect(put).toHaveBeenCalledTimes(1)
    expect(put).toHaveBeenCalledWith(endpoint, {
      ...rules, version: 3, focus_account_id: 71, focus_minutes: 60
    }, { signal: expect.any(AbortSignal) })
    expect(view.emitted('saved')).toHaveLength(1)
  })

  it.each([
    { action: 'Replace boost', id: 71, minutes: 5 },
    { action: 'Stop boost', id: 0, minutes: 0 }
  ])('sends the explicit action for $action', async ({ action, id, minutes }) => {
    get.mockResolvedValueOnce(response(activeFocus))
    put.mockResolvedValueOnce(response({ version: 4 }))
    const { view } = render({ accountId: 71 })
    await flushPromises()
    await choose(view, 'focus_action', action)
    if (id) {
      await field(view, 'focus_account_id').setValue(String(id))
      await choose(view, 'focus_minutes', '5 min')
    }
    await view.get('form').trigger('submit')

    expect(put).toHaveBeenCalledTimes(1)
    expect(put).toHaveBeenCalledWith(endpoint, {
      ...rules, version: 3, focus_account_id: id, focus_minutes: minutes
    }, { signal: expect.any(AbortSignal) })
  })

  it('rejects incomplete, fractional and out-of-range values and focuses the first invalid input', async () => {
    get.mockResolvedValueOnce(response())
    const { view } = render()
    await flushPromises()

    const examples = [
      ['normal_percent', ''], ['normal_percent', '101'], ['normal_percent', '1.5'], ['normal_percent', '1e2'],
      ['slow_seconds', '0'], ['slow_seconds', '121'],
      ['critical_seconds', '10'], ['critical_seconds', '601'],
      ['retention_hours', '0'], ['retention_hours', '169'],
      ['capacity', '49999'], ['capacity', '2000001']
    ] as const
    for (const [name, invalid] of examples) {
      const input = field(view, name)
      await input.setValue(invalid)
      await view.get('form').trigger('submit')
      expect(input.attributes('aria-invalid')).toBe('true')
      expect(document.activeElement).toBe(input.element)
      if (name === 'critical_seconds' && invalid === '10') {
        expect(document.getElementById(input.attributes('aria-describedby')!)?.textContent)
          .toBe('Must exceed the slow threshold.')
      }
      await input.setValue(String(rules[name]))
    }

    await choose(view, 'focus_action', 'Start boost')
    for (const invalidId of ['', '0', '-1', '1e2', '9007199254740993']) {
      await field(view, 'focus_account_id').setValue(invalidId)
      await view.get('form').trigger('submit')
      expect(field(view, 'focus_account_id').attributes('aria-invalid')).toBe('true')
    }
    expect(put).not.toHaveBeenCalled()
  })

  it('requires a reload on 409 and uses the reloaded version for the next explicit save', async () => {
    get.mockResolvedValueOnce(response()).mockResolvedValueOnce(response({ version: 8, retention_hours: 36 }))
    put.mockRejectedValueOnce({ status: 409, message: 'internal-diagnostic' }).mockResolvedValueOnce(response({ version: 9 }))
    const { view } = render()
    await flushPromises()
    await field(view, 'retention_hours').setValue('48')
    await view.get('form').trigger('submit')
    await flushPromises()

    expect(view.get('[role=alert]').text()).toBe('Collection settings have changed. Reload before editing again.')
    expect(field(view, 'retention_hours').element.disabled).toBe(true)
    expect(view.text()).not.toContain('internal-diagnostic')
    await view.get('form').trigger('submit')
    expect(put).toHaveBeenCalledTimes(1)
    expect(view.emitted('saved')).toBeUndefined()

    await view.get('.modal-footer .btn-primary').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(2)
    expect(field(view, 'retention_hours').element.value).toBe('36')
    expect(put).toHaveBeenCalledTimes(1)

    await view.get('form').trigger('submit')
    expect(put).toHaveBeenLastCalledWith(endpoint, {
      ...rules, version: 8, retention_hours: 36
    }, { signal: expect.any(AbortSignal) })
  })

  it('uses local error text for read and write failures and retains the draft on a failed save', async () => {
    get.mockRejectedValueOnce({ status: 503, message: 'internal-diagnostic' })
      .mockResolvedValueOnce(response({ stats: { ...response().data.stats, updated_at: null } }))
    const { view } = render({ accountId: 71 })
    await flushPromises()
    expect(view.get('[role=alert]').text()).toBe('Could not load collection settings. Reload to try again.')
    expect(view.text()).not.toContain('internal-diagnostic')
    expect(view.find('button[type=submit]').exists()).toBe(false)
    await view.get('.modal-footer .btn-primary').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('No update time yet')

    await choose(view, 'focus_action', 'Start boost')
    await field(view, 'focus_account_id').setValue('72')
    const errors = [
      [400, 'Some settings are invalid. Check the values and try again.'],
      [404, 'The boost account does not exist. Check the account ID.'],
      [503, 'Could not save collection settings. Try again.']
    ] as const
    for (const [status, message] of errors) {
      put.mockRejectedValueOnce({ status, message: 'internal-diagnostic' })
      await view.get('form').trigger('submit')
      await flushPromises()
      expect(view.get('[role=alert]').text()).toBe(message)
      expect(field(view, 'focus_account_id').element.value).toBe('72')
      expect(view.text()).not.toContain('internal-diagnostic')
      expect(view.emitted('saved')).toBeUndefined()
    }
  })

  it('aborts an unfinished read on cancel and ignores its late result after reopening', async () => {
    const pending = deferred<ReturnType<typeof response>>()
    get.mockReturnValueOnce(pending.promise).mockResolvedValueOnce(response({ retention_hours: 72 }))
    const { view } = render({ accountId: 71 })
    const signal = get.mock.lastCall?.[1].signal as AbortSignal
    await view.get('.modal-footer .btn-secondary').trigger('click')
    expect(signal.aborted).toBe(true)
    expect(view.emitted('close')).toHaveLength(1)

    await view.setProps({ show: false })
    await view.setProps({ show: true, accountId: 72 })
    await flushPromises()
    pending.resolve(response({ ...activeFocus, retention_hours: 24 }))
    await flushPromises()

    expect(field(view, 'retention_hours').element.value).toBe('72')
    expect(field(view, 'focus_account_id').element.value).toBe('72')
    expect(get).toHaveBeenCalledTimes(2)
    expect(put).not.toHaveBeenCalled()
  })

  it('ignores an old save completion when the parent closes and reopens the dialog', async () => {
    const pending = deferred<ReturnType<typeof response>>()
    get.mockResolvedValueOnce(response()).mockResolvedValueOnce(response({ version: 7, retention_hours: 72 }))
    put.mockReturnValueOnce(pending.promise)
    const { view } = render()
    await flushPromises()
    await view.get('form').trigger('submit')
    const signal = put.mock.lastCall?.[2].signal as AbortSignal

    await view.setProps({ show: false })
    await view.setProps({ show: true })
    await flushPromises()
    pending.resolve(response({ version: 4 }))
    await flushPromises()

    expect(signal.aborted).toBe(true)
    expect(field(view, 'retention_hours').element.value).toBe('72')
    expect(view.emitted('saved')).toBeUndefined()
    expect(view.emitted('close')).toBeUndefined()
  })

  it('supports keyboard selection, confines focus and returns it to the opener', async () => {
    const opener = document.body.appendChild(document.createElement('button'))
    opener.focus()
    get.mockResolvedValueOnce(response())
    const { view } = render({ show: false }, false)
    await view.setProps({ show: true })
    await flushPromises()

    const dialog = document.querySelector('[role=dialog]')!
    const first = dialog.querySelector<HTMLInputElement>('input[id$="-normal_percent"]')!
    const submit = dialog.querySelector<HTMLButtonElement>('button[type=submit]')!
    submit.focus()
    expect(press(submit, 'Tab').defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(first)
    expect(press(first, 'Tab', true).defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(submit)

    const action = dialog.querySelector<HTMLButtonElement>('button[id$="-focus_action"]')!
    action.focus()
    press(action, 'ArrowDown')
    await flushPromises()
    const list = document.querySelector('[role=listbox]')!
    expect(document.activeElement).toBe(list)

    press(list, 'ArrowDown')
    press(list, 'Enter')
    await flushPromises()
    expect(action.textContent).toContain('Start boost')
    expect(document.activeElement).toBe(action)
    press(action, 'Escape')
    expect(view.emitted('close')).toHaveLength(1)
    await view.setProps({ show: false })
    expect(document.activeElement).toBe(opener)
  })
})
