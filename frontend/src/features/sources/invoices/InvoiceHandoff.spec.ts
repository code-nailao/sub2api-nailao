import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { type Invoice, invoicesAPI } from '@/api/invoices'
import InvoiceDetail from './InvoiceDetail.vue'
import { money } from './useInvoicePage'

const { client, copy, success } = vi.hoisted(() => ({
  client: { post: vi.fn(), patch: vi.fn(), get: vi.fn() }, copy: vi.fn(), success: vi.fn()
}))
vi.mock('@/api/client', () => ({ default: client }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showInfo: vi.fn(), showSuccess: success }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copied: false, copyToClipboard: copy }) }))

const created = new Date(0).toISOString()
const request: Invoice = {
  id: 1, header: { id: 1, kind: 'company', name: '示例抬头', tax: 'DEMO', email: 'profile-marker',
    address: 'address-marker', phone: 'phone-marker', bank: 'bank-marker', account: 'account-marker', is_default: true },
  status: 'pending', stage: 'unprocessed', order_ids: [], amount_cents: 106, note: 'private-note',
  created_at: created, number: '', reason: '', email: 'delivery-marker',
  terms: { category: 'normal', seller: 'default', tax_bps: 600, item: '示例项目', tax_cents: 6,
    net_cents: 100, fee_cents: 3, fee_bps: 300, processing_days: 1 }
}
const processing: Invoice = { ...request, stage: 'processing', finance_sent_at: created, finance_sent_by: 2 }
const numbered: Invoice = { ...processing, status: 'issued', number: 'SAMPLE', stage: 'awaiting_delivery', reviewed_at: created }
const delivered: Invoice = { ...numbered, stage: 'delivered', attachments: [
  { id: 10, format: 'xml', created_at: created, size: 20 },
  { id: 2, format: 'pdf', created_at: created, size: 80 }
] }
const reopened: Invoice = {
  ...request, status: 'issued', reworking: true, rework_id: 6, attachments: [],
  reworks: [{ id: 6, previous_number: numbered.number, created_by: 3, created_at: created,
    reason: 'internal-marker', attachments: delivered.attachments! }]
}
const mountDetail = (record: Invoice, admin = true, locale = 'zh') => mount(InvoiceDetail, {
  props: { record, admin },
  global: { plugins: [createI18n({ legacy: false, locale, missingWarn: false, fallbackWarn: false })] }
})
async function click(view: ReturnType<typeof mountDetail>, label: string) {
  const button = view.findAll('button').find(btn => btn.text() === label)
  if (!button) throw new Error('Missing action ' + label)
  await button.trigger('click')
}

// Keep the object URL stub installed until mounted picture previews release it.
afterEach(() => vi.unstubAllGlobals())
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  client.patch.mockResolvedValue({ data: {} })
})

describe('finance handoff', () => {
  it('copies the gross billing snapshot without sending, changing stage or including private context', async () => {
    const view = mountDetail(request)
    expect(view.find('#invoice-decision').exists()).toBe(false)
    await click(view, '复制开票资料')
    const text = copy.mock.calls[0][0]
    for (const field of ['示例抬头', 'DEMO', '普通发票', '示例项目', '6%', money(request.amount_cents)]) {
      expect(text).toContain(field)
    }
    expect(text).not.toMatch(/-marker|private-note|开票费|余额|订单/)
    expect(client.post).not.toHaveBeenCalled()
    expect(client.patch).not.toHaveBeenCalled()
    expect(view.emitted('close')).toBeUndefined()
  })

  it('hands off in one click and prevents duplicate submissions', async () => {
    let finish!: () => void
    client.post.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve({ data: processing }) }))
    const view = mountDetail(request)
    await Promise.all([click(view, '标记已交财务'), click(view, '标记已交财务')])
    expect(client.post).toHaveBeenCalledOnce()
    expect(client.post).toHaveBeenCalledWith('/admin/invoices/1/finance', { confirmed: true }, { _retry: true })
    expect(view.emitted('close')).toBeUndefined()
    finish()
    await flushPromises()
    expect(view.emitted('close')).toEqual([[true]])
    expect(client.patch).not.toHaveBeenCalled()
  })

  it.each([409, 503, 'unconfirmed'])('blocks another handoff until refresh after %s', async error => {
    if (error === 'unconfirmed') client.post.mockResolvedValueOnce({ data: request })
    else client.post.mockRejectedValueOnce({ status: error })
    const view = mountDetail(request)
    await click(view, '标记已交财务')
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain('刷新')
    expect(view.get('.iv-submit').attributes('disabled')).toBeDefined()
    expect(success).not.toHaveBeenCalled()
    view.vm.close()
    expect(view.emitted('close')).toEqual([[true]])
  })

  it('retains direct registration without a fabricated handoff', async () => {
    const view = mountDetail(request)
    await click(view, '直接登记')
    await view.get('#invoice-decision input[type=text]').setValue('SAMPLE')
    await view.get('#invoice-decision input[type=checkbox]').setValue(true)
    await view.get('#invoice-decision').trigger('submit')
    await flushPromises()
    expect(client.patch).toHaveBeenCalledWith('/admin/invoices/1',
      { status: 'issued', number: 'SAMPLE', reason: '', confirmed_terms: true }, { _retry: true })
    expect(client.post).not.toHaveBeenCalled()
    expect(success).toHaveBeenCalledWith('票号已登记，等待上传原件')
  })

  it('requires fresh confirmation before rejecting a request already with finance', async () => {
    const view = mountDetail(processing)
    expect(view.text()).toContain('经手人 #2')
    expect(view.text()).not.toContain('标记已交财务')
    await click(view, '驳回申请')
    await view.get('textarea').setValue('示例原因')
    await view.get('form').trigger('submit')
    expect(client.patch).not.toHaveBeenCalled()
    await view.get('#invoice-decision input[type=checkbox]').setValue(true)
    await click(view, '返回')
    await click(view, '驳回申请')
    expect(view.get('.iv-submit').attributes('disabled')).toBeDefined()
    await view.get('#invoice-decision input[type=checkbox]').setValue(true)
    await view.get('form').trigger('submit')
    expect(client.patch).toHaveBeenCalledWith('/admin/invoices/1',
      { status: 'rejected', reason: '示例原因', number: '', confirmed_not_issued: true }, { _retry: true })
  })

  it('never offers rejection or submission without files after recording a number', async () => {
    const view = mountDetail(numbered)
    expect(view.text()).toContain('待交付')
    expect(view.text()).not.toContain('驳回申请')
    expect(view.get('.iv-submit').attributes('disabled')).toBeDefined()
    const upload = vi.spyOn(invoicesAPI, 'uploadAttachments').mockResolvedValueOnce()
    try {
      const file = new File(['<Invoice/>'], 'sample.xml')
      await view.get('.iv-drop').trigger('drop', { dataTransfer: { files: [file] } })
      await click(view, '上传并交付')
      await view.get('#invoice-decision').trigger('submit')
      await flushPromises()
      expect(upload).toHaveBeenCalledWith(numbered, numbered.number, [file])
      expect(client.patch).not.toHaveBeenCalled()
    } finally { upload.mockRestore() }
  })

  it.each([request, processing, numbered])('never exposes internal actions or seller on the personal $stage page', record => {
    const view = mountDetail(record, false)
    expect(view.find('.iv-copy-finance, .iv-submit, .iv-download, #invoice-decision').exists()).toBe(false)
    expect(view.text()).not.toMatch(/转交财务|开票主体|经手人|标记已交财务/)
    expect(view.findAll('[aria-current=step]')).toHaveLength(1)
  })
})

describe('delivery corrections', () => {
  it('keeps the original request open with a fresh round after archiving the exact delivery once', async () => {
    const view = mountDetail(delivered)
    await click(view, '重新处理')
    expect(view.find('#invoice-decision').exists()).toBe(false)
    expect(view.text()).toContain('申请金额、订单占用和费用不变')
    await view.get('textarea').setValue('    ')
    await view.get('#invoice-reopen').trigger('submit')
    expect(client.post).not.toHaveBeenCalled()
    await click(view, '返回')
    expect(view.find('#invoice-reopen').exists()).toBe(false)
    await click(view, '重新处理')
    await view.get('textarea').setValue('  internal-marker  ')
    client.post.mockResolvedValue({ data: reopened })
    client.get.mockResolvedValue({ data: { items: [reopened] } })
    const form = view.get('#invoice-reopen')
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    await flushPromises()
    expect(client.post).toHaveBeenCalledOnce()
    expect(client.post).toHaveBeenCalledWith('/admin/invoices/1/reopen',
      { revision: '2,10', reason: 'internal-marker' }, { _retry: true })
    expect(client.patch).not.toHaveBeenCalled()
    expect(view.emitted('reopened')).toEqual([[reopened]])
    expect(view.emitted('close')).toBeUndefined()
  })

  it('does not replay a successful reopen if the follow-up read fails', async () => {
    const view = mountDetail(delivered)
    client.post.mockResolvedValueOnce({ data: reopened })
    client.get.mockRejectedValueOnce({ status: 503 })
    await click(view, '重新处理')
    await view.get('textarea').setValue('review')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.emitted('close')).toEqual([[true]])
    expect(view.emitted('reopened')).toBeUndefined()
    expect(client.post).toHaveBeenCalledOnce()
  })

  it.each([409, 503, 'previous round'])('locks a stale delivery until refresh after %s', async error => {
    const view = mountDetail({ ...delivered, rework_id: 6, reworks: reopened.reworks })
    if (error === 'previous round') client.post.mockResolvedValueOnce({ data: reopened })
    else client.post.mockRejectedValueOnce({ status: error })
    await click(view, '重新处理')
    await view.get('textarea').setValue('review')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('刷新')
    await view.get('form').trigger('submit')
    expect(client.post).toHaveBeenCalledOnce()
    expect(client.post.mock.calls[0][1]).toMatchObject({ rework_id: 6 })
    expect(success).not.toHaveBeenCalled()
    expect(client.get).not.toHaveBeenCalled()
  })

  it('keeps internal history out of the finance summary and sends the correct round in one click', async () => {
    const view = mountDetail(reopened)
    expect(view.text()).toContain('internal-marker')
    expect(view.text()).toContain(numbered.number)
    expect(view.text()).not.toMatch(/驳回申请|退回账户余额/)
    await click(view, '复制开票资料')
    expect(copy.mock.calls[0][0]).not.toMatch(/internal-marker|private-note|delivery-marker/)
    client.post.mockResolvedValueOnce({ data: { ...reopened, stage: 'processing', finance_sent_at: created } })
    await click(view, '标记已交财务')
    await flushPromises()
    expect(client.post).toHaveBeenCalledWith('/admin/invoices/1/finance',
      { confirmed: true, rework_id: 6 }, { _retry: true })
    expect(view.emitted('close')).toEqual([[true]])
  })

  it('requires review for a new number, with neither a rejection nor a fee operation', async () => {
    const view = mountDetail({ ...reopened, stage: 'processing', finance_sent_at: created })
    expect(view.text()).not.toContain('驳回申请')
    await view.get('#invoice-decision input[type=text]').setValue('CORRECTED')
    expect(view.get('.iv-submit').attributes('disabled')).toBeDefined()
    await view.get('#invoice-decision input[type=checkbox]').setValue(true)
    await view.get('#invoice-decision').trigger('submit')
    expect(client.patch).toHaveBeenCalledWith('/admin/invoices/1', {
      status: 'issued', number: 'CORRECTED', confirmed_terms: true, reason: '', rework_id: 6
    }, { _retry: true })
    expect(client.post).not.toHaveBeenCalled()
  })

  it('includes the current round and no previous attachments on direct redelivery', async () => {
    const view = mountDetail(reopened)
    await click(view, '直接登记')
    await view.get('#invoice-decision input[type=text]').setValue('SAMPLE')
    await view.get('#invoice-decision input[type=checkbox]').setValue(true)
    const updated = new File(['<Invoice/>'], 'sample.xml')
    await view.get('.iv-drop').trigger('drop', { dataTransfer: { files: [updated] } })
    client.post.mockResolvedValueOnce({ data: { status: 'issued' } })
    await view.get('#invoice-decision').trigger('submit')
    await flushPromises()
    expect(client.post).toHaveBeenCalledOnce()
    const [endpoint, body, transport] = client.post.mock.calls[0]
    expect(endpoint).toBe('/admin/invoices/1/attachments')
    expect(transport._retry).toBe(true)
    expect(body.get('rework_id')).toBe('6')
    expect(body.get('confirmed_terms')).toBe('true')
    expect(body.get('revision')).toBe('')
    expect(body.getAll('files')).toHaveLength(1)
  })

  it('shows only customer progress until replacement files are ready', () => {
    const view = mountDetail({ ...reopened, user_id: 3, requester: { username: 'internal-name', email: 'internal-contact' } }, false)
    expect(view.text()).toContain('正在重新处理')
    expect(view.text()).not.toMatch(/internal-|历史交付|经手人|财务|开票主体|SAMPLE/)
    expect(view.find('form, textarea, .iv-download, .iv-submit').exists()).toBe(false)
    expect(client.get).not.toHaveBeenCalled()
  })
})

describe('supplementary pictures', () => {
  const image = new File(['sample'], 'camera.jpg', { type: 'image/jpeg' })
  const picture = { id: 30, format: 'jpg' as const, size: image.size, created_at: created }
  const original = new File(['<Invoice/>'], 'original.xml')

  beforeEach(() => {
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = () => 'blob:fixture'
      static revokeObjectURL = vi.fn()
    })
    client.post.mockResolvedValue({ data: { status: 'issued' } })
  })
  it.each([processing, numbered, { ...reopened, stage: 'processing' as const }])(
    'blocks image-only submission for $stage until an original is selected', async row => {
      const view = mountDetail(row)
      if (!row.number) {
        await view.get('#invoice-decision input[type=text]').setValue('TEST')
        await view.get('#invoice-decision input[type=checkbox]').setValue(true)
      }
      await view.get('#invoice-decision').trigger('paste', { clipboardData: { files: [image] } })
      expect(view.get('[role=alert]').text()).toContain('图片仅作补充')
      expect(view.get('.iv-submit').attributes('disabled')).toBeDefined()
      await view.get('#invoice-decision').trigger('submit')
      expect(client.patch).not.toHaveBeenCalled()
      expect(client.post).not.toHaveBeenCalled()
      await view.get('.iv-drop').trigger('drop', { dataTransfer: { files: [original] } })
      expect(view.find('[role=alert]').exists()).toBe(false)
      await view.get('#invoice-decision').trigger('submit')
      await flushPromises()
      expect(client.post).toHaveBeenCalledOnce()
      const data = client.post.mock.calls[0][1]
      expect(data.getAll('files')).toEqual([original])
      expect(data.getAll('pictures')).toEqual([image])
      expect(data.get('picture_revision')).toBe('')
      expect(success).toHaveBeenCalledWith('原件已交付，可在站内下载')
    })

  it('allows adding pictures to a delivered invoice without registering again', async () => {
    const view = mountDetail(delivered)
    await view.get('.iv-drop').trigger('drop', { dataTransfer: { files: [image] } })
    expect(view.get('.iv-submit').text()).toBe('保存补充图片')
    expect(view.text()).not.toContain('重新处理')
    await view.get('[aria-label="移除补充图片 1"]').trigger('click')
    expect(view.text()).toContain('重新处理')
    await view.get('.iv-pictures').trigger('drop', { dataTransfer: { files: [image] } })
    await view.get('#invoice-decision').trigger('submit')
    await flushPromises()
    expect(client.patch).not.toHaveBeenCalled()
    expect(client.post.mock.calls[0][1].getAll('pictures')).toEqual([image])
    expect(client.post.mock.calls[0][1].getAll('files')).toEqual([])
    expect(success).toHaveBeenCalledWith('补充图片已更新')
  })

  it.each(['zh', 'en'])('keeps the admin upload hint and validation in sync in %s', async locale => {
    const view = mountDetail(delivered, true, locale)
    expect(view.get('.iv-pictures').text()).toContain('25 MiB')
    expect(view.get('.iv-drop').text()).toContain('10 MiB')
    const oversized = new File(['x'], 'large.jpg')
    Object.defineProperty(oversized, 'size', { value: (25 << 20) + 1 })
    await view.get('.iv-pictures').trigger('drop', { dataTransfer: { files: [oversized] } })
    expect(view.get('[role=alert]').text()).toContain('25 MiB')
    expect(view.get('.iv-submit').attributes('disabled')).toBeDefined()
  })

  it('distinguishes a high-resolution scan from an oversized request and keeps the draft', async () => {
    const view = mountDetail(delivered)
    await view.get('.iv-pictures').trigger('drop', { dataTransfer: { files: [image] } })
    client.post.mockRejectedValueOnce({ status: 400, reason: 'INVOICE_PICTURE_RESOLUTION' })
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('5,000 万像素')
    client.post.mockRejectedValueOnce({ status: 413 })
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('总量')
    expect(view.find('[aria-label="移除补充图片 1"]').exists()).toBe(true)
  })

  it('requires replacement confirmation and includes the prior picture version', async () => {
    const view = mountDetail({ ...delivered, pictures: [picture] })
    await view.get('.iv-drop').trigger('drop', { dataTransfer: { files: [image] } })
    expect(view.text()).toContain('替换整组补充图片')
    await view.get('#invoice-decision').trigger('submit')
    expect(client.post).not.toHaveBeenCalled()
    await view.get('#invoice-decision input[type=checkbox]').setValue(true)
    await view.get('#invoice-decision').trigger('submit')
    expect(client.post.mock.calls[0][1].get('picture_revision')).toBe(String(picture.id))
    expect(client.post.mock.calls[0][1].get('revision')).toBe('2,10')
  })

  it('archives only the exact picture version being reviewed', async () => {
    const view = mountDetail({ ...delivered, pictures: [picture, { ...picture, id: 2 }] })
    await click(view, '重新处理')
    await view.get('textarea').setValue('test')
    await view.get('#invoice-reopen').trigger('submit')
    expect(client.post.mock.calls[0][1]).toMatchObject({ revision: '2,10', picture_revision: '2,30' })
  })
})
