import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { computed, h, nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { invoicesAPI, type Invoice, type InvoiceAttachment } from '@/api/invoices'
import type { SupportMode } from '@/types'
import { provideSupportAccess } from '../console/useSupportAccess'
import InvoiceDownload from './InvoiceDownload.vue'
import InvoiceFiles from './InvoiceFiles.vue'
import InvoiceRecords from './InvoiceRecords.vue'
import InvoiceReworkHistory from './InvoiceReworkHistory.vue'

const get = vi.hoisted(() => vi.fn())
const packageInvoiceFiles = vi.hoisted(() => vi.fn())
const app = vi.hoisted(() => ({ showInfo: vi.fn(), showError: vi.fn(), fetchPublicSettings: vi.fn() }))
vi.mock('@/api/client', () => ({ default: { get } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('./invoiceArchive', () => ({ packageInvoiceFiles }))

const created = new Date(0).toISOString()
const binary = (body: string) => new Blob([body], { type: 'application/octet-stream' })
const pdf = binary('%PDF-1.7')
const ofd = binary('PK\x03\x04')
const xml = binary('<Invoice/>')
const zip = new Blob(['mock package'], { type: 'application/zip' })
const originals: InvoiceAttachment[] = [
  { id: 3, format: 'xml', size: xml.size, created_at: created },
  { id: 1, format: 'pdf', size: pdf.size, created_at: created },
  { id: 2, format: 'ofd', size: ofd.size, created_at: created }
]
const invoice: Invoice = {
  id: 7, status: 'issued', stage: 'delivered', attachments: originals, created_at: created,
  number: 'SAMPLE', email: '', reason: '', note: '', amount_cents: 0, order_ids: [],
  header: { id: 1, kind: 'person', name: '示例抬头', tax: '', address: '', phone: '', email: '',
    bank: '', account: '', is_default: false }
}
const archive = { ...originals[2], id: 4 }
const corrected: Invoice = {
  ...invoice, attachments: originals.slice(0, 2), rework_id: 1,
  reworks: [{ id: 1, created_at: created, created_by: 1, reason: '示例', previous_number: 'OLD', attachments: [archive] }]
}
const i18n = (locale = 'zh') => createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })
const create = vi.fn()
const revoke = vi.fn()
const started: string[] = []

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  started.length = 0
  packageInvoiceFiles.mockResolvedValue(zip)
  create.mockImplementation(() => `blob:example-${create.mock.calls.length}`)
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = create
    static revokeObjectURL = revoke
  })
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    started.push(this.download)
  })
  // Keep downloadAttachment's size, MIME and signature checks in the path.
  get.mockImplementation(async (path: string) => ({ data: [pdf, ofd, xml][Number(path.split('/').pop()) - 1] }))
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

function shortcut(mode: SupportMode, bulkOnly = false) {
  return mount({
    setup() {
      provideSupportAccess('INVOICE', computed(() => mode), computed(() => false))
      return () => h(InvoiceDownload, { invoice, admin: false, bulkOnly })
    }
  }, { global: { plugins: [i18n()] } })
}

describe('Invoice original downloads', () => {
  it('starts separate downloads from history and locks all actions for just that invoice', async () => {
    const other = { ...invoice, id: 8, attachments: [originals[0]] }
    vi.spyOn(invoicesAPI, 'records').mockResolvedValue({ items: [invoice, other], total: 2 })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: InvoiceRecords }] })
    await router.push('/')
    const view = mount(InvoiceRecords, {
      props: { admin: false },
      global: { plugins: [router, i18n()], stubs: { teleport: true, Pagination: true } }
    })
    await flushPromises()
    const [all, single] = view.findAll('tbody .iv-quick')
    expect(view.find('tbody .iv-zip').exists()).toBe(false)
    expect(all.text()).toBe('全部下载 (3)')
    expect(all.attributes('aria-label')).toBe(all.text())
    expect(all.attributes('type')).toBe('button')
    expect(all.get('svg').attributes('aria-hidden')).toBe('true')
    expect(single.text()).toBe('XML')
    const pending = deferred<{ data: Blob }>()
    get.mockReturnValueOnce(pending.promise)
    await Promise.all([all.trigger('click'), all.trigger('click')])
    expect(all.attributes('aria-busy')).toBe('true')
    expect(single.attributes('disabled')).toBeUndefined()
    await view.get('tbody .iv-link').trigger('click')
    const detail = view.get('.invoice-dialog')
    expect(detail.get('.iv-bulk').text()).toBe('全部下载')
    expect(detail.findAll('.iv-files .iv-download')).toHaveLength(3)
    expect(detail.findAll('.iv-download:disabled')).toHaveLength(5)
    await detail.get('.iv-zip').trigger('click')
    await detail.get('.iv-bulk').trigger('click')
    expect(get).toHaveBeenCalledOnce()
    pending.resolve({ data: pdf })
    await vi.waitFor(() => expect(app.showInfo).toHaveBeenCalledOnce())
    expect(get.mock.calls.map(([path]) => path)).toEqual([
      '/invoices/7/attachments/1', '/invoices/7/attachments/2', '/invoices/7/attachments/3'
    ])
    expect(create.mock.calls.map(([blob]) => blob)).toEqual([pdf, ofd, xml])
    expect(started).toEqual(['invoice-7.pdf', 'invoice-7.ofd', 'invoice-7.xml'])
    expect(document.querySelector('a[download]')).toBeNull()
    vi.advanceTimersByTime(1000)
    expect(revoke.mock.calls.flat()).toEqual(['blob:example-1', 'blob:example-2', 'blob:example-3'])
    expect(originals.map(file => file.id)).toEqual([3, 1, 2])
    expect(app.showInfo.mock.calls[0][0]).toMatch(/已发起 3 份.*拦截.*详情.*下载 ZIP/)
    expect(packageInvoiceFiles).not.toHaveBeenCalled()
    expect(app.showInfo.mock.calls[0][0]).not.toMatch(/已保存|下载完成/)
    expect(detail.find('.iv-download:disabled').exists()).toBe(false)
    await single.trigger('click')
    await vi.waitFor(() => expect(started.at(-1)).toBe('invoice-8.xml'))
    expect(app.showInfo).toHaveBeenCalledOnce()
  })

  it('skips one invalid response, reports its format and lets the customer retry just that file', async () => {
    const view = mount(InvoiceFiles, { props: { invoice, admin: false }, global: { plugins: [i18n()] } })
    get.mockResolvedValueOnce({ data: pdf }).mockResolvedValueOnce({ data: binary('bad!') })
    await view.get('.iv-bulk').trigger('click')
    await vi.waitFor(() => expect(app.showError).toHaveBeenCalledOnce())
    expect(started).toEqual(['invoice-7.pdf', 'invoice-7.xml'])
    expect(app.showError.mock.calls[0][0]).toMatch(/已发起 2 份.*OFD.*详情.*逐份/)
    expect(app.showError.mock.calls[0][0]).not.toMatch(/PDF|XML|已保存/)
    expect(app.showInfo).not.toHaveBeenCalled()
    await view.get('[aria-label="下载 OFD 原件"]').trigger('click')
    await vi.waitFor(() => expect(started.at(-1)).toBe('invoice-7.ofd'))
    expect(get).toHaveBeenCalledTimes(4)
    expect(app.showError).toHaveBeenCalledOnce()
  })

  it('uses staff routes for current files only, ignoring correction history and draft uploads', async () => {
    const view = mount(InvoiceFiles, {
      props: { invoice: corrected, admin: true, modelValue: [new File([ofd], 'draft.ofd')] },
      global: { plugins: [i18n('en')] }
    })
    expect(view.get('.iv-bulk').text()).toBe('Download all')
    expect(view.get('.iv-bulk').attributes('type')).toBe('button')
    await view.get('.iv-bulk').trigger('click')
    await vi.waitFor(() => expect(app.showInfo).toHaveBeenCalledOnce())
    expect(get.mock.calls.map(([path]) => path)).toEqual(['/admin/invoices/7/attachments/1', '/admin/invoices/7/attachments/3'])
    expect(app.showInfo.mock.calls[0][0]).toMatch(/Started 2 of 2 downloads.*multiple downloads.*ZIP.*Details/)
    expect(view.findAll('.iv-files .iv-download')).toHaveLength(2)
    expect(started).toEqual(['invoice-7.pdf', 'invoice-7.xml'])
  })

  it('names the archived version and shows its format even when history loads separately', async () => {
    vi.spyOn(invoicesAPI, 'record').mockResolvedValue(corrected)
    const history = mount(InvoiceReworkHistory, {
      props: { record: { ...corrected, reworks: undefined, stage: 'unprocessed', reworking: true, attachments: [] } },
      global: { plugins: [i18n('en')] }
    })
    await flushPromises()
    const button = history.get('details button')
    expect(button.text()).toBe('OFD')
    expect(button.attributes('aria-label')).toMatch(/Download OFD original.*Previous deliveries.*#4/)
    expect(history.find('.iv-bulk, .iv-zip').exists()).toBe(false)
    get.mockResolvedValueOnce({ data: ofd })
    await button.trigger('click')
    await vi.waitFor(() => expect(started).toEqual(['invoice-7-archive-4.ofd']))
    expect(get).toHaveBeenCalledWith('/admin/invoices/7/attachments/4', expect.anything())
    expect(get).toHaveBeenCalledOnce()
  })

  it('requires explicit staff archive mode and one valid file, never falling back to current files', async () => {
    const view = mount(InvoiceDownload, {
      props: { invoice: corrected, file: archive, admin: true }, global: { plugins: [i18n()] }
    })
    expect(view.find('button').exists()).toBe(false)
    await view.setProps({ admin: false, archived: true })
    expect(view.find('button').exists()).toBe(false)
    await view.setProps({ file: originals[1] })
    expect(view.find('button').exists()).toBe(false)
    await view.setProps({ admin: true, file: undefined })
    expect(view.find('button').exists()).toBe(false)
    await view.setProps({ file: { ...archive, id: 0 } })
    expect(view.find('button').exists()).toBe(false)
    await view.setProps({ file: archive, bulkOnly: true })
    expect(view.find('button').exists()).toBe(false)
    expect(get).not.toHaveBeenCalled()
  })

  it('drops an in-flight archive response if staff access is removed', async () => {
    const view = mount(InvoiceDownload, {
      props: { invoice: corrected, file: archive, admin: true, archived: true }, global: { plugins: [i18n()] }
    })
    const pending = deferred<Blob>()
    vi.spyOn(invoicesAPI, 'downloadAttachment').mockReturnValueOnce(pending.promise)
    await view.get('button').trigger('click')
    await view.setProps({ admin: false })
    pending.resolve(ofd)
    await flushPromises()
    expect(view.find('button').exists()).toBe(false)
    expect(create).not.toHaveBeenCalled()
  })

  it('honors paused access but stops the entire batch on a denial, without retrying', async () => {
    const view = shortcut('paused')
    get.mockResolvedValueOnce({ data: pdf }).mockRejectedValueOnce({ status: 403, reason: 'INVOICE_DISABLED' })
    await view.get('button').trigger('click')
    await vi.waitFor(() => expect(app.fetchPublicSettings).toHaveBeenCalledOnce())
    expect(started).toEqual(['invoice-7.pdf'])
    expect(view.get('button').attributes('disabled')).toBeDefined()
    expect(view.get('button').attributes('aria-busy')).toBe('false')
    await view.get('button').trigger('click')
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('keeps the notification class and read handler on a legacy single-file shortcut', async () => {
    const read = vi.fn()
    const view = mount(InvoiceDownload, {
      props: { invoice: { id: invoice.id, status: 'issued', attachments: [originals[1]] }, admin: false },
      attrs: { class: 'message-download', onClick: read }, global: { plugins: [i18n()] }
    })
    await view.get('button.message-download').trigger('click')
    expect(read).toHaveBeenCalledOnce()
    await vi.waitFor(() => expect(started).toEqual(['invoice-7.pdf']))
  })

  it.each(['unprocessed', 'processing'] as const)('keeps files optional during %s rework only until number entry', async stage => {
    const record = { ...corrected, reworking: true, stage }
    const view = mount(InvoiceFiles, { props: { invoice: record, admin: true }, global: { plugins: [i18n()] } })
    expect(view.text()).toContain('选填')
    expect(view.findAll('.iv-file-row').map(row => row.text())).toEqual(['PDF未选择', 'OFD未选择', 'XML未选择'])
    expect(view.find('.iv-download').exists()).toBe(false)
    await view.setProps({ invoice: { ...record, stage: 'awaiting_delivery', attachments: [] } })
    expect(view.text()).not.toContain('选填')
    expect(view.text()).toContain('暂无附件')
    await view.setProps({ admin: false, invoice: record })
    expect(view.find('button, input, .iv-file-row').exists()).toBe(false)
    expect(get).not.toHaveBeenCalled()
  })

  it('returns keyboard focus to the file picker on removal and exposes the empty state', async () => {
    const view = mount(InvoiceFiles, {
      attachTo: document.body, props: { invoice: { ...invoice, status: 'pending', stage: 'processing', attachments: [] }, admin: true },
      global: { plugins: [i18n()] }
    })
    expect(view.get('section').attributes('aria-label')).toBe('发票原件')
    expect(view.get('ul').attributes('aria-live')).toBe('polite')
    expect(view.text()).toContain('选填')
    const picker = view.get<HTMLButtonElement>('button.iv-drop')
    expect(picker.element.type).toBe('button')
    expect(picker.element.tabIndex).toBe(0)
    const input = view.get<HTMLInputElement>('input[type=file]').element
    const open = vi.spyOn(input, 'click').mockImplementation(() => {})
    picker.element.focus()
    picker.element.click()
    expect(open).toHaveBeenCalledOnce()
    await picker.trigger('drop', { dataTransfer: { files: [new File([pdf], 'draft.pdf')] } })
    const remove = view.get<HTMLButtonElement>('button[aria-label="移除待上传的 PDF"]')
    remove.element.focus()
    remove.element.click()
    await nextTick()
    expect(document.activeElement).toBe(picker.element)
    expect(view.get('.iv-file-row').text()).toBe('PDF未选择')
    expect(view.find('.iv-remove-file, .iv-download').exists()).toBe(false)
    await view.setProps({ disabled: true })
    picker.element.click()
    expect(input.disabled).toBe(true)
    expect(open).toHaveBeenCalledOnce()
  })
})

describe('Invoice ZIP fallback', () => {
  function details(admin = false, record = invoice) {
    return mount(InvoiceFiles, {
      props: { invoice: record, admin }, global: { plugins: [i18n(admin ? 'en' : 'zh')] }
    })
  }

  it.each([false, true])('packages only verified current originals into one download (admin=%s)', async admin => {
    const view = details(admin, corrected)
    if (admin) await view.get('.iv-drop').trigger('drop', { dataTransfer: { files: [new File([ofd], 'draft.ofd')] } })
    const button = view.get<HTMLButtonElement>('button.iv-zip')
    expect(button.text()).toBe(admin ? 'Download ZIP' : '下载 ZIP')
    expect(button.attributes('aria-label')).toBe(button.text())
    expect(button.element.type).toBe('button')
    expect(button.element.tabIndex).toBe(0)
    const packing = deferred<Blob>()
    packageInvoiceFiles.mockReturnValueOnce(packing.promise)
    await Promise.all([button.trigger('click'), button.trigger('click'), view.get('.iv-bulk').trigger('click')])
    await vi.waitFor(() => expect(packageInvoiceFiles).toHaveBeenCalledOnce())
    const base = admin ? '/admin/invoices/7/attachments/' : '/invoices/7/attachments/'
    expect(get.mock.calls.map(([path]) => path)).toEqual([base + '1', base + '3'])
    expect(packageInvoiceFiles).toHaveBeenCalledWith(7, [
      { file: originals[1], blob: pdf }, { file: originals[0], blob: xml }
    ])
    expect(create).not.toHaveBeenCalled()
    expect(button.attributes('aria-busy')).toBe('true')
    expect(view.get('.iv-bulk').attributes('aria-busy')).toBe('false')
    expect(view.find('.iv-download:enabled').exists()).toBe(false)
    packing.resolve(zip)
    await flushPromises()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0]).toBe(zip)
    expect(started).toEqual(['invoice-7.zip'])
    expect(app.showInfo.mock.calls[0][0]).toMatch(admin ? /ZIP.*started/ : /已发起 ZIP/)
    expect(view.find('.iv-download:disabled').exists()).toBe(false)
  })

  it('shows neither bulk action for a single current original, even with history', () => {
    const view = details(true, { ...corrected, attachments: [originals[1]] })
    expect(view.find('.iv-bulk, .iv-zip').exists()).toBe(false)
    expect(view.findAll('.iv-download')).toHaveLength(1)
  })

  it('stops on one invalid response without packaging, downloading or retrying', async () => {
    const view = details()
    get.mockResolvedValueOnce({ data: pdf }).mockResolvedValueOnce({ data: binary('bad!') })
    await view.get('.iv-zip').trigger('click')
    await vi.waitFor(() => expect(app.showError).toHaveBeenCalledOnce())
    expect(app.showError.mock.calls[0][0]).toContain('ZIP')
    expect(get).toHaveBeenCalledTimes(2)
    expect(packageInvoiceFiles).not.toHaveBeenCalled()
    expect(create).not.toHaveBeenCalled()
    expect(app.showInfo).not.toHaveBeenCalled()
    expect(view.find('.iv-download:disabled').exists()).toBe(false)
  })

  it('does not fall back to individual downloads if packaging fails, but releases the lock', async () => {
    const view = details()
    packageInvoiceFiles.mockRejectedValueOnce(new Error('interrupted'))
    await view.get('.iv-zip').trigger('click')
    await vi.waitFor(() => expect(app.showError).toHaveBeenCalledOnce())
    expect(create).not.toHaveBeenCalled()
    expect(app.showInfo).not.toHaveBeenCalled()
    await view.get('[aria-label="下载 PDF 原件"]').trigger('click')
    await vi.waitFor(() => expect(started).toEqual(['invoice-7.pdf']))
  })

  it('aborts before packing if even an already fetched file changes', async () => {
    const view = details()
    const second = deferred<Blob>()
    const download = vi.spyOn(invoicesAPI, 'downloadAttachment').mockResolvedValueOnce(pdf).mockReturnValueOnce(second.promise)
    await view.get('.iv-zip').trigger('click')
    await flushPromises()
    expect(download).toHaveBeenCalledTimes(2)
    const replacement = { ...originals[1], id: 8 }
    await view.setProps({ invoice: { ...invoice, attachments: [replacement, originals[2], originals[0]] } })
    second.resolve(ofd)
    await flushPromises()
    expect(download).toHaveBeenCalledTimes(2)
    expect(packageInvoiceFiles).not.toHaveBeenCalled()
    expect(started).toEqual([])
  })

  it.each(['role', 'disabled', 'reopened', 'closed'])('discards a pending package on interruption: %s', async reason => {
    const view = details(true)
    const packing = deferred<Blob>()
    packageInvoiceFiles.mockReturnValueOnce(packing.promise)
    await view.get('.iv-zip').trigger('click')
    await vi.waitFor(() => expect(packageInvoiceFiles).toHaveBeenCalledOnce())
    if (reason === 'role') await view.setProps({ admin: false })
    if (reason === 'disabled') {
      await view.setProps({ disabled: true })
      await view.setProps({ disabled: false })
    }
    if (reason === 'reopened') await view.setProps({ invoice: { ...invoice, reworking: true, stage: 'unprocessed' } })
    if (reason === 'closed') view.unmount()
    packing.resolve(zip)
    await flushPromises()
    expect(create).not.toHaveBeenCalled()
    expect(app.showInfo).not.toHaveBeenCalled()
  })

  it('disables both actions after permission denial, including in paused mode', async () => {
    const view = shortcut('paused', true)
    get.mockRejectedValueOnce({ status: 403, reason: 'INVOICE_DISABLED' })
    await view.get('.iv-zip').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenCalledOnce()
    expect(app.fetchPublicSettings).toHaveBeenCalledOnce()
    expect(view.findAll('button:disabled')).toHaveLength(2)
    expect(packageInvoiceFiles).not.toHaveBeenCalled()
    expect(create).not.toHaveBeenCalled()
  })
})
