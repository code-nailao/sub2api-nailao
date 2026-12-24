import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, reactive } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { type Team, type Usage, teams, teamAPI } from './api'
import { canEditMember, useResource, useTeams } from './state'
import { invitationCode, rememberInvitation, takeInvitation } from './invite'
import { transferAttempt, uncertain } from './wallet'
import { usageCsv } from './usage'
import TeamUsage from './TeamUsage.vue'
import TeamKeys from './TeamKeys.vue'
import TeamMembers from './TeamMembers.vue'

const { get, post, patch } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, post, patch } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 1 } }) }))
vi.mock('./ActionDialog.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('./SecretDialog.vue', () => ({ default: { template: '<div />' } }))

const team = { id: 7, name: 'Studio', status: 'active', my_status: 'active', my_role: 'member' } as Team
const sample = { id: 1, username: 'Sample', model: 'Sample', user_id: 1, created_at: new Date().toISOString() } as Usage
const global = { plugins: [createI18n({ legacy: false, locale: 'en' })] }
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
})
afterEach(() => vi.restoreAllMocks())

describe('team directory', () => {
  it('isolates active choices by account and never restores an unavailable membership', async () => {
    const auth = reactive({ user: {id: 1}, isAuthenticated: true, isSimpleMode: false })
    const scope = effectScope()
    const inactive = { ...team, id: 8, my_status: 'suspended' }
    get.mockResolvedValue({ data: { enabled: true, teams: [team, inactive] } })
    const directory = scope.run(() => useTeams(auth as Parameters<typeof useTeams>[0]))!
    await directory.refresh()
    expect(get).toHaveBeenCalledTimes(1)
    expect(directory.choices.map(t => t.id)).toEqual([team.id])
    directory.choose(8)
    expect(localStorage.length).toBe(0)
    directory.choose(team.id)
    expect(localStorage.length).toBe(1)
    auth.user.id++
    expect(directory.current).toBeUndefined()
    await directory.refresh()
    get.mockResolvedValueOnce({ data: { enabled: false, teams: [team] } })
    await directory.refresh()
    expect(directory.enabled).toBe(false)
    expect(directory.choices).toEqual([])
    expect(localStorage.length).toBe(1)
    scope.stop()
  })

  it('discards late responses and clears stale data on access loss', async () => {
    const scope = effectScope()
    let complete!: (value: number) => void
    const read = vi.fn().mockReturnValueOnce(new Promise(resolve => { complete = resolve })).mockResolvedValueOnce(2)
    const result = scope.run(() => useResource(read))!
    const slow = result.load()
    await result.load()
    complete(1)
    await slow
    expect(result.value).toBe(2)
    read.mockRejectedValueOnce({ status: 403 })
    await result.load()
    expect(result.error).toBe('forbidden')
    expect(result.value).toBeUndefined()
    scope.stop()
  })

  it('keeps invitation codes out of URLs and browser storage on API calls', async () => {
    const code = crypto.randomUUID()
    rememberInvitation('/teams#invite=' + code)
    expect(takeInvitation()).toBe(code)
    expect(takeInvitation()).toBe('')
    expect(invitationCode('/teams?invite=' + code)).toBe('')
    post.mockResolvedValue({data: {}})
    await teams.preview(code)
    await teams.join(code)
    expect(post.mock.calls).toEqual([
      ['/teams/invitations/preview', {token: code}], ['/teams/invitations/accept', {token: code}],
    ])
    expect(localStorage.length).toBe(0)
  })
})

describe('team permissions and wallet', () => {
  it('protects the owner and peer administrators', () => {
    expect(canEditMember('owner','owner')).toBe(false)
    expect(canEditMember('admin','admin')).toBe(false)
    expect(canEditMember('owner','admin')).toBe(true)
    expect(canEditMember('admin','member')).toBe(true)
    expect(canEditMember('member','member')).toBe(false)
    expect(canEditMember(undefined,'member')).toBe(false)
  })

  it('does not render private member fields or manager controls to a regular member', async () => {
    get.mockResolvedValue({data: [
      {user_id: 2, username: 'Lead', email: 'PRIVATE', quota_period: 'weekly', role: 'owner', status: 'active'},
      {user_id: 3, username: 'Suspended', role: 'member', status: 'suspended'},
    ]})
    const view = mount(TeamMembers, {props: {team}, global})
    await flushPromises()
    expect(view.text()).toContain('Lead')
    expect(view.text()).not.toMatch(/PRIVATE|Weekly|Edit|Remove|Suspended/)
  })

  it('requires server grants to edit or delete and excludes the raw key from the list', async () => {
    const entry = { id: 1, user_id: 1, name: 'Shared', key: 'PRIVATE', status: 'active', quota: 1 }
    get.mockResolvedValue({data: {pages: 1, total: 3, items: [
      entry, { ...entry, id: 2, can_edit: true, can_rotate: true }, { ...entry, id: 3, can_edit: true, can_delete: true, status: 'disabled' },
    ]}})
    const view = mount(TeamKeys, { props: {team}, global })
    await flushPromises()
    expect(view.text()).not.toContain('PRIVATE')
    expect(view.text()).not.toContain('Create key')
    const rows = view.findAll('.team-stack .team-row')
    expect(rows[0].findAll('button')).toHaveLength(0)
    expect(rows[1].findAll('button').map(b => b.text())).toEqual(['Edit','Disable','Rotate key'])
    expect(rows[2].findAll('button').map(b => b.text())).toEqual(['Delete key'])
    await rows[1].get('button').trigger('click')
    const limit = view.get('input[type=number]')
    expect(limit.attributes('max')).toBe('1')
    expect(Number(limit.attributes('min'))).toBeGreaterThan(0)
  })

  it('rotates through the scoped credential endpoint without sending any secret', async () => {
    post.mockResolvedValueOnce({ data: { id: 2 } })
    await teamAPI(team.id).rotate(2)
    expect(post).toHaveBeenCalledWith('/teams/7/api-keys/2/rotate', undefined)
  })

  it('only repeats a transfer with the same reference and explicit confirmation', async () => {
    const attempt = transferAttempt('deposit', 1, '')
    expect(uncertain({status: 0})).toBe(true)
    expect(uncertain({status: 503})).toBe(true)
    expect(uncertain({status: 403})).toBe(false)
    post.mockRejectedValueOnce({status: 0}).mockResolvedValueOnce({data: {idempotent_replay: true}})
    const send = () => teamAPI(team.id).move(attempt.action, attempt.payload(''))
    await expect(send()).rejects.toEqual({status: 0})
    expect(post).toHaveBeenCalledTimes(1)
    await expect(send()).resolves.toMatchObject({idempotent_replay: true})
    expect(post.mock.calls[0]).toEqual(post.mock.calls[1])
    expect(post.mock.calls[0][0]).toBe('/teams/7/wallet/deposit')
    expect(transferAttempt('deposit', 1, '').payload('').ref_id).not.toEqual(attempt.payload('').ref_id)
  })
})

describe('team usage', () => {
  it('neutralizes formula cells and escapes quotes in CSV', () => {
    const csv = usageCsv([{ ...sample, username: ' =1+1', model: '+a,"b"' }])
    expect(csv).toContain("\u0022' =1+1\u0022")
    expect(csv).toContain("\u0022'+a,\u0022\u0022b\u0022\u0022\u0022")
  })

  it('rechecks access before export and never downloads after access loss or navigation', async () => {
    const page = { data: { items: [sample], page: 1, pages: 1, total: 1 } }
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    get.mockResolvedValueOnce(page).mockResolvedValueOnce({data: {members: []}})
    const view = mount(TeamUsage, { props: {team}, global })
    await flushPromises()
    expect(view.findAll('input[type=number]')).toHaveLength(1)
    const exportButton = view.findAll('button').find(button => button.text().includes('CSV'))!
    get.mockRejectedValueOnce({ status: 403 })
    await exportButton.trigger('click')
    await flushPromises()
    expect(get.mock.calls[2]).toEqual(get.mock.calls[0])
    expect(view.get('[role=alert]').text()).toContain('Access denied')
    let resolve!: (value: typeof page) => void
    get.mockReturnValueOnce(new Promise(done => { resolve = done }))
    await exportButton.trigger('click')
    view.unmount()
    resolve(page)
    await flushPromises()
    expect(click).not.toHaveBeenCalled()
  })
})
