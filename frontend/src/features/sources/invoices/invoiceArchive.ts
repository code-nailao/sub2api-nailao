import { invoiceFormats, type InvoiceAttachment } from '@/api/invoices'

// Bundle only the originals that have passed the normal authenticated download
// and file checks. No extra copy is persisted on the server or sent elsewhere.
export async function packageInvoiceFiles(id: number, inputs: { file: InvoiceAttachment; blob: Blob }[]) {
  const formats = new Set(inputs.map(({ file }) => file.format))
  if (!Number.isSafeInteger(id) || id <= 0 || inputs.length < 2 || formats.size !== inputs.length ||
      inputs.some(({ file, blob }) => !invoiceFormats.includes(file.format) || !blob.size || file.size !== blob.size)) {
    throw new Error('Invalid invoice originals')
  }
  const { downloadZip } = await import('client-zip')
  return downloadZip(inputs.map(({ file, blob }) => ({
    name: `invoice-${id}.${file.format}`,
    input: blob
  }))).blob()
}
