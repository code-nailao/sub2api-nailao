import { apiClient } from './client'

export const categories = ['api', 'billing', 'usage', 'account', 'feedback', 'other'] as const
export const statuses = ['open', 'active', 'waiting', 'resolved', 'closed'] as const
export const scopes = ['all', 'unassigned', 'mine'] as const

export type TicketCategory = typeof categories[number]
export type TicketStatus = typeof statuses[number]
export type TicketScope = typeof scopes[number] | 'unread' | 'open'

export interface Ticket {
  id: number
  title: string
  category: TicketCategory
  status: TicketStatus
  user_id: number
  assignee_id: number | null
  created_at: string
  updated_at: string
  unread: boolean
}

export interface TicketMessage {
  id: number
  author_id: number
  is_staff: boolean
  internal: boolean
  body: string
  created_at: string
}

export interface TicketDetail extends Ticket {
  messages: TicketMessage[]
}

export interface TicketQuery {
  page: number
  page_size: number
  status: TicketStatus | ''
  category: TicketCategory | ''
  q: string
  scope: TicketScope
}

export interface TicketQuota {
  limit: number
  used: number
  resets_at: string
}

export interface TicketPage {
  items: Ticket[]
  total: number
  counts?: Record<'all' | 'unread' | 'open' | 'closed', number>
  quota?: TicketQuota
}

export type TicketChange = { status: TicketStatus } | { assignee_id: number }

export async function createTicket(input: { title: string; category: TicketCategory; body: string }) {
  const { data } = await apiClient.post<Ticket>('/tickets', input)
  return data
}

export function ticketsAPI(admin: boolean) {
  const base = admin ? '/admin/tickets' : '/tickets'
  return {
    async list(params: TicketQuery, signal?: AbortSignal) {
      const { data } = await apiClient.get<TicketPage>(base, { params, signal })
      return data
    },
    async detail(id: number, signal?: AbortSignal) {
      const { data } = await apiClient.get<TicketDetail>(`${base}/${id}`, { signal })
      return data
    },
    async markRead(id: number) {
      await apiClient.post(`${base}/${id}/read`)
    },
    async message(id: number, body: string, internal = false) {
      if (internal && !admin) throw new Error('Invalid ticket message mode')
      await apiClient.post(`${base}/${id}/messages`, admin ? { body, internal } : { body })
    },
    async update(id: number, change: TicketChange) {
      await apiClient.patch(`${base}/${id}`, change)
    }
  }
}
