import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import { invoicesAPI, validateInvoiceFiles, type InvoiceAttachment, type InvoiceFormat, type InvoicePicture } from '@/api/invoices'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
vi.mock('@/api/tokenRefresh', () => ({ refreshAuthTokens: vi.fn() }))

// Exercise real request transforms and response interceptors without making a network request.
const dispatch = vi.fn()
let interceptor: number
beforeEach(() => {
  dispatch.mockReset()
  interceptor = apiClient.interceptors.request.use(config => {
    config.adapter = dispatch
    return config
  })
})
afterEach(() => {
  apiClient.interceptors.request.eject(interceptor)
})

function reply(data: unknown, contentType?: string) {
  dispatch.mockImplementationOnce(async (config: InternalAxiosRequestConfig) => ({
    config, status: 200, statusText: 'OK', data, headers: { 'content-type': contentType }
  }))
}

function download(format: InvoiceFormat, blob: Blob, size = blob.size, type?: string) {
  const attachment: InvoiceAttachment = { format, id: 7, size, created_at: new Date(0).toISOString() }
  reply(blob, type)
  return invoicesAPI.downloadAttachment(4, attachment, false)
}

describe('Invoice attachment transport', () => {
  const pdf = new File(['%PDF-1.7'], 'test.pdf')
  const xml = new File(['<Invoice/>'], 'test.xml')
  const upload = () => invoicesAPI.uploadAttachments({ id: 4 }, ' 004 ', [pdf, xml])
  const png = new File([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], 'test.PNG', { type: 'image/png' })
  const jpg = new File([new Uint8Array([255, 216, 255])], 'scan.jpeg', { type: 'image/jpeg' })
  const picture: InvoicePicture = { id: 6, format: 'png', size: png.size, created_at: new Date(0).toISOString() }
  const current: InvoiceAttachment = { id: 8, format: 'pdf', size: pdf.size, created_at: picture.created_at }

  it('separates the picture revision and never treats an image as an original', async () => {
    const pending = { id: 4, status: 'pending' as const }
    const issued = { id: 4, status: 'issued' as const, attachments: [current], rework_id: 3, pictures: [picture, { ...picture, id: 2 }] }
    for (const row of [pending, { ...issued, attachments: [] }, { ...issued, reworking: true },
      { ...issued, stage: 'awaiting_delivery' as const }]) {
      await expect(invoicesAPI.uploadAttachments(row, 'TEST', [png])).rejects.toThrow()
    }
    expect(dispatch).not.toHaveBeenCalled()
    reply({ code: 0, data: { status: 'issued' } })
    await invoicesAPI.uploadAttachments(pending, 'TEST', [png, pdf, jpg])
    const combined = dispatch.mock.calls[0][0].data
    expect(combined.getAll('files')).toEqual([pdf])
    expect(combined.getAll('pictures')).toEqual([png, jpg])
    expect(combined.get('picture_revision')).toBe('')
    reply({ code: 0, data: { status: 'issued' } })
    await invoicesAPI.uploadAttachments(issued, 'TEST', [jpg])
    const supplemental = dispatch.mock.calls[1][0].data
    expect(supplemental.getAll('files')).toEqual([])
    expect(supplemental.getAll('pictures')).toEqual([jpg])
    expect(supplemental.get('revision')).toBe('8')
    expect(supplemental.get('picture_revision')).toBe('2,6')
    expect(supplemental.get('rework_id')).toBe('3')
  })

  it('has independent limits for pictures and originals', () => {
    expect(validateInvoiceFiles([pdf, xml, new File(['PK'], 'sample.ofd'), png, png, jpg])).toBeUndefined()
    expect(validateInvoiceFiles([png, jpg, png, jpg])).toBe('pictureCount')
    expect(validateInvoiceFiles([new File([], 'blank.png')])).toBe('pictureSize')
    const limit = 25 << 20
    const scan = new File([new Uint8Array(limit)], 'scan.jpg')
    expect(validateInvoiceFiles([scan, scan, scan, pdf, xml])).toBeUndefined()
    expect(validateInvoiceFiles([new File([scan, 'x'], 'big.jpg')])).toBe('pictureSize')
    expect(validateInvoiceFiles([new File([scan], 'big.pdf')])).toBe('fileSize')
    expect(validateInvoiceFiles([new File(['x'], 'bad.png.txt')])).toBe('fileType')
  })

  it('retains the same byte limit when downloading a high-resolution supplement', async () => {
    const large = new Blob([png, new Uint8Array((25 << 20) - png.size)], { type: 'application/octet-stream' })
    reply(large)
    await expect(invoicesAPI.downloadPicture(4, { ...picture, size: large.size }, false))
      .resolves.toMatchObject({ size: large.size, type: 'image/png' })
    const tooLarge = new Blob([large, 'x'], { type: 'application/octet-stream' })
    reply(tooLarge)
    await expect(invoicesAPI.downloadPicture(4, { ...picture, size: tooLarge.size }, false)).rejects.toThrow()
  })

  it.each([false, true])('checks the private image response and content for staff=%s', async admin => {
    const header = 'application/octet-stream'
    reply(new Blob([png], { type: header }))
    const image = await invoicesAPI.downloadPicture(4, picture, admin)
    expect(image.type).toBe('image/png')
    expect(dispatch.mock.calls[0][0].url).toBe((admin ? '/admin' : '') + '/invoices/4/pictures/6')
    reply(new Blob([jpg], { type: header }))
    await expect(invoicesAPI.downloadPicture(4, { ...picture, format: 'jpg', size: jpg.size }, admin))
      .resolves.toMatchObject({ type: 'image/jpeg' })
    for (const body of [new Blob(['<html/>!'], { type: header }), new Blob([png], { type: 'text/html' }), new Blob([jpg], { type: header })]) {
      reply(body)
      await expect(invoicesAPI.downloadPicture(4, picture, admin)).rejects.toThrow()
    }
  })

  it('keeps multipart intact through the shared JSON client and unwraps confirmation', async () => {
    reply({ code: 0, data: { status: 'issued' } })
    await upload()
    const config = dispatch.mock.calls[0][0]
    expect(config.data).toBeInstanceOf(FormData)
    expect(config.data.get('number')).toBe('004')
    expect(config.data.get('revision')).toBe('')
    expect(config.data.getAll('files')).toEqual([pdf, xml])
    expect(config._retry).toBe(true)
  })

  it('does not report an HTML upload response as success', async () => {
    reply('<html/>', 'text/html')
    await expect(upload()).rejects.toThrow('Unconfirmed')
    expect(dispatch).toHaveBeenCalledOnce()
  })

  it('surfaces a 401 once without invoking the refresh-and-replay flow', async () => {
    const { refreshAuthTokens } = await import('@/api/tokenRefresh')
    const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(key => key === 'refresh_token' ? 'test' : null)
    try {
      dispatch.mockImplementation(async (config: InternalAxiosRequestConfig) => {
        throw new AxiosError('Unauthorized', 'ERR_BAD_REQUEST', config, undefined, {
          status: 401, config, headers: {}, statusText: 'Unauthorized', data: {}
        })
      })
      await expect(upload()).rejects.toMatchObject({ status: 401 })
      expect(refreshAuthTokens).not.toHaveBeenCalled()
      expect(dispatch).toHaveBeenCalledOnce()
    } finally {
      get.mockRestore()
    }
  })

  it.each([
    ['pdf', '%PDF-1.7'],
    ['ofd', 'PK\x03\x04'],
    ['xml', '\uFEFF<?xml version="1.0" encoding="UTF-8"?>\n<!--' + 'x'.repeat(128 * 1024) + '-->\n<!-- next --><Invoice/>']
  ] as const)('returns the original %s bytes unchanged', async (format, body) => {
    const original = new Blob([body], { type: 'application/octet-stream' })
    await expect(download(format, original)).resolves.toBe(original)
  })

  it.each([
    ['pdf', '<html><body>Sign in</body></html>'],
    ['ofd', '{"message":"login"}'],
    ['xml', '{"code":401}'],
    ['xml', '<?xml version="1.0"?><html/>'],
    ['xml', '<!DOCTYPE html><html/>'],
    ['xml', '<script/>'],
    ['xml', '<!--' + 'x'.repeat(128 * 1024) + '--><html/>'],
    ['xml', '<!-- unfinished'],
    ['pdf', '']
  ] as const)('rejects an error page or empty response disguised as %s', async (format, body) => {
    await expect(download(format, new Blob([body], { type: 'application/octet-stream' }))).rejects.toThrow()
  })

  it('uses the binary response header when the browser omitted the blob type', async () => {
    const original = new Blob([pdf])
    const result = await download('pdf', original, original.size, 'application/octet-stream')
    expect(result.type).toBe('application/octet-stream')
    expect(result.size).toBe(original.size)
  })

  it('rejects wrong sizes, JSON, HTML and non-blob responses even for valid file prefixes', async () => {
    const binary = new Blob([pdf], { type: 'application/octet-stream' })
    await expect(download('pdf', binary, pdf.size + 1)).rejects.toThrow()
    await expect(download('pdf', binary, pdf.size, 'text/html; charset=utf-8')).rejects.toThrow()
    await expect(download('pdf', new Blob([pdf], { type: 'application/pdf' }))).rejects.toThrow()
    await expect(download('xml', new Blob([xml], { type: 'application/problem+json' }))).rejects.toThrow()
    await expect(download('pdf', {} as Blob, pdf.size)).rejects.toThrow()
  })
})
