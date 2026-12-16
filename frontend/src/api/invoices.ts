import apiClient from './client'

export interface Header {
  id: number
  kind: 'company' | 'person'
  name: string
  tax: string
  email: string
  address: string
  phone: string
  bank: string
  account: string
  is_default: boolean
}

export interface Order {
  // Registered transfers have negative IDs. Keep the sign throughout selection and submission.
  id: number
  order_no: string
  paid_cents: number
  bonus: number // USD credit, already excluded from paid_cents
  currency: string
  eligible: boolean
  reason: '' | 'unavailable' | 'refund' | 'unpaid' | 'occupied' | 'issued' | 'currency'
  created_at: string
}

export interface Invoice {
  id: number
  header: Header
  amount_cents: number
  order_ids: number[]
  status: 'pending' | 'issued' | 'rejected'
  email: string
  note: string
  reason: string
  number: string
  created_at: string
}

export interface PageQuery {
  page: number
  page_size: number
  q: string
}

export interface Page<T> {
  items: T[]
  total: number
}

type Application = Pick<Invoice, 'order_ids' | 'email' | 'note'> & { header_id: number }
type Decision = Pick<Invoice, 'number' | 'reason'> & { status: 'issued' | 'rejected' }

export const invoicesAPI = {
  async headers() {
    const { data } = await apiClient.get<Header[]>('/invoices/headers')
    return data
  },
  async saveHeader(header: Header) {
    const { data } = header.id
      ? await apiClient.put<Header>(`/invoices/headers/${header.id}`, header)
      : await apiClient.post<Header>('/invoices/headers', header)
    return data
  },
  async deleteHeader(id: number) {
    await apiClient.delete(`/invoices/headers/${id}`)
  },
  async orders(params: PageQuery & { eligible?: true }) {
    const { data } = await apiClient.get<Page<Order>>('/invoices/orders', { params })
    return data
  },
  async apply(application: Application) {
    await apiClient.post('/invoices', application)
  },
  async records(params: PageQuery & { status: Invoice['status'] | '' }, admin: boolean) {
    const { data } = await apiClient.get<Page<Invoice>>(admin ? '/admin/invoices' : '/invoices', { params })
    return data
  },
  async decide(id: number, decision: Decision) {
    await apiClient.patch(`/admin/invoices/${id}`, decision)
  }
}
