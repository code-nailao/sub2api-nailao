import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import TicketImages from '../TicketImages.vue'
import TicketGallery from '../TicketGallery.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { get } }))

const create = vi.fn()
const revoke = vi.fn()
const image = (type = 'image/png', size = 1) => new File([new Uint8Array(size)], 'screenshot', { type })
const body = new DOMWrapper(document.body)
const dialog = () => body.find('[role=dialog]')

beforeEach(() => {
  vi.resetAllMocks()
  create.mockImplementation(() => `blob:picture-${create.mock.calls.length}`)
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = create
    static revokeObjectURL = revoke
  })
})
afterEach(() => { vi.unstubAllGlobals() })
enableAutoUnmount(afterEach)

function picker(files: File[] = []) {
  const i18n = createI18n({ legacy: false, locale: 'zh' })
  const view = mount(TicketImages, {
    attachTo: document.body,
    global: { plugins: [i18n] },
    props: {
      modelValue: files, busy: false, progress: null,
      'onUpdate:modelValue': (modelValue: File[]) => view.setProps({ modelValue })
    }
  })
  const input = view.get('input[type=file]')
  async function pick(...incoming: File[]) {
    Object.defineProperty(input.element, 'files', { configurable: true, value: incoming })
    await input.trigger('change')
  }
  async function paste(clipboardData: object) {
    const event = Object.assign(new Event('paste', { cancelable: true }), { clipboardData })
    view.vm.paste(event as ClipboardEvent)
    await nextTick()
    return event.defaultPrevented
  }
  async function drop(...files: File[]) {
    const event = Object.assign(new Event('drop', { cancelable: true }), { dataTransfer: { files } })
    view.vm.drop(event as unknown as DragEvent)
    await nextTick()
    return event.defaultPrevented
  }
  return { view, input, pick, paste, drop, i18n }
}

describe('ticket image selection', () => {
  it('combines file input, clipboard and drop in order, intercepting only image pastes', async () => {
    const { view, input, pick, paste, drop } = picker()
    expect(input.attributes('multiple')).toBeDefined()
    expect(input.attributes('accept')).toBe('image/png,image/jpeg,image/webp,image/gif')
    expect(await paste({ items: [{ kind: 'string', type: 'text/plain' }] })).toBe(false)
    expect(await paste({ files: [image('application/pdf')] })).toBe(false)
    expect(await drop()).toBe(false)
    expect(view.emitted('update:modelValue')).toBeUndefined()
    const files = [image(), image('image/jpeg'), image('image/webp'), image('image/gif')]
    await pick(files[0])
    expect(await paste({ files: [files[1]], items: [{ kind: 'file', getAsFile: () => files[1] }] })).toBe(true)
    expect(await paste({ items: [{ kind: 'file', getAsFile: () => files[2] }] })).toBe(true)
    expect(await drop(files[3])).toBe(true)
    expect(view.findAll('img')).toHaveLength(4)
    expect(input.attributes('disabled')).toBeDefined()
    expect(view.text()).toContain('4/4')
    files.forEach((file, index) => expect(view.props('modelValue')[index]).toBe(file))
    await drop(image())
    expect(view.get('[role=alert]').text()).toContain('最多添加 4 张')
    await view.get('[aria-label="移除图片 2"]').trigger('click')
    expect(view.find('[role=alert]').exists()).toBe(false)
    expect(view.props('modelValue')[1]).toBe(files[2])
    expect(input.attributes('disabled')).toBeUndefined()
    expect(revoke).toHaveBeenCalledWith('blob:picture-2')
  })

  it('accepts the size boundary and rejects invalid batches without changing existing files', async () => {
    const { view, pick, paste, drop, i18n } = picker()
    const limit = 5 * 1024 * 1024
    const first = image('image/png', limit)
    await pick(first, image())
    await drop(image('image/jpeg', limit + 1))
    expect(view.get('[role=alert]').text()).toContain('5 MiB')
    await pick(image(), image('application/pdf'))
    expect(view.get('[role=alert]').text()).toContain('PNG')
    expect(await paste({ files: [image('image/svg+xml')] })).toBe(true)
    i18n.global.locale.value = 'en'
    await nextTick()
    expect(view.get('[role=alert]').text()).toContain('Choose non-empty')
    await pick(image('image/png', 0))
    await drop(image(), image(), image())
    expect(view.get('[role=alert]').text()).toContain('Up to 4')
    expect(view.emitted('update:modelValue')).toHaveLength(1)
    expect(view.props('modelValue')[0]).toBe(first)
    expect(create).toHaveBeenCalledTimes(2)
    await view.setProps({ modelValue: [] })
    expect(view.find('[role=alert]').exists()).toBe(false)
    expect(revoke).toHaveBeenCalledTimes(2)
  })

  it('keeps uploads read-only and retains the draft and preview when progress is cleared', async () => {
    const { view, input, paste, drop } = picker([image()])
    await view.setProps({ busy: true, progress: 0 })
    expect(view.get('progress').attributes('value')).toBe('0')
    expect(input.attributes('disabled')).toBeDefined()
    expect(view.get('[aria-label="移除图片 1"]').attributes('disabled')).toBeDefined()
    await paste({ files: [image()] })
    expect(await drop(image())).toBe(true)
    expect(view.emitted('update:modelValue')).toBeUndefined()
    await view.setProps({ progress: 42 })
    expect(view.text()).toContain('42%')
    await view.setProps({ busy: false, progress: null })
    expect(view.find('progress').exists()).toBe(false)
    expect(view.get('img').attributes('src')).toBe('blob:picture-1')
    expect(revoke).not.toHaveBeenCalled()
    view.unmount()
    expect(revoke).toHaveBeenCalledOnce()
  })

  it('previews the same local blob, toggles actual size, closes on Escape and releases replacements', async () => {
    const { view } = picker([image()])
    const preview = view.get<HTMLButtonElement>('button[aria-haspopup=dialog]')
    preview.element.focus()
    await preview.trigger('click')
    expect(dialog().get('img').attributes('src')).toBe(view.get('img').attributes('src'))
    await dialog().get('[aria-label=查看原始尺寸]').trigger('click')
    expect(dialog().find('[aria-label=适应窗口]').exists()).toBe(true)
    await dialog().trigger('keydown', { key: 'Escape' })
    expect(dialog().exists()).toBe(false)
    expect(document.activeElement).toBe(preview.element)
    expect(view.find('a[download]').exists()).toBe(false)
    expect(create).toHaveBeenCalledOnce()
    await preview.trigger('click')
    await view.setProps({ modelValue: [image()] })
    expect(dialog().exists()).toBe(false)
    expect(revoke).toHaveBeenCalledWith('blob:picture-1')
    expect(view.get('img').attributes('src')).toBe('blob:picture-2')
    expect(get).not.toHaveBeenCalled()
  })
})

const attachment = (id: number) => ({ id, content_type: 'image/png', size: 1 })

function gallery(ids: number[], admin = false) {
  let intersect: ((visible: boolean) => void) | undefined
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private callback: (entries: { isIntersecting: boolean }[]) => void) {}
    observe() { intersect = isIntersecting => this.callback([{ isIntersecting }]) }
    disconnect() { intersect = undefined }
  })
  const view = mount(TicketGallery, {
    props: { admin, ticketId: 1, attachments: ids.map(attachment) },
    global: { plugins: [createI18n({ legacy: false, locale: 'en' })] }
  })
  async function show(visible = true) {
    await nextTick()
    intersect?.(visible)
    await flushPromises()
  }
  return { view, show }
}

describe('ticket gallery', () => {
  it('loads authenticated originals near the viewport and retries only the failed image', async () => {
    get.mockResolvedValueOnce({ data: image() }).mockRejectedValueOnce(new Error()).mockResolvedValue({ data: image() })
    const { view, show } = gallery([2, 3], true)
    await show(false)
    expect(get).not.toHaveBeenCalled()
    await show()
    expect(get.mock.calls.map(([path]) => path)).toEqual(['/admin/tickets/1/attachments/2', '/admin/tickets/1/attachments/3'])
    expect(view.get('img').attributes('src')).toBe('blob:picture-1')
    await view.get('[aria-label*="Retry 2"]').trigger('click')
    expect(view.find('a[download]').exists()).toBe(false)
    await flushPromises()
    expect(get.mock.lastCall?.[0]).toBe('/admin/tickets/1/attachments/3')
    await view.get('[aria-label="Preview image 2"]').trigger('click')
    expect(dialog().get('img').attributes('src')).toBe('blob:picture-2')
    await view.setProps({ attachments: [attachment(2), attachment(3)] })
    expect(get).toHaveBeenCalledTimes(3)
    await view.setProps({ attachments: [attachment(2)] })
    expect(dialog().exists()).toBe(false)
    expect(revoke).toHaveBeenCalledWith('blob:picture-2')
    view.unmount()
    expect(revoke).toHaveBeenCalledWith('blob:picture-1')
  })

  it('releases broken URLs, allows a fresh download and handles missing attachments', async () => {
    get.mockResolvedValue({ data: image() })
    const { view, show } = gallery([])
    expect(view.find('ul').exists()).toBe(false)
    await view.setProps({ attachments: [attachment(2)] })
    await show()
    expect(get).toHaveBeenCalledWith('/tickets/1/attachments/2', expect.objectContaining({
      responseType: 'blob', signal: expect.any(AbortSignal)
    }))
    await view.get('img').trigger('error')
    expect(revoke).toHaveBeenCalledWith('blob:picture-1')
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.get('img').attributes('src')).toBe('blob:picture-2')
    await view.setProps({ attachments: undefined })
    expect(revoke).toHaveBeenCalledWith('blob:picture-2')
  })

  it('aborts on ticket, permission or component changes and ignores late results', async () => {
    let resolve!: (value: { data: Blob }) => void
    get.mockReturnValue(new Promise(done => { resolve = done }))
    const { view, show } = gallery([2])
    await show()
    expect(view.get('[role=status]').text()).toContain('Loading image')
    await view.setProps({ ticketId: 4 })
    await view.setProps({ admin: true })
    expect(get.mock.calls.map(([path]) => path)).toEqual([
      '/tickets/1/attachments/2', '/tickets/4/attachments/2', '/admin/tickets/4/attachments/2'
    ])
    view.unmount()
    expect(get.mock.calls.every(([, config]) => config.signal.aborted)).toBe(true)
    resolve({ data: image() })
    await flushPromises()
    expect(create).not.toHaveBeenCalled()
  })
})
