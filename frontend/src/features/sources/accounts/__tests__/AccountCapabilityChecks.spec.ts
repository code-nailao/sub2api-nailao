import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import AccountTestModal from '@/components/admin/account/AccountTestModal.vue'
import type { Account } from '@/types'
import zh from '@/i18n/locales/zh/admin/accounts'
import en from '@/i18n/locales/en/admin/accounts'

const { getAvailableModels } = vi.hoisted(() => ({ getAvailableModels: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { getAvailableModels } } }))
vi.mock('@/api/client', () => ({ buildApiUrl: (path: string) => path }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({
    t: (key: string, params?: { turns?: number }) =>
      key.replace('admin.accounts.capability.', '') + (params?.turns ? ':' + params.turns : '')
  })
}))

const preview = {
  route_id: 'test-route',
  model: 'effective-model',
  protocol: 'responses',
  busy: false,
  results: [
    { capability: 'image', status: 'untested' },
    { capability: 'audio_wav', status: 'untested' },
    { capability: 'persistent', status: 'untested', limitation: 'astra_only' }
  ]
}
const success = (data = preview) => ({ ok: true, json: async () => ({ code: 0, data }) })
const fetchMock = vi.fn()
const wrappers: VueWrapper[] = []
const select = {
  props: ['modelValue', 'options', 'disabled'],
  emits: ['update:modelValue'],
  template: `<select :value="modelValue" :disabled="disabled" @change="$emit('update:modelValue', $event.target.value)">
    <option v-for="o in options" :key="o.id || o.value" :value="o.id || o.value">{{ o.label || o.display_name }}</option>
  </select>`
}
async function open(platform = 'openai') {
  const account = { id: 7, platform, type: 'apikey', name: 'Mock', status: 'active' } as Account
  const wrapper = mount(AccountTestModal, {
    props: { show: false, account },
    global: { stubs: {
      BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
      Icon: true, Select: select, TextArea: true
    } }
  })
  wrappers.push(wrapper)
  await wrapper.setProps({ show: true })
  await flushPromises()
  return wrapper
}
async function enter() {
  const wrapper = await open()
  expect(fetchMock).not.toHaveBeenCalled()
  await wrapper.findAll('select')[1].setValue('capability')
  await flushPromises()
  return wrapper
}
const run = 'section button.btn-primary'
const consent = 'section input[type=checkbox]'
const image = 'section input[value=image]'
async function confirm(wrapper: VueWrapper) {
  await wrapper.get(image).setValue(true)
  await wrapper.get(consent).setValue(true)
}

describe('Manual account checks in the admin test modal', () => {
  beforeEach(() => {
    getAvailableModels.mockResolvedValue([{ id: 'alias' }, { id: 'other' }])
    vi.stubGlobal('localStorage', { getItem: () => 'fixture' })
    vi.stubGlobal('fetch', fetchMock.mockReset().mockResolvedValue(success()))
  })
  afterEach(() => {
    for (const wrapper of wrappers.splice(0)) wrapper.unmount()
    vi.unstubAllGlobals()
  })

  it('opens read only, requires one capability and fresh cost consent, then sends only the previewed selection', async () => {
    const wrapper = await enter()
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock).toHaveBeenCalledWith('/admin/accounts/7/test?model_id=alias', expect.objectContaining({ method: 'GET' }))
    expect(wrapper.text()).toContain('effective-model')
    expect(wrapper.text()).toContain('Responses')
    expect(wrapper.text()).toContain('limit.astra_only')
    expect(wrapper.text()).not.toContain('admin.accounts.startTest')
    expect(wrapper.findAll('input[type=radio]')).toHaveLength(2)
    expect(wrapper.get(run).attributes('disabled')).toBeDefined()
    await confirm(wrapper)
    await wrapper.get('input[value=audio_wav]').setValue(true)
    expect(wrapper.get(run).attributes('disabled')).toBeDefined()
    await wrapper.get(consent).setValue(true)
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(fetchMock).toHaveBeenCalledTimes(2)
    const [url, init] = fetchMock.mock.calls[1]
    expect(url).toBe('/admin/accounts/7/test')
    expect(init.method).toBe('POST')
    expect(init.redirect).toBe('error')
    expect(init.headers['X-Admin-UI-Request']).toBe('1')
    expect(JSON.parse(init.body)).toEqual({
      mode: 'capability', capability: 'audio_wav', confirm_cost: true,
      model_id: 'alias', protocol: 'responses', route_id: 'test-route'
    })
    expect(wrapper.get(run).attributes('disabled')).toBeDefined()
    await wrapper.get('section button.btn-secondary').trigger('click')
    expect(fetchMock.mock.calls[2][1].method).toBe('GET')
  })

  it.each([
    ['audio_mp3', 1, ''],
    ['clock_call', 1, 'callOnly'],
    ['clock', 2, 'clockReading'],
    ['video_read_call', 1, 'callOnly'],
    ['video', 3, 'clientVideo'],
    ['video_audio', 3, 'clientVideo'],
    ['persistent', 1, 'activation'],
    ['persistent_disabled', 1, 'activation']
  ] as const)('discloses the budget and evidence for %s and confirms only that selection', async (capability, turns, hint) => {
    const check = { capability, status: 'untested', max_turns: turns }
    const results = [preview.results[0], check]
    fetchMock.mockResolvedValueOnce(success({ ...preview, results }))
    const wrapper = await enter()
    expect(wrapper.find('details').exists()).toBe(false)
    await confirm(wrapper)
    await wrapper.get(`input[value=${capability}]`).setValue(true)
    expect(wrapper.get(run).attributes('disabled')).toBeDefined()
    expect(wrapper.get('[aria-live=polite]').text()).toContain('budget:' + turns)
    if (hint) expect(wrapper.get('[aria-live=polite]').text()).toContain(hint)
    await wrapper.get(consent).setValue(true)
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(JSON.parse(fetchMock.mock.calls[1][1].body)).toEqual({
      mode: 'capability', capability, confirm_cost: true, confirm_max_turns: turns,
      model_id: 'alias', protocol: 'responses', route_id: 'test-route'
    })
    expect(wrapper.get(run).attributes('disabled')).toBeDefined()
    for (const copy of [en, zh]) {
      expect(copy.accounts.capability.kind).toHaveProperty(capability)
      if (hint) expect(copy.accounts.capability).toHaveProperty(hint)
      expect(copy.accounts.capability.budget).toContain('{turns}')
    }
  })

  it('never presents a partial result or activation marker as a passing answer', async () => {
    const results = [
      { capability: 'video', status: 'unknown', stage: 'metadata', turns: 2 },
      { capability: 'video_audio', status: 'wrong_answer', stage: 'frames', turns: 3 },
      { capability: 'clock', status: 'wrong_answer', stage: 'client_clock', turns: 2 },
      { capability: 'persistent', status: 'unknown', stage: 'no_activation', turns: 1 },
      { capability: 'persistent_disabled', status: 'wrong_answer', stage: 'activated', turns: 1 }
    ].map((row) => ({ ...row, checked_at: new Date().toISOString(), duration_ms: 42 }))
    fetchMock.mockResolvedValueOnce(success({ ...preview, results }))
    const wrapper = await enter()
    for (const { stage, turns } of results) {
      expect(wrapper.text()).toContain('stage.' + stage)
      expect(wrapper.text()).toContain('attempted:' + turns)
      for (const copy of [en, zh]) expect(copy.accounts.capability.stage).toHaveProperty(stage)
    }
    expect(wrapper.text()).not.toContain('status.passed')
    expect(wrapper.text()).toContain('status.unknown')
    expect(wrapper.text()).toContain('status.wrong_answer')
    const expired = { ...results[2], stage: 'hosted_clock', status: 'passed', expires_at: new Date(0).toISOString() }
    fetchMock.mockResolvedValueOnce(success({ ...preview, results: [expired] }))
    await wrapper.get('section button.btn-secondary').trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('stage.hosted_clock')
    expect(wrapper.text()).not.toContain('status.passed')
  })

  it('hides the previous tool result during a fresh check and does not auto-submit a follow-up', async () => {
    const results = [{
      capability: 'clock', max_turns: 2, status: 'passed', stage: 'hosted_clock',
      checked_at: new Date().toISOString(), turns: 1, duration_ms: 850
    }]
    fetchMock.mockResolvedValueOnce(success({ ...preview, results }))
    const wrapper = await enter()
    expect(wrapper.text()).toContain('stage.hosted_clock')
    await wrapper.get('input[value=clock]').setValue(true)
    await wrapper.get(consent).setValue(true)
    fetchMock.mockImplementationOnce(() => new Promise(() => {}))
    await wrapper.get(run).trigger('click')
    expect(wrapper.text()).not.toContain('stage.hosted_clock')
    expect(wrapper.text()).not.toContain('850 ms')
    expect(wrapper.text()).not.toContain('status.passed')
    await wrapper.setProps({ show: false })
    expect(fetchMock.mock.calls[1][1].signal.aborted).toBe(true)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('cannot double click, aborts on close and does not replay an uncertain submission', async () => {
    const wrapper = await enter()
    await confirm(wrapper)
    fetchMock.mockImplementationOnce(() => new Promise(() => {}))
    const button = wrapper.get(run)
    await Promise.all([button.trigger('click'), button.trigger('click')])
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(wrapper.findAll('select').every((s) => s.attributes('disabled') !== undefined)).toBe(true)
    await wrapper.setProps({ show: false })
    expect(fetchMock.mock.calls[1][1].signal.aborted).toBe(true)
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.find('section').exists()).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it.each([[401, 'interrupted'], [409, 'changed'], [429, 'limited'], [502, 'interrupted']])(
    'clears stale results on HTTP %s without retrying', async (status, message) => {
      const wrapper = await enter()
      await confirm(wrapper)
      fetchMock.mockResolvedValueOnce({ ok: false, status })
      await wrapper.get(run).trigger('click')
      await flushPromises()
      expect(wrapper.get('[role=alert]').text()).toBe(message)
      expect(wrapper.find(run).exists()).toBe(false)
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })

  it('drops a late read after changing models and clears consent', async () => {
    let resolveFirst!: (result: unknown) => void
    fetchMock.mockReturnValueOnce(new Promise((resolve) => { resolveFirst = resolve }))
    const wrapper = await enter()
    await wrapper.findAll('select')[0].setValue('other')
    await flushPromises()
    resolveFirst(success({ ...preview, model: 'stale' }))
    await flushPromises()
    expect(wrapper.text()).not.toContain('stale')
    expect(fetchMock.mock.calls[0][1].signal.aborted).toBe(true)
    await confirm(wrapper)
    await wrapper.findAll('select')[0].setValue('alias')
    await flushPromises()
    expect(wrapper.get(run).attributes('disabled')).toBeDefined()
    expect(fetchMock.mock.calls.every(([, init]) => init.method === 'GET')).toBe(true)
  })

  it('distinguishes current evidence, cooldown, expiry and limitations in both locales', async () => {
    const checked = new Date().toISOString()
    const results = ['passed', 'wrong_answer', 'error', 'unknown', 'rejected', 'untested'].map((status, index) => ({
      capability: ['image', 'audio_wav', 'audio_pcm', 'image_wav', 'clock_call', 'video_read_call'][index],
      status, checked_at: checked, duration_ms: 123, http_status: 200,
      retry_at: new Date(Date.now() + 300000).toISOString()
    }))
    fetchMock.mockResolvedValueOnce(success({ ...preview, results, protocol: 'chat_completions' }))
    const wrapper = await enter()
    expect(wrapper.text()).toContain('Chat Completions')
    expect(wrapper.text()).toContain('123 ms')
    expect(wrapper.text()).toContain('cooling')
    for (const { status } of results) {
      expect(wrapper.text()).toContain(`status.${status}`)
      for (const copy of [en, zh]) expect(copy.accounts.capability.status).toHaveProperty(status)
    }
    expect(wrapper.get(image).attributes('disabled')).toBeDefined()
    const expired = { ...results[0], expires_at: new Date(0).toISOString() }
    fetchMock.mockResolvedValueOnce(success({ ...preview, results: [expired] }))
    await wrapper.get('section button.btn-secondary').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('expired')
    expect(wrapper.text()).not.toContain('status.passed')
  })

  it('shows an uncertain timeout and never retries a failed network request', async () => {
    const timeout = { capability: 'image', status: 'unknown', timed_out: true, duration_ms: 20000 }
    fetchMock.mockResolvedValueOnce(success({ ...preview, results: [timeout] }))
    const wrapper = await enter()
    expect(wrapper.text()).toContain('timeout')
    await confirm(wrapper)
    fetchMock.mockRejectedValueOnce(new TypeError('network unavailable'))
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toBe('interrupted')
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('does not offer a run for an untestable account or another platform', async () => {
    fetchMock.mockResolvedValueOnce(success({ ...preview, route_id: '', results: [preview.results[2]] }))
    const wrapper = await enter()
    expect(wrapper.find(run).exists()).toBe(false)
    expect(wrapper.get('details').attributes('open')).toBeDefined()
    const other = await open('anthropic')
    expect(other.find('option[value=capability]').exists()).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
