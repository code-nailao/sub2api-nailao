import { apiClient } from './client'

export type CreditSource = 'transfer' | 'u' | 'gift'

export interface InvoiceCredit {
  adjustment_id: number
  credited_cents: number
  created_at: string
  registered: boolean
  source?: CreditSource
  paid_cents?: number
  bonus_cents?: number
  reference?: string
}

export interface CreditRegistration {
  user_id: number
  adjustment_id: number
  source: CreditSource
  /** CNY cents for transfers, hundredths of U for U payments, zero for gifts. */
  paid_cents: number
  /** USD cents before the bonus. */
  principal_cents: number
  reference: string
}

const endpoint = '/admin/invoices/credits'

export async function listInvoiceCredits(userId: number, signal: AbortSignal): Promise<InvoiceCredit[]> {
  const { data } = await apiClient.get<{ items: InvoiceCredit[] }>(endpoint, {
    params: { user_id: userId },
    signal,
  })
  return data.items
}

export async function registerInvoiceCredit(registration: CreditRegistration): Promise<void> {
  await apiClient.post(endpoint, registration)
}
