import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { computed, h, KeepAlive, nextTick, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { invoicesAPI, type InvoicePicture } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { provideSupportAccess } from '../console/useSupportAccess'
import InvoicePictureGallery from './InvoicePictureGallery.vue'

const get = vi.hoisted(() => vi.fn())
const fetchPublicSettings = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ default: { get } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ fetchPublicSettings }) }))

const created_at = new Date(0).toISOString()
const png: InvoicePicture = { id: 11, format: 'png', size: 8, created_at }
const jpg: InvoicePicture = { id: 12, format: 'jpg', size: 3, created_at }
const props = { invoiceId: 7, pictures: [png], admin: false }
const i18n = (locale = 'zh') => createI18n({ legacy: false, locale })
const body = new DOMWrapper(document.body)
const create = vi.fn()
const revoke = vi.fn()
const preview = new Blob([new Uint8Array(png.size)], { type: 'image/png' })

beforeEach(() => {
  vi.resetAllMocks()
  create.mockImplementation(() => `blob:picture-${create.mock.calls.length}`)
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = create
    static revokeObjectURL = revoke
  })
  // Exercise the API's binary and signature checks without a network request.
  get.mockImplementation(async (path: string) => {
    const signature = path.endsWith('/11') ? [137, 80, 78, 71, 13, 10, 26, 10] : [255, 216, 255]
    return { data: new Blob([new Uint8Array(signature)], { type: 'application/octet-stream' }) }
  })
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})
enableAutoUnmount(afterEach)

function gallery(overrides: Partial<InstanceType<typeof InvoicePictureGallery>['$props']> = {}, locale = 'zh') {
  return mount(InvoicePictureGallery, {
    props: { ...props, ...overrides }, global: { plugins: [i18n(locale)] }
  })
}

describe('Invoice supplementary pictures', () => {
  it('waits for a click before loading a large scan and shares it with the download action', async () => {
    const load = vi.spyOn(invoicesAPI, 'downloadPicture').mockResolvedValue(preview)
    const large = { ...jpg, size: 25 << 20 }
    const view = gallery({ pictures: [png, large] })
    await flushPromises()
    expect(load.mock.calls.map(([, pic]) => pic.id)).toEqual([png.id])
    const scan = view.get('[aria-label="预览补充图片 2"]')
    expect(scan.text()).toContain('25.0 MiB')
    await scan.trigger('click')
    await flushPromises()
    expect(body.get('[role=dialog] img').attributes('src')).toBe('blob:picture-2')
    expect(view.get('[download$=".jpg"]').attributes('href')).toBe('blob:picture-2')
    await body.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
    await scan.trigger('click')
    expect(load).toHaveBeenCalledTimes(2)
    await view.setProps({ disabled: true })
    expect(revoke).toHaveBeenCalledWith('blob:picture-2')
    expect(body.find('[role=dialog]').exists()).toBe(false)
    await view.setProps({ disabled: false })
    expect(load.mock.calls.map(([, pic]) => pic.id)).toEqual([png.id, jpg.id, png.id])
  })

  it('cancels pending large previews without retaining a late response', async () => {
    let finish!: (value: Blob) => void
    const load = vi.spyOn(invoicesAPI, 'downloadPicture').mockReturnValueOnce(
      new Promise(resolve => { finish = resolve })
    ).mockResolvedValue(preview)
    const view = gallery({ pictures: [{ ...png, size: 8 << 20 }] })
    await view.get('button').trigger('click')
    expect(body.get('[role=dialog] [role=status]').text()).toContain('加载图片中')
    await body.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
    expect(load.mock.calls[0][3]?.aborted).toBe(true)
    finish(preview)
    await flushPromises()
    expect(create).not.toHaveBeenCalled()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(2)
    expect(body.find('[role=dialog] img').exists()).toBe(true)
  })

  it('uses one authenticated URL per picture for thumbnails, zoom and individual downloads inside the detail dialog', async () => {
    const detail = mount(BaseDialog, {
      props: { show: true, title: '详情' }, global: { plugins: [i18n()] },
      slots: { default: () => h(InvoicePictureGallery, { ...props, pictures: [png, jpg, { ...png }] }) }
    })
    await vi.waitFor(() => expect(body.findAll('a[download]')).toHaveLength(2))
    const section = body.get('section[aria-label="补充图片"]')
    expect(section.get('h4').text()).toBe('补充图片')
    expect(section.text()).not.toMatch(/原件|ZIP/)
    expect(get.mock.calls.map(([path]) => path)).toEqual(['/invoices/7/pictures/11', '/invoices/7/pictures/12'])
    expect(create.mock.calls.map(([blob]) => blob.type).sort()).toEqual(['image/jpeg', 'image/png'])
    const rows = section.findAll('li')
    for (const [index, picture] of [png, jpg].entries()) {
      const link = rows[index].get('a[download]')
      expect(link.attributes('href')).toBe(rows[index].get('img').attributes('src'))
      expect(link.attributes('download')).toBe(`invoice-7-picture-${picture.id}.${picture.format}`)
      expect(link.attributes('aria-label')).toContain(`下载补充图片 ${index + 1}`)
    }
    const opener = rows[1].get<HTMLButtonElement>('button[aria-haspopup="dialog"]')
    opener.element.focus()
    await opener.trigger('click')
    await nextTick()
    const dialogs = body.findAll('[role=dialog]')
    expect(dialogs).toHaveLength(2)
    const viewer = dialogs[1]
    expect(document.activeElement).toBe(viewer.get('.modal-header button').element)
    expect(viewer.get('img').attributes('src')).toBe(rows[1].get('img').attributes('src'))
    expect(viewer.get('img').attributes('alt')).toBe('预览补充图片 2')
    await viewer.get('[aria-label="查看原始尺寸"]').trigger('click')
    expect(viewer.find('[aria-label="适应窗口"]').exists()).toBe(true)
    await viewer.trigger('keydown', { key: 'Escape' })
    expect(body.findAll('[role=dialog]')).toHaveLength(1)
    expect(detail.emitted('close')).toBeUndefined()
    expect(document.activeElement).toBe(opener.element)
    expect(get).toHaveBeenCalledTimes(2)
    expect(revoke).not.toHaveBeenCalled()
    detail.unmount()
    expect(revoke.mock.calls.flat().sort()).toEqual(['blob:picture-1', 'blob:picture-2'])
  })

  it('never requests missing, malformed or non-picture entries', async () => {
    const view = gallery({ pictures: [] })
    expect(view.find('section').exists()).toBe(false)
    await view.setProps({ pictures: [{ ...png, id: 0 }, { ...png, size: 0 }, { ...png, format: 'pdf' } as unknown as InvoicePicture] })
    expect(view.find('section').exists()).toBe(false)
    await view.setProps({ pictures: [png], invoiceId: -1 })
    expect(view.find('section').exists()).toBe(false)
    expect(get).not.toHaveBeenCalled()
  })

  it('keeps history private and collapsed until staff explicitly expand a delivery', async () => {
    const view = gallery({ archived: true }, 'en')
    expect(view.find('section').exists()).toBe(false)
    await view.setProps({ admin: true })
    const toggle = view.get('button[aria-expanded="false"]')
    expect(toggle.text()).toContain('Archived supplementary images')
    expect(get).not.toHaveBeenCalled()
    await toggle.trigger('click')
    expect(toggle.attributes('aria-expanded')).toBe('true')
    await vi.waitFor(() => expect(view.get('a').attributes('download')).toBe('invoice-7-archive-picture-11.png'))
    expect(get).toHaveBeenCalledWith('/admin/invoices/7/pictures/11', expect.objectContaining({ signal: expect.any(AbortSignal) }))
    await view.setProps({ pictures: [{ ...png }] })
    expect(get).toHaveBeenCalledOnce()
    await toggle.trigger('click')
    expect(revoke).toHaveBeenCalledWith('blob:picture-1')
    expect(view.find('img, a').exists()).toBe(false)
    await toggle.trigger('click')
    await view.setProps({ admin: false })
    expect(get.mock.calls[1][1].signal.aborted).toBe(true)
    expect(view.find('section').exists()).toBe(false)
    await view.setProps({ admin: true })
    expect(view.get('button').attributes('aria-expanded')).toBe('false')
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('distinguishes published staff previews from draft uploads without reloading unchanged images', async () => {
    const load = vi.spyOn(invoicesAPI, 'downloadPicture').mockResolvedValue(preview)
    const view = gallery({ admin: true })
    await flushPromises()
    expect(view.get('h4').text()).toBe('已交付的补充图片')
    expect(view.find('input, .iv-pictures').exists()).toBe(false)
    await view.setProps({ pictures: [{ ...png }] })
    expect(load).toHaveBeenCalledOnce()
    expect(load).toHaveBeenCalledWith(7, png, true, expect.any(AbortSignal))
  })

  it('aborts on source or role changes and ignores late responses after removal', async () => {
    let finish!: (blob: Blob) => void
    const pending = new Promise<Blob>(resolve => { finish = resolve })
    const load = vi.spyOn(invoicesAPI, 'downloadPicture').mockReturnValue(pending)
    const view = gallery()
    await view.setProps({ invoiceId: 8 })
    await view.setProps({ admin: true })
    await view.setProps({ pictures: [jpg] })
    await view.setProps({ pictures: [] })
    expect(load.mock.calls.map(([id, file, staff]) => [id, file.id, staff])).toEqual([
      [7, 11, false], [8, 11, false], [8, 11, true], [8, 12, true]
    ])
    expect(load.mock.calls.every(([, , , signal]) => signal?.aborted)).toBe(true)
    finish(preview)
    await flushPromises()
    expect(create).not.toHaveBeenCalled()
  })

  it('does not load while disabled, and closes an open preview and clears its link when disabled again', async () => {
    const load = vi.spyOn(invoicesAPI, 'downloadPicture').mockResolvedValue(preview)
    const view = gallery({ disabled: true })
    expect(load).not.toHaveBeenCalled()
    await view.setProps({ disabled: false })
    await flushPromises()
    await view.get('button[aria-haspopup]').trigger('click')
    expect(body.find('[role=dialog]').exists()).toBe(true)
    await view.setProps({ disabled: true })
    expect(load.mock.calls[0][3]?.aborted).toBe(true)
    expect(body.find('[role=dialog]').exists()).toBe(false)
    expect(view.find('img, button, a').exists()).toBe(false)
    expect(revoke).toHaveBeenCalledWith('blob:picture-1')
  })

  it('clears an earlier picture and cancels other loads when a paused page receives an explicit denial', async () => {
    let deny!: (error: unknown) => void
    const denied = new Promise<Blob>((_, reject) => { deny = reject })
    const load = vi.spyOn(invoicesAPI, 'downloadPicture')
      .mockResolvedValueOnce(preview).mockReturnValueOnce(denied).mockReturnValueOnce(new Promise(() => {}))
    const view = mount({
      setup() {
        provideSupportAccess('INVOICE', computed(() => 'paused'), computed(() => false))
        return () => h(InvoicePictureGallery, { ...props, pictures: [png, jpg, { ...png, id: 13 }] })
      }
    }, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(view.findAll('a')).toHaveLength(1)
    deny({ status: 403, reason: 'INVOICE_DISABLED' })
    await flushPromises()
    expect(fetchPublicSettings).toHaveBeenCalledWith(true)
    expect(load.mock.calls[2][3]?.aborted).toBe(true)
    expect(view.find('section').exists()).toBe(false)
    expect(revoke).toHaveBeenCalledWith('blob:picture-1')
  })

  it('retries only a failed picture and releases its URL on image decode error', async () => {
    const load = vi.spyOn(invoicesAPI, 'downloadPicture').mockRejectedValueOnce(new Error()).mockResolvedValue(preview)
    const view = gallery({ pictures: [png, { ...png, id: 13 }] })
    await flushPromises()
    expect(view.findAll('a')).toHaveLength(1)
    await view.get('[aria-label*="重试 1"]').trigger('click')
    await flushPromises()
    expect(load.mock.calls.map(([, picture]) => picture.id)).toEqual([11, 13, 11])
    await view.get('img').trigger('error')
    expect(revoke).toHaveBeenCalledWith('blob:picture-2')
    expect(view.findAll('a')).toHaveLength(1)
    expect(view.get('a').attributes('href')).toBe('blob:picture-1')
  })

  it('releases the preview while a cached page is inactive', async () => {
    vi.spyOn(invoicesAPI, 'downloadPicture').mockResolvedValue(preview)
    const shown = ref(true)
    const view = mount({
      setup: () => () => h(KeepAlive, () => shown.value ? h(InvoicePictureGallery, props) : null)
    }, { global: { plugins: [i18n()] } })
    await flushPromises()
    expect(view.find('img').exists()).toBe(true)
    shown.value = false
    await flushPromises()
    expect(revoke).toHaveBeenCalledOnce()
    shown.value = true
    await flushPromises()
    expect(view.get('img').attributes('src')).toBe('blob:picture-2')
  })
})
