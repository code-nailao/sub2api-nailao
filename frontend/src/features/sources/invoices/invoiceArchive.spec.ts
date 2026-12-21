// @vitest-environment node
import { describe, expect, it, vi } from 'vitest'
import type { InvoiceFormat } from '@/api/invoices'
import { packageInvoiceFiles } from './invoiceArchive'

vi.mock('@/api/client', () => ({ default: {} }))

function input(id: number, format: InvoiceFormat, body: string) {
  const blob = new Blob([body], { type: 'application/octet-stream' })
  return { blob, file: { id, format, size: blob.size, created_at: new Date(0).toISOString() } }
}
const pdf = input(1, 'pdf', '%PDF-1.7')
const ofd = input(2, 'ofd', 'PK\x03\x04')
const xml = input(3, 'xml', '<Invoice/>')

describe('invoice original archive', () => {
  it('bundles separate originals with stable local names and no customer fields', async () => {
    const originals = [pdf, ofd, xml]
    const zip = await packageInvoiceFiles(4, originals)
    expect(zip.type).toBe('application/zip')
    const data = await zip.text()
    expect(data.startsWith('PK\x03\x04')).toBe(true)
    for (const { file, blob } of originals) {
      expect(data).toContain('invoice-4.' + file.format)
      expect(data).toContain(await blob.text())
    }
    expect(data).toContain('PK\x05\x06')
  })

  it('rejects duplicate, missing, changed and supplementary files', async () => {
    const wrong = { ...pdf, file: { ...pdf.file, format: 'jpg' as InvoiceFormat } }
    for (const files of [[pdf], [pdf, pdf], [pdf, wrong], [xml, { ...ofd, blob: pdf.blob }]]) {
      await expect(packageInvoiceFiles(4, files)).rejects.toThrow('Invalid invoice originals')
    }
  })
})
