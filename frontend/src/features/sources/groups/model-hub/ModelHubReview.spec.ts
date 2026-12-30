import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n, loadScopes } from '@/i18n/runtime'
import type { ReviewTask } from './api'
import ModelHubReview from './ModelHubReview.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({
  default: {
    props: ['controller'],
    template: '<button v-if="controller.visible.value" data-test="cancel-step-up" @click="controller.onCancel()">Cancel</button>'
  }
}))

const pending: ReviewTask = {
  id: 'local-task', group_id: 1, model: 'fixture', capability: 'video',
  state: 'review', has_upstream_id: false, created_at: '2026-01-01T00:00:00Z',
  reason: 'receipt_pending', hold: 0
}
const linked = { ...pending, id: 'linked-task', has_upstream_id: true }
const endpoint = '/admin/model-hub/review'

enableAutoUnmount(afterEach)
afterEach(() => vi.resetAllMocks())

function page(items: ReviewTask[], next_cursor = '') {
  return { data: { items, next_cursor } }
}

async function open(items: ReviewTask[] = [pending], locale: 'zh' | 'en' = 'zh', cursor = '') {
  await loadScopes(locale, ['core', 'admin/groups'])
  i18n.global.locale.value = locale
  api.get.mockResolvedValueOnce(page(items, cursor))
  const panel = mount(ModelHubReview, { global: { plugins: [i18n] } })
  await flushPromises()
  expect(api.get).toHaveBeenCalledWith(endpoint)
  return panel
}

describe('Model Hub task review', () => {
  it.each([
    ['zh', '冻结余额'],
    ['en', 'On hold (credits)']
  ] as const)('labels the hold in site credits in %s', async (locale, label) => {
    const panel = await open([pending], locale)
    expect(panel.get('article .tabular-nums').text()).toBe(label + ' 0')
  })

  it('follows opaque cursors, rereads previous pages and refreshes from the newest tasks', async () => {
    const cursor = 'older+/='
    const panel = await open([pending], 'zh', cursor)
    const prev = () => panel.get('nav button:first-child')
    const next = () => panel.get('nav button:last-child')
    expect(prev().attributes('disabled')).toBeDefined()
    expect(next().text()).toBe('下一页')
    api.get.mockResolvedValueOnce(page([linked], 'last'))
    await next().trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint, { params: { before: cursor } })
    expect(panel.text()).toContain(linked.id)
    expect(panel.text()).not.toContain(pending.id)
    expect(panel.get('[aria-current=page]').text()).toBe('2')
    api.get.mockResolvedValueOnce(page([]))
    await next().trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint, { params: { before: 'last' } })
    expect(next().attributes('disabled')).toBeDefined()
    expect(panel.text()).toContain('暂无待核验任务')
    api.get.mockResolvedValueOnce(page([{ ...linked, reason: 'changed' }]))
    await prev().trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint, { params: { before: cursor } })
    expect(panel.text()).toContain('changed')
    api.get.mockResolvedValueOnce(page([]))
    await panel.get('button').trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint)
    expect(panel.find('nav').exists()).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
  })

  it('blocks navigation during a draft or read and hides stale tasks on a failed page', async () => {
    const panel = await open([pending], 'en', 'older')
    await panel.get('article button').trigger('click')
    expect(panel.get('nav button:last-child').attributes('disabled')).toBeDefined()
    await panel.get('form button[type=button]').trigger('click')
    let finish!: (response: unknown) => void
    api.get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await panel.get('nav button:last-child').trigger('click')
    expect(panel.find('article').exists()).toBe(false)
    expect(panel.get('nav button:last-child').attributes('disabled')).toBeDefined()
    expect(api.get).toHaveBeenCalledTimes(2)
    finish(page([linked], 'older'))
    await flushPromises()
    expect(panel.get('[role=alert]').text()).toContain('Could not load tasks')
    expect(panel.find('nav').exists()).toBe(false)
    expect(panel.find('article').exists()).toBe(false)
    api.get.mockResolvedValueOnce(page([linked]))
    await panel.get('button').trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint)
    expect(panel.text()).toContain(linked.id)
  })

  it('clears cursor history after a review and reloads fresh decisions from the first page', async () => {
    const panel = await open([pending], 'zh', 'older')
    api.get.mockResolvedValueOnce(page([linked]))
    await panel.get('nav button:last-child').trigger('click')
    await flushPromises()
    await panel.get('article button').trigger('click')
    await panel.get('textarea').setValue('verify')
    await panel.get('input[type=checkbox]').setValue(true)
    api.post.mockResolvedValueOnce({ data: { ok: true } })
    api.get.mockResolvedValueOnce(page([pending]))
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.get).toHaveBeenLastCalledWith(endpoint)
    expect(panel.find('nav').exists()).toBe(false)
    expect(panel.text()).toContain(pending.id)
  })

  it('does not expose actions for a stale task outside the review queue', async () => {
    const panel = await open([{ ...linked, state: 'completed' }])
    expect(panel.get('[role=alert]').text()).toContain('读取待核验任务失败')
    expect(panel.find('article').exists()).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
  })

  it('links only with a task ID, reason and current confirmation, then reads the new status', async () => {
    const panel = await open([pending, linked])
    const [first, second] = panel.findAll('article')
    expect(first.text()).toContain('绑定任务号')
    expect(second.text()).toContain('查账')
    await first.get('button').trigger('click')
    expect(second.get('button').attributes('disabled')).toBeDefined()
    const reason = first.get('textarea')
    const upstream = first.get('input[type=text]')
    const checkbox = first.get('input[type=checkbox]')
    await reason.setValue('  matched  ')
    await upstream.setValue('  ')
    await first.get('form').trigger('submit')
    expect(api.post).not.toHaveBeenCalled()
    for (const id of ['invalid/id', '-leading', '_leading', 'x'.repeat(193)]) {
      await upstream.setValue(id)
      expect(checkbox.attributes('disabled')).toBeDefined()
    }
    for (const id of ['0', 'A', '0-_' + 'x'.repeat(189)]) {
      await upstream.setValue(id)
      expect(checkbox.attributes('disabled')).toBeUndefined()
    }
    await checkbox.setValue(true)
    await upstream.setValue('  reference  ')
    expect(first.get('button[type=submit]').attributes('disabled')).toBeDefined()
    await checkbox.setValue(true)
    api.post.mockResolvedValueOnce({ data: { ok: true } })
    api.get.mockResolvedValueOnce(page([{ ...pending, has_upstream_id: true }]))
    await first.get('form').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith(`${endpoint}/local-task`, {
      action: 'bind', upstream_id: 'reference', reason: 'matched'
    })
    expect(api.get).toHaveBeenCalledTimes(2)
    expect(panel.text()).toContain('查账')
    expect(panel.text()).not.toContain('绑定任务号')
  })

  it('checks a linked task without resubmitting or sending an amount', async () => {
    const panel = await open([linked], 'en')
    await panel.get('article button').trigger('click')
    expect(panel.text()).toContain('automatic settlement')
    expect(panel.find('input[type=text]').exists()).toBe(false)
    await panel.get('textarea').setValue('check receipt')
    await panel.get('input[type=checkbox]').setValue(true)
    let finish!: (result: unknown) => void
    api.post.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    api.get.mockResolvedValueOnce(page([linked]))
    const form = panel.get('form')
    await form.trigger('submit')
    await form.trigger('submit')
    expect(panel.emitted('busy')?.at(-1)).toEqual([true])
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith(`${endpoint}/linked-task`, {
      action: 'query', reason: 'check receipt'
    })
    finish({ data: { ok: true } })
    await flushPromises()
    expect(panel.emitted('busy')?.at(-1)).toEqual([false])
    expect(panel.text()).toContain('Review submitted')
    expect(panel.text()).toContain(linked.id)
    expect(panel.find('form').exists()).toBe(false)
  })

  it('requires explicit evidence of no charge and drops stale input before releasing a hold', async () => {
    const panel = await open()
    await panel.get('article button').trigger('click')
    await panel.get('input[type=text]').setValue('discard')
    await panel.get('textarea').setValue('discard')
    await panel.get('input[type=checkbox]').setValue(true)
    await panel.get('form button[type=button]').trigger('click')
    await panel.get('article .btn-ghost').trigger('click')
    expect(panel.text()).toContain('上游未收费')
    expect(panel.find('input[type=text]').exists()).toBe(false)
    expect(panel.get('textarea').element.value).toBe('')
    await panel.get('textarea').setValue('  ')
    expect(panel.get('input[type=checkbox]').attributes('disabled')).toBeDefined()
    await panel.get('textarea').setValue('verified')
    await panel.get('form').trigger('submit')
    expect(api.post).not.toHaveBeenCalled()
    await panel.get('input[type=checkbox]').setValue(true)
    api.post.mockResolvedValueOnce({ data: { ok: true } })
    api.get.mockRejectedValueOnce(new Error('offline'))
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith(`${endpoint}/local-task`, {
      action: 'release', reason: 'verified'
    })
    expect(panel.text()).toContain('已提交核验操作')
    expect(panel.get('[role=alert]').text()).toContain('读取待核验任务失败')
    expect(panel.find('article').exists()).toBe(false)
    api.get.mockResolvedValueOnce(page([]))
    await panel.get('button').trigger('click')
    await flushPromises()
    expect(panel.text()).toContain('暂无待核验任务')
    expect(api.post).toHaveBeenCalledTimes(1)
  })

  it('requires fresh confirmation after cancelling a step-up challenge', async () => {
    const panel = await open([linked])
    await panel.get('article button').trigger('click')
    await panel.get('textarea').setValue('review')
    await panel.get('input[type=checkbox]').setValue(true)
    api.post.mockRejectedValueOnce({ status: 403, reason: 'STEP_UP_REQUIRED' })
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(panel.emitted('busy')?.at(-1)).toEqual([true])
    await panel.get('[data-test=cancel-step-up]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(panel.emitted('busy')?.at(-1)).toEqual([false])
    expect(panel.get('button[type=submit]').attributes('disabled')).toBeDefined()
    expect(panel.get('textarea').element.value).toBe('review')
    expect(panel.find('[role=alert]').exists()).toBe(false)
  })

  it('blocks a review when step-up is unavailable without retrying', async () => {
    const panel = await open([linked])
    await panel.get('article button').trigger('click')
    await panel.get('textarea').setValue('review')
    await panel.get('input[type=checkbox]').setValue(true)
    api.post.mockRejectedValueOnce({ status: 403, reason: 'STEP_UP_TOTP_NOT_ENABLED' })
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(panel.get('[role=alert]').text()).toContain('二次验证')
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(panel.find('article').exists()).toBe(false)
  })

  it.each(['lost', 'invalid'])('withdraws all stale actions after a %s response', async result => {
    const panel = await open([linked])
    await panel.get('article button').trigger('click')
    await panel.get('textarea').setValue('review')
    await panel.get('input[type=checkbox]').setValue(true)
    if (result === 'lost') api.post.mockRejectedValueOnce(new Error('offline'))
    else api.post.mockResolvedValueOnce({ data: {} })
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(panel.get('[role=alert]').text()).toContain('勿重复提交')
    expect(panel.find('article').exists()).toBe(false)
    expect(api.get).toHaveBeenCalledTimes(1)
    api.get.mockResolvedValueOnce(page([linked]))
    await panel.get('button').trigger('click')
    await flushPromises()
    expect(panel.text()).toContain(linked.id)
    expect(panel.find('form').exists()).toBe(false)
    expect(api.post).toHaveBeenCalledTimes(1)
  })
})
