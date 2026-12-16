import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import { invoicesAPI, type InvoiceAttachment, type InvoiceFormat } from '@/api/invoices'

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
