import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { type Hold, type Team, teamAPI } from './api'
import { resolution } from './holds'
import { transferJournal, validReceipt } from './wallet'
import TeamWallet from './TeamWallet.vue'
import TeamHolds from './TeamHolds.vue'
import TeamKeys from './TeamKeys.vue'
import TeamMembers from './TeamMembers.vue'
import Select from '@/components/common/Select.vue'

const { get, post, patch, success, refreshUser } = vi.hoisted(() =>
  ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), success: vi.fn(), refreshUser: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, post, patch } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 1, balance: 9 }, isAdmin: true, refreshUser }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: success, showError: vi.fn(), fetchPublicSettings: vi.fn() }) }))
vi.mock('./SecretDialog.vue', () => ({ default: { template: '<div />' } }))
vi.mock('./ActionDialog.vue', () => ({ default: {
  props: ['submit', 'disabled'],
  emits: ['done', 'close'],
  template: '<form @submit.prevent="submit().then(() => $emit(\'done\')).catch(() => {})"><slot /><button class="confirm" :disabled="disabled">Confirm</button></form>',
} }))

const global = { plugins: [createI18n({ legacy: false, locale: 'en' })] }
const team = { id: 7, my_role: 'owner', name: 'Studio' } as Team
const page = {data: {items: [], total: 0, page: 1, pages: 1}}
const receipt = { team_balance: 3, user_balance: 6, idempotent_replay: true }
const journal = transferJournal(1, team.id)
const pending = { action: 'deposit', amount: 3, ref_id: crypto.randomUUID() } as const

function deferred<T>() {
  let resolve!: (data: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { resolve, reject, promise }
}

function storageEvent(key = journal.key) {
  window.dispatchEvent(new StorageEvent('storage', { key }))
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  localStorage.setItem('auth_user', JSON.stringify({id: 1}))
  get.mockResolvedValue(page)
  refreshUser.mockResolvedValue({})
})
afterEach(() => {
  localStorage.clear()
  vi.restoreAllMocks()
})

describe('transfer receipts', () => {
  it('claims one operation per actor and team and strips unrelated data', async () => {
    const extra = { ...pending, note: 'PRIVATE', password: 'PRIVATE' }
    expect(journal.claim(extra, false)).toBe(true)
    expect(localStorage.getItem(journal.key)).not.toContain('PRIVATE')
    expect(transferJournal(2, team.id).read()).toBeUndefined()
    expect(transferJournal(1, team.id + 1).read()).toBeUndefined()
    const other = { ...pending, ref_id: crypto.randomUUID() }
    expect(journal.claim(other, false)).toBe(false)
    expect(journal.claim(other, true)).toBe(false)
    expect(journal.claim({ ...pending, amount: 1 }, true)).toBe(false)
    expect(journal.claim(pending, true, true)).toBe(true)
    journal.clear(other.ref_id)
    expect(journal.read()).toEqual(pending)
    post.mockResolvedValue({data: receipt})
    await teamAPI(team.id).receipt(extra)
    expect(post).toHaveBeenCalledWith('/teams/7/wallet/receipt', pending)
  })

  it('restores by read-only lookup on mount and refreshes both balances', async () => {
    journal.claim(pending, false)
    post.mockResolvedValueOnce({data: receipt})
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post.mock.calls[0][0]).toBe('/teams/7/wallet/receipt')
    expect(view.emitted('changed')).toHaveLength(1)
    expect(refreshUser).toHaveBeenCalledTimes(1)
    expect(journal.read()).toBeUndefined()
    expect(validReceipt({...receipt, idempotent_replay: false}, true)).toBe(false)
  })

  it.each([0, 403, 404, 409, 503])('never assumes transfer failure on a %s lookup error', async status => {
    journal.claim(pending, false)
    post.mockRejectedValueOnce({status})
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    expect(journal.read()).toEqual(pending)
    expect(view.findAll('button').map(b => b.text())).toEqual(['Check receipt'])
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('allows explicit retry only for a typed not-found and keeps the same reference', async () => {
    journal.claim(pending, false)
    post.mockRejectedValueOnce({status: 404, reason: 'TEAM_RECEIPT_NOT_FOUND'}).mockResolvedValueOnce({data: receipt})
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    await view.findAll('button').find(button => button.text() === 'Retry original transfer')!.trigger('click')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenLastCalledWith('/teams/7/wallet/deposit', {
      amount: pending.amount, ref_id: pending.ref_id, password: '', note: '',
    })
    expect(journal.read()).toBeUndefined()
  })

  it('blocks payment when a pending record is corrupt or the signed-in account changes', async () => {
    localStorage.setItem(journal.key, '{}')
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('Cannot verify')
    localStorage.removeItem(journal.key)
    localStorage.setItem('auth_user', JSON.stringify({id: 2}))
    await view.get('button').trigger('click')
    expect(view.get('[role=alert]').text()).toContain('Cannot verify')
    expect(post).not.toHaveBeenCalled()
  })
})

describe('wallet synchronization across tabs', () => {
  it.each(['success', 'missing'])('discards a late %s when the other window cleared the journal', async outcome => {
    const lookup = deferred<{data: typeof receipt}>()
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    post.mockReturnValueOnce(lookup.promise)
    journal.claim(pending, false)
    storageEvent()
    await flushPromises()
    expect(post.mock.calls).toEqual([['/teams/7/wallet/receipt', pending]])
    journal.clear(pending.ref_id)
    storageEvent()
    storageEvent()
    get.mockResolvedValueOnce({data: { ...page.data, total: 1, items: [{
      id: 1, action: 'deposit', amount: 3, team_balance_after: 3, actor_username: 'Updated',
      created_at: new Date().toISOString(),
    }] }})
    if (outcome === 'success') lookup.resolve({data: receipt})
    else lookup.reject({status: 404, reason: 'TEAM_RECEIPT_NOT_FOUND'})
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(refreshUser).toHaveBeenCalledTimes(2)
    expect(view.emitted('changed')).toHaveLength(2)
    expect(view.text()).toContain('Updated')
    expect(view.text()).not.toMatch(/Check receipt|Retry original transfer/)
    expect(success).not.toHaveBeenCalled()
  })

  it('reads the new reference after replacement, even without a delivered storage event', async () => {
    const first = deferred<{data: typeof receipt}>()
    const next = {...pending, ref_id: crypto.randomUUID(), action: 'withdraw' as const}
    journal.claim(pending, false)
    post.mockReturnValueOnce(first.promise).mockRejectedValueOnce({status: 404, reason: 'TEAM_RECEIPT_NOT_FOUND'})
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    journal.clear(pending.ref_id)
    journal.claim(next, false)
    first.resolve({data: receipt})
    await flushPromises()
    expect(post.mock.calls).toEqual([['/teams/7/wallet/receipt', pending], ['/teams/7/wallet/receipt', next]])
    expect(journal.read()).toEqual(next)
    expect(view.text()).toContain('Retry original transfer')
    expect(success).not.toHaveBeenCalled()
  })

  it('runs a trailing lookup for the same reference after another tab committed', async () => {
    const stale = deferred<never>()
    journal.claim(pending, false)
    post.mockReturnValueOnce(stale.promise).mockResolvedValueOnce({data: receipt})
    const view = mount(TeamWallet, {props: {team}, global})
    storageEvent()
    storageEvent()
    stale.reject({status: 404, reason: 'TEAM_RECEIPT_NOT_FOUND'})
    await flushPromises()
    expect(post.mock.calls).toEqual(Array(2).fill(['/teams/7/wallet/receipt', pending]))
    expect(journal.read()).toBeUndefined()
    expect(view.text()).not.toContain('Retry original transfer')
    expect(refreshUser).toHaveBeenCalledTimes(1)
  })

  it.each(['account', 'team', 'unmounted'])('ignores an outstanding lookup after %s changes', async change => {
    const first = deferred<{data: typeof receipt}>()
    journal.claim(pending, false)
    post.mockReturnValueOnce(first.promise)
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    if (change === 'account') {
      localStorage.setItem('auth_user', JSON.stringify({id: 2}))
      storageEvent('auth_user')
    } else if (change === 'team') {
      await view.setProps({team: {...team, id: 9}})
    } else view.unmount()
    first.resolve({data: receipt})
    await flushPromises()
    expect(journal.read()).toEqual(pending)
    expect(refreshUser).not.toHaveBeenCalled()
    expect(view.emitted('changed')).toBeUndefined()
    expect(success).not.toHaveBeenCalled()
  })

  it('invalidates older personal, team and ledger reads when a newer refresh wins', async () => {
    const slow = deferred<unknown>()
    get.mockReturnValueOnce(slow.promise)
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    const stale = view.emitted('changed')![0][0] as () => boolean
    expect(stale()).toBe(true)
    storageEvent(transferJournal(2, team.id).key)
    storageEvent(transferJournal(1, 8).key)
    expect(refreshUser).toHaveBeenCalledTimes(1)
    await view.vm.refresh()
    expect(refreshUser.mock.calls[0][0].aborted).toBe(true)
    expect(stale()).toBe(false)
    const fresh = view.emitted('changed')![1][0] as () => boolean
    expect(fresh()).toBe(true)
    slow.resolve({data: {...page.data, items: [{id: 2, actor_username: 'Stale'}]}})
    await flushPromises()
    expect(view.text()).not.toContain('Stale')
    view.unmount()
    expect(fresh()).toBe(false)
    expect(refreshUser.mock.calls[1][0].aborted).toBe(true)
  })

  it('keeps a single claim through step-up and a lost response, then looks up the receipt only', async () => {
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'Deposit')!.trigger('click')
    await view.get('input[type=number]').setValue(3)
    post.mockRejectedValueOnce({status: 403, reason: 'STEP_UP_REQUIRED'})
      .mockRejectedValueOnce({status: 0}).mockResolvedValueOnce({data: receipt})
    await view.get('form').trigger('submit')
    await flushPromises()
    const id = journal.read()?.ref_id
    expect(id).toBeTruthy()
    expect(journal.claim(pending, false)).toBe(false)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(post.mock.calls.map(([path]) => path)).toEqual([
      '/teams/7/wallet/deposit', '/teams/7/wallet/deposit', '/teams/7/wallet/receipt',
    ])
    expect(post.mock.calls.every(([, body]) => body.ref_id === id)).toBe(true)
    expect(journal.read()).toBeUndefined()
    expect(success).toHaveBeenCalledTimes(1)
  })

  it.each([false, true])('cancels only a fresh challenge, preserving earlier uncertainty (retry=%s)', async retry => {
    if (retry) {
      journal.claim(pending, false)
      post.mockRejectedValueOnce({status: 404, reason: 'TEAM_RECEIPT_NOT_FOUND'})
    }
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    await view.findAll('button').find(b => b.text() === (retry ? 'Retry original transfer' : 'Deposit'))!.trigger('click')
    if (!retry) await view.get('input[type=number]').setValue(3)
    post.mockRejectedValueOnce({status: 403, reason: 'STEP_UP_REQUIRED'})
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(journal.read()).toBeDefined()
    view.getComponent({name: 'ActionDialog'}).vm.$emit('close')
    await flushPromises()
    expect(journal.read()).toEqual(retry ? {...pending, retried: true} : undefined)
    expect(post.mock.calls.filter(([path]) => path.endsWith('/deposit'))).toHaveLength(1)
  })

  it('preserves a peer retry when the first tab cancels its earlier step-up', async () => {
    const view = mount(TeamWallet, {props: {team}, global})
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'Deposit')!.trigger('click')
    await view.get('input[type=number]').setValue(3)
    post.mockRejectedValueOnce({status: 403, reason: 'STEP_UP_REQUIRED'}).mockRejectedValueOnce({status: 0})
    await view.get('form').trigger('submit')
    await flushPromises()
    const record = journal.read()!
    expect(transferJournal(1, team.id).claim(record, true)).toBe(true)
    view.getComponent({name: 'ActionDialog'}).vm.$emit('close')
    await flushPromises()
    expect(journal.read()?.ref_id).toBe(record.ref_id)
    expect(view.text()).toContain('Check receipt')
    expect(post.mock.calls.map(([path]) => path)).toEqual(['/teams/7/wallet/deposit', '/teams/7/wallet/receipt'])
  })
})

describe('cumulative quota adjustment', () => {
  it('only submits the higher cumulative quota for a member and never reconciles on save', async () => {
    get.mockResolvedValueOnce({data: [{
      user_id: 2, username: 'Creator', role: 'member', status: 'active', quota_period: 'none',
      quota_limit: 3, quota_used: 2, joined_at: new Date().toISOString(),
    }]})
    const view = mount(TeamMembers, {props: {team}, global})
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'Edit')!.trigger('click')
    expect(view.text()).toContain('A site admin must still reconcile')
    await view.get('input[type=number]').setValue(4)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(patch.mock.calls).toEqual([['/teams/7/members/2', {quota_limit: 4}]])
    expect(post).not.toHaveBeenCalled()
  })
})

describe('team group availability', () => {
  it('checks the team intersection again and clears a selection after a rate change', async () => {
    get.mockResolvedValueOnce(page)
      .mockResolvedValueOnce({data: [{id: 1, name: 'Shared', platform: 'openai', rate_multiplier: 1, group_version: 'original'}]})
      .mockResolvedValueOnce({data: [{id: 1, name: 'Shared', platform: 'openai', rate_multiplier: 2, group_version: 'original'}]})
    const view = mount(TeamKeys, {props: {team}, global})
    await flushPromises()
    await view.get('button').trigger('click')
    await flushPromises()
    await view.get('input').setValue('Demo')
    view.getComponent(Select).vm.$emit('update:modelValue', 1)
    await flushPromises()
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(get.mock.calls.slice(1).map(call => call[0])).toEqual(['/teams/7/groups', '/teams/7/groups'])
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    expect(view.get('.confirm').attributes('disabled')).toBeDefined()
    expect(post).not.toHaveBeenCalled()
  })
})

describe('hold evidence', () => {
  it('requires server authorization and a supported phase on an open hold', () => {
    const hold = {state: 'held', can_reconcile: true, phase: 'reserved'} as Hold
    expect(resolution(hold)).toBe('releaseHint')
    expect(resolution({...hold, phase: 'recorded'})).toBe('settleHint')
    for (const phase of ['sent', 'unknown', 'legacy_unknown', 'unexpected']) expect(resolution({...hold, phase})).toBeUndefined()
    expect(resolution({...hold, can_reconcile: false})).toBeUndefined()
    expect(resolution({...hold, state: 'settled'})).toBeUndefined()
  })

  it('rechecks audit details after a conflict without repeating reconciliation', async () => {
    const hold = {id: crypto.randomUUID(), team_id: team.id, amount: 1, phase: 'failed', state: 'held', can_reconcile: true, events: []}
    const list = {data: {items: [hold], total: 1, page: 1, pages: 1}}
    get.mockResolvedValueOnce(list).mockResolvedValueOnce({data: hold})
      .mockResolvedValueOnce({data: {...hold, phase: 'unknown', can_reconcile: false}}).mockResolvedValueOnce(list)
    post.mockRejectedValueOnce({status: 409})
    const view = mount(TeamHolds, {props: {teamId: team.id}, global})
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'View details')!.trigger('click')
    await flushPromises()
    expect(post).not.toHaveBeenCalled()
    await view.findAll('button').find(b => b.text() === 'Reconcile hold')!.trigger('click')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('/admin/teams/7/holds/' + hold.id + '/reconcile', {})
    expect(view.text()).toContain('Insufficient evidence')
    expect(view.text()).not.toContain('Reconcile hold')
    expect(get.mock.calls[2][0]).toEqual(get.mock.calls[1][0])
  })
})
