import type { AxiosRequestConfig } from 'axios'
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
  issued_cents?: number
  pending_cents?: number
  remaining_cents?: number
  bonus: number // CNY-equivalent credit, already excluded from paid_cents
  currency: string
  eligible: boolean
  reason: '' | 'unavailable' | 'refund' | 'unpaid' | 'occupied' | 'issued' | 'currency'
  created_at: string
}

export interface AdminInvoiceOrder extends Order {
  user_id: number
  user_email: string
}

export interface InvoiceAllocation {
  id: number
  order_no: string
  paid_cents: number
  allocated_cents: number
  issued_cents: number
  pending_cents: number
  remaining_cents: number
}

export const invoiceFormats = ['pdf', 'ofd', 'xml'] as const
export type InvoiceFormat = typeof invoiceFormats[number]

export interface InvoiceAttachment {
  id: number
  format: InvoiceFormat
  size: number
  created_at: string
}

export interface InvoicePicture extends Omit<InvoiceAttachment, 'format'> {
  format: 'jpg' | 'png'
}

export type InvoiceCategory = 'normal' | 'special'

export interface InvoiceRule {
  id: string
  seller: 'default' | 'tech'
  item: string
  category: InvoiceCategory
  // Integer basis points. Exemption (null) is distinct from a zero rate.
  tax_bps: number | null
  show_tax_rate?: boolean
  fee_bps?: number
  enabled: boolean
}

export interface InvoicePolicy {
  revision: string
  processing_days: number
  // Omitted by older servers. An explicit zero disables the per-request minimum.
  minimum_amount_cents?: number
  rules: InvoiceRule[]
}

export interface InvoiceTerms extends Omit<InvoiceRule, 'id' | 'enabled' | 'seller'> {
  seller?: InvoiceRule['seller'] | 'other'
  rule_id?: string
  processing_days: number
  fee_cents?: number
  fee_refunded?: boolean
  net_cents: number
  tax_cents: number
}

export interface InvoiceQuote {
  available_cents: number
  request_id: string
  amount_cents: number
  max_amount_cents?: number
  minimum_amount_cents?: number
  below_minimum?: boolean
  processing_days: number
  options: Array<InvoiceTerms & { rule_id: string }>
  headers: (Header & { preview_revision: string })[]
  lines: (Pick<InvoiceAllocation, 'id' | 'order_no' | 'paid_cents'> & Partial<InvoiceAllocation>)[]
}

// Processing and delivery are presentation stages. Reservations, fees and
// refunds continue to use the accounting status on the application.
export type InvoiceStage = 'unprocessed' | 'processing' | 'awaiting_delivery' | 'delivered' | 'rejected'
export type InvoiceStageFilter = InvoiceStage | 'open' | ''

export interface InvoiceRework {
  id: number
  reason: string
  created_at: string
  created_by: number
  previous_number: string
  previous_reviewed_at?: string | null
  attachments: InvoiceAttachment[]
  pictures?: InvoicePicture[]
}

export interface Invoice {
  // Account information and private correction history are restricted to staff.
  user_id?: number
  requester?: { username: string; email: string }
  reworks?: InvoiceRework[]
  rework_id?: number
  reworking?: boolean
  terms?: InvoiceTerms | null
  id: number
  attachments?: InvoiceAttachment[]
  pictures?: InvoicePicture[]
  header: Header
  amount_cents: number
  order_ids: number[]
  lines?: InvoiceAllocation[]
  status: 'pending' | 'issued' | 'rejected'
  stage?: InvoiceStage
  finance_sent_at?: string | null
  finance_sent_by?: number | null
  reviewed_at?: string | null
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

export interface InvoiceOrderPage extends Page<Order> {
  minimum_amount_cents?: number
}

type Application = Pick<Invoice, 'order_ids' | 'email' | 'note'> & {
  header_id: number
  amount_cents?: number
  preview_revision: string
  request_id: string
  confirmed_fee?: boolean
  rule_id?: string
}
type Decision = Pick<Invoice, 'number' | 'reason'> & {
  status: 'issued' | 'rejected'
  confirmed_terms?: boolean
  confirmed_not_issued?: boolean
  rework_id?: number
}

function fileRevision(files?: { id: number }[]) {
  return (files ?? []).map(file => file.id).sort((a, b) => a - b).join(',')
}

// The shared client otherwise replays a write after refreshing an expired session.
const writeOnce: AxiosRequestConfig & { _retry: true } = { _retry: true }
const attachmentMime = 'application/octet-stream'
const attachmentTransport: AxiosRequestConfig = {
  adapter: 'fetch',
  timeout: 120000,
  fetchOptions: { mode: 'same-origin', redirect: 'error', cache: 'no-store' }
}

export function invoiceFileFormat(file: File) {
  return invoiceFormats.find(format => file.name.toLowerCase().endsWith(`.${format}`))
}

const maxBytes = 10 * 1024 * 1024
export const invoicePictureMaxMiB = 25
const pictureMaxBytes = invoicePictureMaxMiB * 1024 * 1024

export function invoiceSelection(files: File[]) {
  const originals: File[] = []
  const pictures: File[] = []
  for (const file of files) {
    if (/\.(?:jpe?g|png)$/i.test(file.name)) pictures.push(file)
    else originals.push(file)
  }
  return { originals, pictures }
}

type UploadTarget = Pick<Invoice, 'id' | 'attachments' | 'pictures' | 'status' | 'stage' | 'rework_id' | 'reworking'>

export function needsInvoiceOriginal(invoice: Partial<UploadTarget>, files: File[]) {
  const { originals, pictures } = invoiceSelection(files)
  if (!pictures.length || originals.length) return false
  return invoice.status !== 'issued' || !!invoice.reworking || (!!invoice.stage && invoice.stage !== 'delivered') ||
    !invoice.attachments?.some(file => invoiceFormats.includes(file.format) && file.id > 0 && file.size > 0)
}

export function validateInvoiceFiles(files: File[]) {
  const { originals, pictures } = invoiceSelection(files)
  if (pictures.length > 3) return 'pictureCount'
  if (pictures.some(file => !file.size || file.size > pictureMaxBytes)) return 'pictureSize'
  if (originals.length > invoiceFormats.length) return 'fileCount'
  const seen = new Set<InvoiceFormat>()
  for (const file of originals) {
    const format = invoiceFileFormat(file)
    if (!format) return 'fileType'
    if (!file.size || file.size > maxBytes) return 'fileSize'
    if (seen.has(format)) return 'duplicateFormat'
    seen.add(format)
  }
}

const signatures: Record<InvoiceFormat, (prefix: string) => boolean> = {
  pdf: text => text.startsWith('%PDF-'),
  ofd: text => text.startsWith('PK\x03\x04'),
  xml: text => {
    let root = text.replace(/^\s*<\?xml\s[^?]*\?>/i, '').trimStart()
    while (root.startsWith('<!--')) {
      const end = root.indexOf('-->', 4)
      if (end < 0) return false
      root = root.slice(end + 3).trimStart()
    }
    return /^<(?!(?:html|head|body|form|script|svg)\b)[\p{L}_]/iu.test(root)
  }
}

function verifyBinary(blob: Blob, size: number, limit: number, contentType: string) {
  if (!(blob instanceof Blob) || !blob.size || blob.size > limit || blob.size !== size) {
    throw new Error('Invalid invoice attachment')
  }
  const types = [contentType, blob.type].filter(Boolean)
  if (!types.length || types.some(type => type.split(';')[0].trim().toLowerCase() !== attachmentMime)) {
    throw new Error('Invalid invoice attachment')
  }
}

async function verifyAttachment(blob: Blob, file: InvoiceAttachment, contentType: string) {
  verifyBinary(blob, file.size, maxBytes, contentType)
  if (!invoiceFormats.includes(file.format)) throw new Error('Invalid invoice format')
  // A successful response can still be an error page served as octet-stream.
  const prefix = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(reader.error)
    // XML can have a long comment before the root element.
    reader.readAsText(file.format === 'xml' ? blob : blob.slice(0, 8))
  })
  if (!signatures[file.format](prefix)) throw new Error('Invalid invoice content')
}

export const invoicesAPI = {
  async headers() {
    const { data } = await apiClient.get<Header[]>('/invoices/headers')
    return data
  },
  async saveHeader(header: Header) {
    const { data } = header.id
      ? await apiClient.put<Header>(`/invoices/headers/${header.id}`, header, writeOnce)
      : await apiClient.post<Header>('/invoices/headers', header, writeOnce)
    return data
  },
  async deleteHeader(id: number) {
    await apiClient.delete(`/invoices/headers/${id}`, writeOnce)
  },
  async orders(params: PageQuery & { eligible?: true }) {
    const { data } = await apiClient.get<InvoiceOrderPage>('/invoices/orders', { params })
    return data
  },
  async adminOrders(params: PageQuery & { eligible?: boolean }) {
    const { data } = await apiClient.get<Page<AdminInvoiceOrder>>('/admin/invoices/orders', { params })
    return data
  },
  async policy() {
    const { data } = await apiClient.get<InvoicePolicy>('/admin/invoices/policy')
    return data
  },
  async savePolicy(policy: InvoicePolicy) {
    const { data } = await apiClient.put<InvoicePolicy>('/admin/invoices/policy', policy, writeOnce)
    return data
  },
  async preview(orderIDs: number[], signal: AbortSignal, amountCents?: number) {
    const { data } = await apiClient.post<InvoiceQuote>('/invoices/preview', {
      order_ids: orderIDs, ...(amountCents === undefined ? {} : { amount_cents: amountCents })
    }, { signal })
    return data
  },
  async apply(application: Application) {
    await apiClient.post('/invoices', application, writeOnce)
  },
  async records(params: PageQuery & { status?: Invoice['status'] | ''; stage?: InvoiceStageFilter }, admin: boolean) {
    const { data } = await apiClient.get<Page<Invoice>>(admin ? '/admin/invoices' : '/invoices', { params })
    return data
  },
  async record(id: number, admin: boolean, signal: AbortSignal) {
    const { data } = await apiClient.get<Page<Invoice>>(admin ? '/admin/invoices' : '/invoices', {
      params: { invoice_id: id, page_size: 1 }, signal
    })
    return data.items.find(item => item.id === id)
  },
  async decide(id: number, decision: Decision) {
    await apiClient.patch(`/admin/invoices/${id}`, decision, writeOnce)
  },
  async markFinanceSent(id: number, reworkId?: number) {
    const { data } = await apiClient.post<Pick<Invoice, 'status' | 'stage' | 'finance_sent_at' | 'finance_sent_by'>>(
      `/admin/invoices/${id}/finance`, { confirmed: true, ...(reworkId ? { rework_id: reworkId } : {}) }, writeOnce
    )
    if (data?.status !== (reworkId ? 'issued' : 'pending') || data.stage !== 'processing' || !data.finance_sent_at) {
      throw new Error('Unconfirmed finance handoff')
    }
  },
  async reopen(invoice: Invoice, reason: string) {
    const revision = fileRevision(invoice.attachments)
    if (!reason.trim() || invoice.status !== 'issued' || !revision) throw new Error('Missing rework details')
    const { data } = await apiClient.post<Pick<Invoice, 'stage' | 'rework_id' | 'status'>>(
      `/admin/invoices/${invoice.id}/reopen`,
      { reason: reason.trim(), revision,
        ...(invoice.pictures?.length ? { picture_revision: fileRevision(invoice.pictures) } : {}),
        ...(invoice.rework_id ? { rework_id: invoice.rework_id } : {}) }, writeOnce
    )
    if (data?.status !== 'issued' || data.stage !== 'unprocessed' || !data.rework_id ||
      !Number.isSafeInteger(data.rework_id) || data.rework_id <= (invoice.rework_id ?? 0)) {
      throw new Error('Unconfirmed invoice rework')
    }
    return data.rework_id
  },
  async uploadAttachments(invoice: Pick<Invoice, 'id'> & Partial<UploadTarget>, number: string, files: File[], confirmedTerms = false) {
    if (!number.trim() || !files.length || validateInvoiceFiles(files) || needsInvoiceOriginal(invoice, files)) {
      throw new Error('Invalid invoice files')
    }
    const { originals, pictures } = invoiceSelection(files)
    const body = new FormData()
    body.append('number', number.trim())
    if (confirmedTerms) body.append('confirmed_terms', 'true')
    body.append('revision', fileRevision(invoice.attachments))
    if (invoice.rework_id) body.append('rework_id', String(invoice.rework_id))
    for (const file of originals) body.append('files', file)
    if (pictures.length) {
      body.append('picture_revision', fileRevision(invoice.pictures))
      for (const picture of pictures) body.append('pictures', picture)
    }
    const { data } = await apiClient.post<{ status: string }>(`/admin/invoices/${invoice.id}/attachments`, body, {
      ...attachmentTransport, ...writeOnce, headers: { 'Content-Type': 'multipart/form-data' }
    })
    if (data?.status !== 'issued') throw new Error('Unconfirmed invoice upload')
  },
  async downloadPicture(id: number, file: InvoicePicture, admin: boolean, signal?: AbortSignal) {
    const path = admin ? '/admin/invoices' : '/invoices'
    const response = await apiClient.get<Blob>(`${path}/${id}/pictures/${file.id}`, {
      ...attachmentTransport, responseType: 'blob', signal, headers: { Accept: attachmentMime }
    })
    const blob = response.data
    verifyBinary(blob, file.size, pictureMaxBytes, String(response.headers?.['content-type'] ?? ''))
    const magic = file.format === 'png' ? [137, 80, 78, 71, 13, 10, 26, 10] : [255, 216, 255]
    const prefix = await new Promise<Uint8Array>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(new Uint8Array(reader.result as ArrayBuffer))
      reader.onerror = () => reject(reader.error)
      reader.readAsArrayBuffer(blob.slice(0, magic.length))
    })
    if (!['jpg', 'png'].includes(file.format) || magic.some((value, index) => prefix[index] !== value)) {
      throw new Error('Invalid invoice picture')
    }
    return blob.slice(0, file.size, file.format === 'png' ? 'image/png' : 'image/jpeg')
  },
  async downloadAttachment(id: number, file: InvoiceAttachment, admin: boolean) {
    const path = admin ? '/admin/invoices' : '/invoices'
    const response = await apiClient.get<Blob>(`${path}/${id}/attachments/${file.id}`, {
      ...attachmentTransport, responseType: 'blob', headers: { Accept: attachmentMime }
    })
    await verifyAttachment(response.data, file, String(response.headers?.['content-type'] ?? ''))
    return response.data.type === attachmentMime ? response.data : response.data.slice(0, file.size, attachmentMime)
  }
}
