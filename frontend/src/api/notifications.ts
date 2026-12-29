import apiClient from './client'
import type { InvoiceAttachment } from './invoices'

export type NotificationScope = 'admin' | 'user'

export interface NotificationItem {
  id: string
  tier?: number
  kind: 'wallet_eta' | 'balance_exhausted' | 'balance_low' | 'balance_eta' | 'ticket_new' | 'ticket_reply' | 'ticket_response' | 'invoice_new' | 'invoice_ready' | 'invoice_rejected'
  target_id: number
  created_at: string
  unread: boolean
  attachment?: InvoiceAttachment
}

interface NotificationPage {
  items: NotificationItem[]
  total: number
  unread: number
}

export function notificationsAPI(scope: NotificationScope, signal: AbortSignal) {
  const path = scope === 'admin' ? '/admin/notifications' : '/notifications'
  return {
    async list(page: number) {
      const { data } = await apiClient.get<NotificationPage>(path, { params: { page, page_size: 20 }, signal })
      return data
    },
    async unread() {
      const { data } = await apiClient.get<{ unread: number }>(`${path}/unread`, { signal })
      return data.unread
    },
    async read(body: { ids: string[] } | { all: true }) {
      await apiClient.post(`${path}/read`, body, { signal })
    }
  }
}
