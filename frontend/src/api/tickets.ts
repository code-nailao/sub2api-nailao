import type { AxiosRequestConfig } from 'axios'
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
  /** Admin list only. Identity is absent for a removed account or an older server. */
  requester?: { username: string; email: string }
  assignee_id: number | null
  created_at: string
  updated_at: string
  unread: boolean
}

export interface TicketAttachment {
  id: number
  content_type: string
  size: number
}

export interface TicketUpload {
  files: File[]
  clientId: string
  onProgress?: (percent: number) => void
  signal?: AbortSignal
}

interface TicketFields {
  contact?: string
  occurred_at?: string
  model?: string
  request_id?: string
  error_code?: string
  order_no?: string
}

export interface TicketCreate extends TicketFields {
  title: string
  category: TicketCategory
  body: string
}

export interface TicketMessage {
  id: number
  author_id: number
  is_staff: boolean
  internal: boolean
  body: string
  attachments?: TicketAttachment[]
  created_at: string
}

export interface TicketDetail extends Ticket, TicketFields {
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

function submit<T>(url: string, input: object, upload?: TicketUpload) {
  if (!upload?.files.length) return apiClient.post<T>(url, input)
  const form = new FormData()
  form.append('payload', JSON.stringify({ ...input, client_id: upload.clientId }))
  for (const file of upload.files) form.append('files', file, 'screenshot')
  const config: AxiosRequestConfig & { _retry: true } = {
    // Fetch streams uploads for progress events, which requires HTTP/2 in Chromium.
    adapter: 'xhr', timeout: 120000, _retry: true, signal: upload.signal,
    headers: { 'Content-Type': 'multipart/form-data' },
    onUploadProgress: ({ progress }) => {
      if (progress != null) upload.onProgress?.(Math.round(progress * 100))
    }
  }
  return apiClient.post<T>(url, form, config)
}

export async function createTicket(input: TicketCreate, upload?: TicketUpload) {
  const { data } = await submit<Ticket>('/tickets', input, upload)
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
    async message(id: number, body: string, internal = false, upload?: TicketUpload) {
      if (internal && !admin) throw new Error('Invalid ticket message mode')
      if (internal && upload?.files.length) throw new Error('Internal notes cannot contain images')
      await submit(`${base}/${id}/messages`, admin ? { body, internal } : { body }, upload)
    },
    async image(id: number, attachmentId: number, signal?: AbortSignal) {
      const { data } = await apiClient.get<Blob>(`${base}/${id}/attachments/${attachmentId}`, {
        adapter: 'fetch', timeout: 30000, responseType: 'blob', signal,
        fetchOptions: { mode: 'same-origin', redirect: 'error', cache: 'no-store' }
      })
      if (!/^image\/(png|jpeg|webp|gif)$/.test(data.type)) throw new Error('Unexpected ticket image type')
      return data
    },
    async update(id: number, change: TicketChange) {
      await apiClient.patch(`${base}/${id}`, change)
    }
  }
}
