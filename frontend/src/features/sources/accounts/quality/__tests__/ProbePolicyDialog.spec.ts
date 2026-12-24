import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ProbePolicyDialog from '../ProbePolicyDialog.vue'
import type { ProbeBank, ProbeBatchItem, ProbeBatchPreview, ProbeDefaults } from '../api'

// Exercise the actual API payloads, but never install a real HTTP client.
const client = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: client }))
vi.mock('@/api/admin/accounts', () => ({ getAntigravityDefaultModelMapping: vi.fn() }))

const root = '/admin/accounts/probe-'
const previewURL = root + 'plans/preview'
const applyURL = root + 'plans/apply'
const bank: ProbeBank = { id: 8, name: 'Logic', category: '', revision: 1, version: 'v1', updated_at: '', questions: [] }
const banks = [bank, { ...bank, id: 3, name: 'Math' }]
const saved: ProbeDefaults = { bank_ids: [3], model: 'saved-text', interval_minutes: 20, guard_enabled: true, revision: 7 }
const first = { bank_ids: [8], model: 'gpt-6.3-astra', interval_minutes: 3, guard_enabled: false }
const create: ProbeBatchItem = { account_id: 10, name: 'Fixture A', action: 'create', enabled: true, reason: '', interval_minutes: 20 }
const update: ProbeBatchItem = { ...create, account_id: 11, name: 'Fixture B', action: 'update', enabled: false, interval_minutes: 30 }
const skip: ProbeBatchItem = { ...update, account_id: 12, name: 'Fixture C', action: 'skip', reason: 'unknown' }
const result: ProbeBatchPreview = {
  items: [create, update, skip], change_id: 'review-1', creates: 1, updates: 1, skips: 1, daily_runs: 72
}
const existingOnly = { ...result, creates: 0, skips: 0, items: [update], daily_runs: 0 }
const selection = [10, 11, 12]

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

async function render(accountIds?: number[], open = true, locale = 'zh') {
  const common = { confirm: 'Confirm', cancel: 'Cancel', selectOption: 'Choose', loading: 'Loading' }
  const wrapper = mount(ProbePolicyDialog, {
    props: { open, accountIds }, attachTo: document.body,
    global: { plugins: [createI18n({ legacy: false, locale, messages: { zh: { common }, en: { common } } })] }
  })
  await flushPromises()
  return wrapper
}

const page = () => new DOMWrapper(document.body)
const minutes = () => page().get<HTMLInputElement>('input[id$="-minutes"]')
const control = (name: string) => page().get<HTMLButtonElement>('button[id$="-' + name + '"]')
function button(text: string) {
  const match = page().findAll<HTMLButtonElement>('button').find(b => b.text() === text)
  if (!match) throw Error('Missing button: ' + text + ' in ' + page().text())
  return match
}
async function click(label: string) {
  await button(label).trigger('click')
  await flushPromises()
}
async function enterModel(value: string) {
  await control('model').trigger('click')
  const search = page().get('input[role=combobox]')
  await search.setValue(value)
  await search.trigger('keydown', { key: 'Enter' })
}
async function addBank(id: number) {
  await control('bank').trigger('click')
  await flushPromises()
  await page().get<HTMLInputElement>('input[type="checkbox"][value="' + id + '"]').setValue(true)
  await click('完成')
}

afterEach(() => document.body.replaceChildren())
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  client.get.mockImplementation(async url => {
    if (url === root + 'defaults') return { data: saved }
    if (url === root + 'banks') return { data: banks }
    throw Error('Unexpected read')
  })
  client.put.mockImplementation(async (_, input) => ({ data: { ...input, revision: input.revision + 1 } }))
  client.post.mockResolvedValue({ data: result })
})

describe('global defaults', () => {
  it('only reads when open and saves the unsaved revision as defaults, without creating plans', async () => {
    client.get.mockResolvedValueOnce({ data: { ...saved, revision: 0 } })
    const wrapper = await render(undefined, false)
    expect(client.get).not.toHaveBeenCalled()
    await wrapper.setProps({ open: true })
    await flushPromises()
    expect(control('defaults').attributes('aria-selected')).toBe('true')
    expect(minutes().element.value).toBe('3')
    expect(control('model').text()).toContain(first.model)
    expect(control('bank').text()).toContain('Logic')
    expect(control('guard').attributes('aria-checked')).toBe('false')
    expect(page().text()).toContain('默认题库不能删除')
    await click('保存默认值')
    expect(client.put).toHaveBeenCalledWith(root + 'defaults', { ...first, revision: 0 })
    expect(wrapper.emitted('changed')).toHaveLength(1)
    await minutes().setValue('9')
    await click('保存默认值')
    expect(client.put).toHaveBeenLastCalledWith(root + 'defaults', { ...first, interval_minutes: 9, revision: 1 })
    expect(client.post).not.toHaveBeenCalled()
    await control('defaults').trigger('keydown', { key: 'End' })
    expect(control('all').attributes('aria-selected')).toBe('true')
    expect(minutes().element.value).toBe('9')
    await click('关闭')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('keeps temporary all-account settings separate from global edits and drops previews on tab changes', async () => {
    await render()
    await minutes().setValue('13')
    await control('all').trigger('click')
    expect(minutes().element.value).toBe('20')
    await enterModel('custom-text')
    await addBank(8)
    await control('guard').trigger('click')
    await click('预览变更')
    expect(client.post).toHaveBeenCalledWith(previewURL, {
      all_openai: true, account_ids: [], create_missing: true, interval_minutes: 20,
      bank_ids: [3, 8], model: 'custom-text', guard_enabled: false
    })
    expect(page().text()).toContain('Fixture A')
    await control('all').trigger('keydown', { key: 'Home' })
    expect(page().text()).not.toContain('Fixture A')
    expect(minutes().element.value).toBe('13')
    expect(control('model').text()).toContain('saved-text')
    expect(control('bank').text()).toContain('Math')
    expect(control('guard').attributes('aria-checked')).toBe('true')
    await control('all').trigger('click')
    expect(control('model').text()).toContain('custom-text')
    expect(button('预览变更').element.disabled).toBe(false)
    expect(client.put).not.toHaveBeenCalled()
  })

  it('does not replace settings with fallback defaults on a failed read, or accept a previous session’s response', async () => {
    const old = deferred<{ data: ProbeDefaults }>()
    client.get.mockReturnValueOnce(old.promise)
    const wrapper = await render()
    await wrapper.setProps({ open: false })
    client.get.mockRejectedValueOnce(new Error())
    await wrapper.setProps({ open: true })
    await flushPromises()
    expect(page().text()).toContain('无法读取全局默认值')
    expect(page().text()).not.toContain('保存默认值')
    await click('重试')
    await minutes().setValue('15')
    old.resolve({ data: { ...saved, revision: 0 } })
    await flushPromises()
    expect(minutes().element.value).toBe('15')
    expect(control('model').text()).toContain(saved.model)
    expect(client.put).not.toHaveBeenCalled()
  })

  it('blocks saving stale banks or invalid values, and reloads explicitly on revision conflict', async () => {
    client.get.mockResolvedValueOnce({ data: { ...saved, bank_ids: [99] } })
    const wrapper = await render()
    expect(button('保存默认值').element.disabled).toBe(true)
    expect(control('bank').text()).toContain('99')
    await control('bank').trigger('click')
    await flushPromises()
    await page().get('input[value="99"]').setValue(false)
    await page().get('input[value="8"]').setValue(true)
    await click('完成')
    for (const invalid of ['', '2', '3.5', '3e2', '1441']) {
      await minutes().setValue(invalid)
      expect(button('保存默认值').element.disabled).toBe(true)
    }
    await minutes().setValue('1440')
    await enterModel('gpt-image-1')
    expect(button('保存默认值').element.disabled).toBe(true)
    await enterModel('test-text')
    client.put.mockRejectedValueOnce({ status: 409 })
    await click('保存默认值')
    expect(client.put).toHaveBeenCalledWith(root + 'defaults', { ...saved, model: 'test-text', bank_ids: [8], interval_minutes: 1440 })
    expect(wrapper.emitted('changed')).toBeUndefined()
    expect(minutes().element.value).toBe('1440')
    await click('重新载入')
    expect(minutes().element.value).toBe('20')
    expect(client.put).toHaveBeenCalledTimes(1)
  })
})

describe('scoped preview and explicit cost approval', () => {
  it('locks selection, shows all actions and server daily estimate, and applies only once with the reviewed snapshot', async () => {
    const wrapper = await render(selection)
    expect(page().find('[role=tablist]').exists()).toBe(false)
    expect(page().text()).toContain('已勾选 3 个账号')
    expect(page().text()).not.toContain('保存默认值')
    await click('预览变更')
    const input = {
      all_openai: false, account_ids: selection, create_missing: true, interval_minutes: 20,
      model: 'saved-text', bank_ids: [3], guard_enabled: true
    }
    expect(client.post).toHaveBeenCalledWith(previewURL, input)
    expect(page().findAll('dd').map(value => value.text())).toEqual(['1', '1', '1', '72'])
    expect(page().findAll('li').map(row => row.text())).toEqual([
      'Fixture A新建并启用', 'Fixture B改间隔30 → 20 分钟 · 保持关闭', 'Fixture C跳过上次结果待核对'
    ])
    expect(page().text()).toContain('仅统计本次新建和改间隔后仍启用的计划')
    await click('核对费用')
    expect(page().findAll('[role=dialog]')).toHaveLength(2)
    const confirm = page().findAll('[role=dialog]')[1]
    expect(confirm.text()).toContain('预计每天 72 次请求')
    expect(confirm.text()).toContain('自动隔离 · 开启')
    expect(confirm.text()).toContain('Math')
    await click('取消')
    expect(client.post).toHaveBeenCalledTimes(1)
    await click('核对费用')
    const write = deferred<{ data: ProbeBatchPreview }>()
    client.post.mockReturnValueOnce(write.promise)
    const submit = button('确认费用并应用').element
    submit.click()
    submit.click()
    await flushPromises()
    expect(client.post).toHaveBeenCalledTimes(2)
    expect(client.post).toHaveBeenLastCalledWith(applyURL, { ...input, change_id: 'review-1', confirm_cost: true })
    expect(minutes().element.disabled).toBe(true)
    expect(wrapper.emitted('changed')).toBeUndefined()
    write.resolve({ data: result })
    await flushPromises()
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(client.put).not.toHaveBeenCalled()
    expect(page().text()).not.toContain('核对费用')
  })

  it('confirms temporary multi-bank settings for all OpenAI accounts without overwriting defaults', async () => {
    const wrapper = await render()
    await control('all').trigger('click')
    await addBank(8)
    await enterModel('temporary-text')
    await control('guard').trigger('click')
    await click('预览变更')
    await click('核对费用')
    const dialog = page().findAll('[role=dialog]')[1]
    expect(dialog.text()).toContain('全部 OpenAI 账号')
    expect(dialog.text()).toContain('temporary-text')
    expect(dialog.text()).toContain('自动隔离 · 关闭')
    expect(dialog.findAll('li').map(item => item.text())).toEqual(['Math · v1', 'Logic · v1'])
    await click('确认费用并应用')
    expect(client.post).toHaveBeenLastCalledWith(applyURL, {
      ...client.post.mock.calls[0][1], all_openai: true, account_ids: [], create_missing: true,
      model: 'temporary-text', bank_ids: [3, 8], guard_enabled: false, change_id: 'review-1', confirm_cost: true
    })
    expect(wrapper.emitted('changed')).toHaveLength(1)
    await control('defaults').trigger('click')
    expect(control('model').text()).toContain('saved-text')
    expect(control('guard').attributes('aria-checked')).toBe('true')
    expect(client.put).not.toHaveBeenCalled()
  })

  it('changes intervals without a bank or model, even if banks fail to load, and confirms a zero estimate', async () => {
    client.get.mockResolvedValueOnce({ data: { ...saved, model: '' } }).mockRejectedValueOnce(new Error())
    client.post.mockResolvedValue({ data: existingOnly })
    await render([11])
    expect(button('预览变更').element.disabled).toBe(true)
    await control('create').trigger('click')
    expect(page().find('button[id$="-model"]').exists()).toBe(false)
    await minutes().setValue('1440')
    await click('预览变更')
    const input = {
      all_openai: false, account_ids: [11], interval_minutes: 1440, create_missing: false,
      bank_ids: [], model: '', guard_enabled: false
    }
    expect(client.post).toHaveBeenCalledWith(previewURL, input)
    await click('核对费用')
    expect(page().text()).toContain('预计每天 0 次请求')
    expect(page().text()).not.toContain('仅新建计划使用')
    await click('确认费用并应用')
    expect(client.post).toHaveBeenLastCalledWith(applyURL, { ...input, change_id: result.change_id, confirm_cost: true })
  })

  it('invalidates the previous result on each edit and when selection changes during cost approval', async () => {
    const wrapper = await render(selection)
    for (const edit of [
      () => minutes().setValue('7'), () => enterModel('custom-text'), () => addBank(8),
      () => control('guard').trigger('click'), () => control('create').trigger('click')
    ]) {
      await click('预览变更')
      expect(page().text()).toContain('核对费用')
      await edit()
      expect(page().text()).not.toContain('核对费用')
    }
    await control('create').trigger('click')
    await click('预览变更')
    await click('核对费用')
    await wrapper.setProps({ accountIds: [11] })
    expect(page().findAll('[role=dialog]')).toHaveLength(1)
    expect(page().text()).not.toContain('Fixture A')
    expect(client.post.mock.calls.every(([url]) => url === previewURL)).toBe(true)
  })

  it('discards late previews after edits, even if reverted, as well as requests from a closed dialog', async () => {
    const stale = deferred<{ data: ProbeBatchPreview }>()
    client.post.mockReturnValueOnce(stale.promise)
    const wrapper = await render(selection)
    await click('预览变更')
    await minutes().setValue('4')
    await minutes().setValue('20')
    stale.resolve({ data: result })
    await flushPromises()
    expect(page().text()).not.toContain('核对费用')
    const old = deferred<{ data: ProbeBatchPreview }>()
    client.post.mockReturnValueOnce(old.promise)
    await click('预览变更')
    await wrapper.setProps({ open: false })
    await wrapper.setProps({ open: true, accountIds: undefined })
    await flushPromises()
    old.resolve({ data: result })
    await flushPromises()
    expect(control('defaults').attributes('aria-selected')).toBe('true')
    expect(page().text()).not.toContain('Fixture A')
  })

  it('requires another preview and confirmation after 409 and never replays an uncertain write', async () => {
    const wrapper = await render(selection)
    await click('预览变更')
    await click('核对费用')
    client.post.mockRejectedValueOnce({ status: 409 })
    await click('确认费用并应用')
    expect(client.post).toHaveBeenCalledTimes(2)
    expect(page().text()).toContain('预览已失效')
    expect(page().text()).not.toContain('核对费用')
    client.post.mockResolvedValueOnce({ data: { ...result, change_id: 'review-2' } })
    await click('重新预览')
    await click('核对费用')
    expect(client.post).toHaveBeenCalledTimes(3)
    client.post.mockRejectedValueOnce(new Error())
    await click('确认费用并应用')
    expect(client.post).toHaveBeenLastCalledWith(applyURL, expect.objectContaining({ change_id: 'review-2' }))
    expect(page().text()).toContain('不要重复提交')
    expect(page().text()).not.toContain('核对费用')
    expect(client.post).toHaveBeenCalledTimes(4)
    expect(wrapper.emitted('changed')).toBeUndefined()
  })

  it('never promotes empty or invalid selections to all accounts', async () => {
    const wrapper = await render([])
    expect(button('预览变更').element.disabled).toBe(true)
    for (const id of [0, -1, 1.1, Number.MAX_SAFE_INTEGER + 1]) {
      await wrapper.setProps({ accountIds: [1, id] })
      expect(button('预览变更').element.disabled).toBe(true)
    }
    expect(client.post).not.toHaveBeenCalled()
  })

  function fleet(start: number, size: number, changeID: string, more = false) {
    const items = Array.from({ length: size }, (_, index) => ({
      ...create, account_id: index + start, name: 'Row-' + (index + start)
    }))
    return {
      items, creates: size, updates: 0, skips: 0, daily_runs: size * 72, change_id: changeID,
      ...(more && { next_after_id: start + size - 1 })
    }
  }

  it('automatically splits a selection and requests one approval before applying all parts in order', async () => {
    const ids = Array.from({ length: 10_001 }, (_, i) => i + 1)
    const a = fleet(1, 10_000, 'first')
    const b = fleet(10_001, 1, 'second')
    client.post.mockResolvedValueOnce({ data: a }).mockResolvedValueOnce({ data: b })
    const wrapper = await render(ids)
    expect(page().text()).toContain('自动分为 2 批')
    expect(page().text()).not.toContain('每批最多')
    await click('预览变更')
    const inputs = client.post.mock.calls.map(([, data]) => data)
    expect(inputs.map(x => x.account_ids.length)).toEqual([10_000, 1])
    expect(inputs[1].account_ids).toEqual([10_001])
    expect(inputs.every(x => x.all_openai === false)).toBe(true)
    expect(page().findAll('dd').map(v => v.text())).toEqual(['10001', '0', '0', '720072'])
    await click('核对费用')
    expect(page().text()).toContain('确认后分 2 批')
    expect(page().text()).toContain('预计每天 720072 次请求')
    expect(client.post).toHaveBeenCalledTimes(2)
    const firstWrite = deferred<{ data: ProbeBatchPreview }>()
    client.post.mockReturnValueOnce(firstWrite.promise).mockResolvedValueOnce({ data: b })
    await click('确认费用并应用')
    expect(page().text()).toContain('正在处理第 1 / 2 批')
    expect(client.post).toHaveBeenCalledTimes(3)
    expect(client.post).toHaveBeenLastCalledWith(applyURL, { ...inputs[0], change_id: 'first', confirm_cost: true })
    firstWrite.resolve({ data: a })
    await flushPromises()
    expect(client.post).toHaveBeenLastCalledWith(applyURL, { ...inputs[1], change_id: 'second', confirm_cost: true })
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(page().text()).toContain('已处理 10001 个账号')
  })

  it('follows the all-account cursor and applies the full selection even when filtering the last page', async () => {
    const a = fleet(21, 10_000, 'first', true)
    const b = fleet(10_025, 1, 'second')
    client.post.mockResolvedValueOnce({ data: a }).mockResolvedValueOnce({ data: b })
      .mockResolvedValueOnce({ data: a }).mockResolvedValueOnce({ data: b })
    await render()
    await control('all').trigger('click')
    await click('预览变更')
    expect(client.post.mock.calls[0][1]).not.toHaveProperty('after_account_id')
    expect(client.post.mock.calls[1][1]).toEqual({ ...client.post.mock.calls[0][1], after_account_id: 10_020 })
    expect(page().text()).toContain('自动分为 2 批')
    await page().get('input[type=search]').setValue('Row-10025')
    expect(page().findAll('li')).toHaveLength(1)
    await click('核对费用')
    await click('确认费用并应用')
    expect(client.post.mock.calls.map(([url]) => url)).toEqual([previewURL, previewURL, applyURL, applyURL])
    expect(client.post.mock.calls[2][1]).toEqual({ ...client.post.mock.calls[0][1], confirm_cost: true, change_id: 'first' })
    expect(client.post.mock.calls[3][1]).toEqual({ ...client.post.mock.calls[1][1], confirm_cost: true, change_id: 'second' })
    expect(page().text()).toContain('已处理 10001 个账号')
  })

  it.each([409, 504])('preserves completed batches and only re-previews unconfirmed IDs after %i', async status => {
    const a = fleet(1, 10_000, 'first', true)
    const b = fleet(10_001, 1, 'second')
    const revised = { ...b, change_id: 'revised' }
    client.post.mockResolvedValueOnce({ data: a }).mockResolvedValueOnce({ data: b })
      .mockResolvedValueOnce({ data: a }).mockRejectedValueOnce({ status })
      .mockResolvedValueOnce({ data: revised }).mockResolvedValueOnce({ data: revised })
    const wrapper = await render()
    await control('all').trigger('click')
    await click('预览变更')
    await click('核对费用')
    await click('确认费用并应用')
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(page().get('[role=alert]').text()).toContain(status === 409 ? '剩余 1 个需重新预览' : '本批提交结果未确认')
    expect(client.post).toHaveBeenCalledTimes(4)
    await click('核对剩余账号')
    expect(client.post).toHaveBeenLastCalledWith(previewURL, expect.objectContaining({ all_openai: false, account_ids: [10_001] }))
    expect(page().text()).toContain('已处理 10000 个 · 剩余 1 个账号')
    await click('核对费用')
    expect(client.post).toHaveBeenCalledTimes(5)
    await click('确认费用并应用')
    expect(client.post).toHaveBeenLastCalledWith(applyURL, expect.objectContaining({ account_ids: [10_001], change_id: 'revised' }))
    expect(page().text()).toContain('已处理 10001 个账号')
  })

  it('recognizes a lost acknowledgement when the remaining intervals already match', async () => {
    const a = fleet(1, 10_000, 'first', true)
    const b = fleet(10_001, 1, 'second')
    const checked = { ...b, items: [{ ...skip, account_id: 10_001, reason: 'unchanged' }], creates: 0, skips: 1, daily_runs: 0 }
    client.post.mockResolvedValueOnce({ data: a }).mockResolvedValueOnce({ data: b })
      .mockResolvedValueOnce({ data: a }).mockRejectedValueOnce(new Error('lost')).mockResolvedValueOnce({ data: checked })
    await render()
    await control('all').trigger('click')
    await click('预览变更')
    await click('核对费用')
    await click('确认费用并应用')
    await click('核对剩余账号')
    expect(page().text()).toContain('已核对 10001 个账号')
    expect(page().text()).toContain('无需再次提交')
    expect(page().text()).not.toContain('核对费用')
    expect(client.post.mock.calls.map(([url]) => url)).toEqual([previewURL, previewURL, applyURL, applyURL, previewURL])
  })

  it('previews all 10,000 selected accounts, pages just 50 rows at a time and applies the unfiltered snapshot', async () => {
    const ids = Array.from({ length: 10_000 }, (_, index) => index + 1)
    const items = ids.map((id, index) => ({
      ...(index === 0 ? create : index === 1 ? update : skip), account_id: id, name: 'Row-' + id
    }))
    client.post.mockResolvedValue({ data: { ...result, items, skips: 9998 } })
    await render(ids)
    await click('预览变更')
    const rows = () => page().findAll('ul[aria-label="账号明细"] li')
    const stats = () => page().findAll('dd').map(field => field.text())
    const next = () => page().get<HTMLButtonElement>('button[aria-label="下一页"]')
    const previous = () => page().get<HTMLButtonElement>('button[aria-label="上一页"]')
    const search = page().get('input[type=search]')
    expect(client.post.mock.calls[0][1].account_ids).toEqual(ids)
    expect(stats()).toEqual(['1', '1', '9998', '72'])
    expect(page().text()).toContain('不保证实际吞吐量')
    expect(page().text()).toContain('共 10000 个账号')
    expect(page().get('nav').text()).toContain('1 / 200')
    expect(previous().element.disabled).toBe(true)
    expect(rows()).toHaveLength(50)
    expect(rows()[49].text()).toContain('Row-50')
    await next().trigger('click')
    expect(rows()).toHaveLength(50)
    expect(rows()[0].text()).toContain('Row-51')
    await click('末页')
    expect(rows()).toHaveLength(50)
    expect(rows()[49].text()).toContain('Row-10000')
    expect(next().element.disabled).toBe(true)
    await previous().trigger('click')
    expect(page().get('nav').text()).toContain('199 / 200')
    await click('首页')
    expect(previous().element.disabled).toBe(true)
    await search.setValue('没有匹配')
    expect(rows()).toHaveLength(0)
    expect(page().text()).toContain('没有匹配的账号或动作')
    await search.setValue('ROW-10000')
    expect(rows()).toHaveLength(1)
    expect(rows()[0].text()).toContain('Row-10000')
    await search.setValue('改间隔')
    expect(rows()).toHaveLength(1)
    expect(rows()[0].text()).toContain('Row-2')
    expect(page().text()).toContain('匹配 1 个账号，应用范围不变')
    expect(stats()).toEqual(['1', '1', '9998', '72'])
    expect(client.post).toHaveBeenCalledTimes(1)
    await click('核对费用')
    const dialog = page().findAll('[role=dialog]')[1]
    expect(dialog.text()).toContain('已勾选 10000 个账号')
    expect(dialog.text()).toContain('跳过 9998')
    expect(dialog.text()).toContain('不保证实际吞吐量')
    await click('确认费用并应用')
    expect(client.post).toHaveBeenLastCalledWith(applyURL, {
      ...client.post.mock.calls[0][1], account_ids: ids, change_id: result.change_id, confirm_cost: true
    })
  })

  it('keeps the outer scroller and totals in place when the last page is short', async () => {
    const items = Array.from({ length: 51 }, (_, i) => ({ ...update, account_id: i + 1, name: 'Fixture ' + (i + 1) }))
    client.post.mockResolvedValue({ data: { ...existingOnly, items, updates: items.length } })
    const wrapper = await render(items.map(row => row.account_id))
    await click('预览变更')
    const panel = page().get<HTMLElement>('[id$="-panel"]').element
    const list = page().get<HTMLUListElement>('ul[aria-label="账号明细"]').element
    const summary = page().get('dl').element
    panel.scrollTop = 315
    list.scrollTop = 440
    await page().get('button[aria-label="下一页"]').trigger('click')
    expect(list.scrollTop).toBe(0)
    expect(list.children).toHaveLength(1)
    expect(list.textContent).toContain('Fixture 51')
    await wrapper.setProps({ accountIds: items.map(row => row.account_id) })
    expect(page().get('nav').text()).toContain('2 / 2')
    expect(page().get('[id$="-panel"]').element).toBe(panel)
    expect(panel.scrollTop).toBe(315)
    expect(page().get('dl').element).toBe(summary)
    expect(page().findAll('dd').map(field => field.text())).toEqual(['0', '51', '0', '0'])
    await page().get('button[aria-label="上一页"]').trigger('click')
    expect(list.children).toHaveLength(50)
    expect(panel.scrollTop).toBe(315)
    expect(client.post).toHaveBeenCalledTimes(1)
  })

  it('discards malformed or incomplete continuations without accepting partial results', async () => {
    await render()
    await control('all').trigger('click')
    const first = fleet(1, 10_000, 'a', true)
    for (const last of [fleet(10_000, 1, 'b'), fleet(10_001, 0, 'b'), fleet(10_001, 1, 'b', true)]) {
      client.post.mockResolvedValueOnce({ data: first }).mockResolvedValueOnce({ data: last })
      await click('预览变更')
      expect(page().get('[role=alert]').text()).toContain('无法获取完整预览')
      expect(page().text()).not.toContain('核对费用')
    }
    client.post.mockResolvedValueOnce({ data: first }).mockRejectedValueOnce({ status: 503 })
    await click('预览变更')
    expect(page().get('[role=alert]').text()).toContain('无法获取完整预览')
    expect(page().text()).not.toContain('核对费用')
    expect(client.post.mock.calls.every(([url]) => url === previewURL)).toBe(true)
  })

  it('stops reading more pages when the draft changes', async () => {
    const stale = deferred<{ data: ProbeBatchPreview }>()
    client.post.mockReturnValueOnce(stale.promise)
    await render()
    await control('all').trigger('click')
    await click('预览变更')
    await minutes().setValue('4')
    stale.resolve({ data: fleet(1, 10_000, 'first', true) })
    await flushPromises()
    expect(client.post).toHaveBeenCalledTimes(1)
    expect(page().text()).not.toContain('核对费用')
  })

  it('translates every skip reason and never requests confirmation for a no-op batch', async () => {
    const reasons = ['unsupported', 'unavailable', 'busy', 'unknown', 'paused', 'no_plan', 'unchanged', 'model_unavailable']
    const items = reasons.map((reason, i) => ({ ...skip, account_id: i + 1, reason }))
    client.post.mockResolvedValue({ data: { items, creates: 0, updates: 0, skips: items.length, daily_runs: 0, change_id: '' } })
    await render(items.map(row => row.account_id), true, 'en')
    await click('Preview changes')
    expect(page().findAll('li')).toHaveLength(items.length)
    expect(page().text()).not.toContain('reason.')
    expect(page().text()).toContain('Model unavailable')
    expect(page().text()).toContain('No changes to apply.')
    expect(page().text()).not.toContain('Review costs')
    await click('Edit settings')
    expect(page().find('li').exists()).toBe(false)
  })

  it('fails closed on incomplete, unbound or out-of-scope previews', async () => {
    await render(selection)
    for (const invalid of [
      { ...result, items: [create] }, { ...result, change_id: '' },
      { ...result, items: [create, update, { ...skip, account_id: 19 }] }
    ]) {
      client.post.mockResolvedValueOnce({ data: invalid })
      await click('预览变更')
      expect(page().text()).toContain('无法获取完整预览')
      expect(page().text()).not.toContain('核对费用')
    }
  })
})
