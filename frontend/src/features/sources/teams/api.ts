import { apiClient } from '@/api/client'
import type { GroupPlatform } from '@/types'

export type Role = 'owner' | 'admin' | 'member'
export type Period = 'none' | 'daily' | 'weekly' | 'monthly'

export interface TeamInput {
  name: string
  description: string
  allow_member_key_creation: boolean
  daily_limit_usd: number
  monthly_limit_usd: number
}
export interface Team extends TeamInput {
  id: number
  owner_user_id: number
  status: 'active' | 'disabled'
  member_count: number
  max_members: number
  max_api_keys: number
  daily_usage_usd?: number
  monthly_usage_usd?: number
  my_role?: Role
  my_status?: 'active' | 'suspended'
  my_quota_used?: number
  my_quota_limit?: number
  my_quota_period?: Period
  balance?: number
  frozen_balance?: number
  withdrawable_balance?: number
  created_at: string
}
export interface Member {
  user_id: number
  username: string
  email?: string
  role: Role
  status: 'active' | 'suspended'
  quota_limit?: number
  quota_used?: number
  quota_period?: Period
  joined_at: string
}
export interface InviteInput {
  invite_type: 'direct' | 'link'
  invitee_email?: string
  role: 'member' | 'admin'
  max_uses?: number
  expires_in_hours: number
}
export interface Invitation extends Omit<InviteInput, 'expires_in_hours'> {
  id: number
  team_id: number
  team_name: string
  inviter_name: string
  status: 'pending' | 'accepted' | 'declined' | 'revoked' | 'expired'
  used_count: number
  expires_at: string
}
export interface TeamKey {
  id: number
  name: string
  user_id: number
  username: string
  group_id: number
  status: 'active' | 'inactive' | 'disabled' | 'quota_exhausted'
  quota: number
  quota_used: number
  key_prefix: string
  can_edit: boolean
  can_delete: boolean
  can_rotate: boolean
  created_at: string
}
export interface Transfer {
  amount: number
  ref_id: string
  note: string
  password: string
}
export type Direction = 'deposit' | 'withdraw'
export interface Receipt {
  team_balance: number
  user_balance: number
  idempotent_replay: boolean
}
export type HoldState = 'held' | 'settled' | 'released'
export interface HoldEvent {
  phase: string
  reason: string
  actor_user_id?: number
  created_at: string
}
export interface Hold {
  id: string
  team_id: number
  user_id: number
  api_key_id: number
  request_id: string
  state: HoldState
  phase: string
  amount: number
  created_at: string
  updated_at: string
  reason: string
  upstream_ref?: string
  can_reconcile: boolean
}
export type HoldDetail = Hold & {events: HoldEvent[]}
export type TeamGroup = { id: number; name: string; platform: GroupPlatform; rate_multiplier: number; group_version: string }

export function validGroupVersion(value: unknown): value is string {
  // Require a single nonempty header value. Never normalize an opaque version.
  return typeof value === 'string' && !!value && value.trim() === value && !/[,\r\n]/.test(value)
}
export interface Entry {
  id: number
  actor_user_id: number
  actor_username: string
  action: 'deposit' | 'withdraw' | 'usage'
  amount: number
  team_balance_after: number
  note: string
  created_at: string
}
interface Tokens {
  input_tokens: number
  output_tokens: number
  actual_cost: number
}
export interface Usage extends Tokens {
  id: number
  user_id: number
  username: string
  api_key_id: number
  model: string
  created_at: string
}
export interface Summary extends Tokens {
  requests: number
  members: (Tokens & { user_id: number; username: string; requests: number })[]
}
export interface Filter {
  start_date?: string
  end_date?: string
  model?: string
  user_id?: number
  api_key_id?: number
}
export interface TeamSettings {
  enabled: boolean
  max_owned_teams: number
  default_max_members: number
  default_max_api_keys: number
}
export interface Page<T> {
  items: T[]
  total: number
  page: number
  pages: number
}

async function get<T>(url: string, params?: object): Promise<T> {
  return (await apiClient.get<T>(url, { params })).data
}
async function post<T = void>(url: string, body?: object): Promise<T> {
  return (await apiClient.post<T>(url, body)).data
}

export const teams = {
  mine: () => get<{enabled: boolean; teams: Team[]}>('/teams'),
  create: (input: TeamInput) => post<Team>('/teams', input),
  invitations: () => get<Invitation[]>('/teams/invitations/mine'),
  respond: (id: number, action: 'accept' | 'decline') =>
    post<{team_id: number}>(`/teams/invitations/${id}/${action}`),
  preview: (token: string) => post<Invitation>('/teams/invitations/preview', { token }),
  join: (token: string) => post<{team_id: number}>('/teams/invitations/accept', { token }),
  settings: () => get<TeamSettings>('/admin/teams/settings'),
  configure: (input: TeamSettings) => apiClient.patch('/admin/teams/settings', input),
  search: (page: number, filters: {search?: string; status?: string; user_id?: number}) =>
    get<Page<Team>>('/admin/teams', { ...filters, page }),
}

// Scope is explicit on every request. Personal keys and billing never inherit the current team.
export function teamAPI(id: number, admin = false) {
  const base = `${admin ? '/admin' : ''}/teams/${id}`
  const member = (uid: number) => `${base}/members/${uid}`
  const keys = `${base}/api-keys`
  return {
    detail: () => get<Team>(base),
    update: (input: Partial<TeamInput & Pick<Team, 'max_members' | 'max_api_keys' | 'status'>>) =>
      apiClient.patch(base, input),
    dissolve: (password?: string) => apiClient.delete(base, admin ? {} : { data: { password } }),
    leave: () => post(base + '/leave'),
    transfer: (target_user_id: number, password: string) =>
      post(base + '/transfer-ownership', { target_user_id, password }),
    members: () => get<Member[]>(base + '/members'),
    editMember: (uid: number, input: Partial<Pick<Member, 'role' | 'status' | 'quota_period' | 'quota_limit'>>) =>
      apiClient.patch(member(uid), input),
    remove: (uid: number) => apiClient.delete(member(uid)),
    reset: (uid: number) => post(member(uid) + '/reset-quota'),
    invitations: () => get<Invitation[]>(base + '/invitations'),
    invite: (input: InviteInput) => post<{invitation: Invitation; token: string}>(base + '/invitations', input),
    revoke: (inviteId: number) => apiClient.delete(base + '/invitations/' + inviteId),
    ledger: (page: number) => get<Page<Entry>>(base + '/wallet/ledger', { page }),
    move: (action: Direction, input: Transfer) => post<Receipt>(base + '/wallet/' + action, input),
    receipt: ({ ref_id, action, amount }: Pick<Transfer, 'ref_id' | 'amount'> & {action: Direction}) =>
      post<Receipt>(base + '/wallet/receipt', { ref_id, action, amount }),
    groups: () => get<TeamGroup[]>(base + '/groups'),
    keys: (page: number) => get<Page<TeamKey>>(keys, { page }),
    async issue({ name, group_id, quota }: Pick<TeamKey, 'name' | 'quota' | 'group_id'>, version: string) {
      if (!validGroupVersion(version)) throw { reason: 'TEAM_GROUP_CHANGED' }
      const { data } = await apiClient.post<TeamKey & {key: string}>(keys, { name, group_id, quota }, {
        headers: { 'X-Team-Group-Version': version },
      })
      return data
    },
    rotate: (keyId: number) => post<{id: number; key: string; key_prefix: string}>(keys + '/' + keyId + '/rotate'),
    editKey: (keyId: number, input: Partial<Pick<TeamKey, 'name' | 'quota' | 'status'>>) =>
      apiClient.put(keys + '/' + keyId, input),
    deleteKey: (keyId: number) => apiClient.delete(keys + '/' + keyId),
    usage: (page: number, filters: Filter) => get<Page<Usage>>(base + '/usage', { ...filters, page }),
    summary: (filters: Filter) => get<Summary>(base + '/usage/summary', filters),
  }
}

export function holdAPI(teamId: number) {
  const path = '/admin/teams/' + teamId + '/holds'
  return {
    list: (state: HoldState, page: number) => get<Page<Hold>>(path, { state, page, page_size: 20 }),
    detail: (holdId: string) => get<HoldDetail>(path + '/' + encodeURIComponent(holdId)),
    reconcile: (holdId: string) => post<HoldDetail>(path + '/' + encodeURIComponent(holdId) + '/reconcile', {}),
  }
}
