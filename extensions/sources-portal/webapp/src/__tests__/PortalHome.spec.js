// From the Portal webapp: pnpm test:ui
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { h, ref } from 'vue'
import { all, button, click, flush, get, input, render } from './portalDom'
import Home from '../Home.vue'
import HomeEditor from '../editor/HomeEditor.vue'
import defaults from '../../../internal/portal/home-default.json'

const { authorizedJSON } = vi.hoisted(() => ({ authorizedJSON: vi.fn() }))
vi.mock('../../../internal/portal/web/session.js', () => ({ authorizedJSON }))

const origin = window.location.origin
const config = () => structuredClone(defaults)
function draft(value = config(), revision = 1) {
  return { ok: true, data: { revision, config: value, main_origin: origin, versions: [{ id: 1 }] } }
}
async function edit(value = config()) {
  authorizedJSON.mockResolvedValueOnce(draft(value))
  await render(() => h(HomeEditor))
}
function unloadPrevented() {
  return !window.dispatchEvent(new Event('beforeunload', { cancelable: true }))
}

beforeEach(() => {
  authorizedJSON.mockReset()
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 404 }))
})

describe('public Sources home', () => {
  it('keeps the calendar navigation, configured links, sections and static pricing fallback', async () => {
    const value = ref(config())
    value.value.status_url = '/monitor'
    await render(() => h(Home, { config: value.value, mainOrigin: origin, class: 'home-ready' }))
    const links = all('[data-testid="home-navbar"] a')
    expect(links.find(link => link.textContent === '服务状态')?.href).toBe(origin + '/monitor')
    expect(links.find(link => link.textContent === '文档')?.href).toBe(value.value.doc_url)
    expect(get('[data-testid="home-dashboard-link"]').href).toBe(origin + '/dashboard')
    expect(all('.calendar-dots i')).toHaveLength(7)
    expect(all('.confetti-layer i')).toHaveLength(20)
    expect(all('#experience article')).toHaveLength(value.value.brand.features.length)
    expect(get('#pricing table').textContent).toContain(value.value.brand.pricing_table.rows[0].model)
    expect(get('#sign-in-btn').href).toBe(origin + value.value.welfare_path)
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    get('button.scene').click()
    expect(open).toHaveBeenCalledWith(origin + value.value.welfare_path, '_top')
    expect(authorizedJSON).not.toHaveBeenCalled()
    value.value.status_url = ''
    value.value.brand.sections.features = false
    value.value.brand.sections.pricing = false
    await flush()
    expect(all('a[href="#status"]').length).toBeGreaterThan(0)
    expect(all('#experience, #pricing')).toHaveLength(0)
  })
})

describe('homepage content editor', () => {
  it('keeps unsaved changes through navigation and preview, then publishes the saved revision only', async () => {
    await edit()
    expect(authorizedJSON).toHaveBeenCalledWith('/api/home', { method: 'GET' })
    expect(unloadPrevented()).toBe(false)
    await input('input[aria-label="站点名称"]', 'Sources Preview')
    await input('input[aria-label="服务状态地址"]', '/monitor')
    get('[role="switch"][aria-label="顶部公告"]').click()
    await flush()
    await click('首屏')
    await input('input[aria-label="主标题"]', '测试标题')
    await input('textarea[aria-label="副标题"]', '测试副标题')
    await click('添加一项')
    await input(all('input[aria-label^="亮点"]').at(-1), '测试亮点')
    expect(unloadPrevented()).toBe(true)
    expect(button('发布已保存草稿').disabled).toBe(true)
    await click('预览草稿')
    expect(get('.editor-preview .hero-title').textContent).toBe('测试标题')
    expect(get('.editor-preview .hero-points').textContent).toContain('测试亮点')
    await click('返回编辑')
    expect(get('h2').textContent).toBe('首屏')
    await click('基础信息')
    expect(get('input[aria-label="站点名称"]').value).toBe('Sources Preview')
    const response = config()
    response.site_name = 'Sources Preview'
    response.status_url = '/monitor'
    response.brand.announcement.enabled = !response.brand.announcement.enabled
    response.brand.hero_title = '测试标题'
    response.brand.hero_subtitle = '测试副标题'
    response.brand.highlights.push({ label: '测试亮点' })
    authorizedJSON.mockResolvedValueOnce(draft(response, 2))
    await click('保存草稿')
    expect(authorizedJSON).toHaveBeenLastCalledWith('/api/home/draft', {
      method: 'POST', body: { config: response, revision: 1 }
    })
    expect(unloadPrevented()).toBe(false)
    authorizedJSON.mockResolvedValueOnce(draft(response, 3))
    await click('发布已保存草稿')
    expect(authorizedJSON).toHaveBeenLastCalledWith('/api/home/publish', {
      method: 'POST', body: { revision: 2 }
    })
    expect(document.body.textContent).toContain('已发布')
  })

  it('keeps a conflicting draft until the editor explicitly accepts a reload', async () => {
    await edit()
    const name = 'input[aria-label="站点名称"]'
    await input(name, 'Local')
    authorizedJSON.mockResolvedValueOnce({ ok: false, status: 409 })
    await click('保存草稿')
    expect(get('[role="alert"]').textContent).toContain('另一位管理员')
    expect(get(name).value).toBe('Local')
    expect(unloadPrevented()).toBe(true)
    expect(button('发布已保存草稿').disabled).toBe(true)
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false)
    await click('重新载入')
    expect(authorizedJSON).toHaveBeenCalledTimes(2)
    confirm.mockReturnValueOnce(true)
    authorizedJSON.mockResolvedValueOnce(draft({ ...config(), site_name: 'Remote' }, 3))
    await click('重新载入')
    expect(get(name).value).toBe('Remote')
    expect(unloadPrevented()).toBe(false)
    await click('发布历史')
    authorizedJSON.mockResolvedValueOnce(draft(config(), 4))
    await click('恢复为草稿')
    expect(authorizedJSON).toHaveBeenLastCalledWith('/api/home/restore', {
      method: 'POST', body: { revision: 3, version: 1 }
    })
    expect(get('h2').textContent).toBe('基础信息')
    expect(document.body.textContent).toContain('历史版本已恢复为草稿')
  })

  it('edits and reorders lists and edits the fallback prices without losing legacy data', async () => {
    await edit()
    await click('功能卡片')
    get('.drag-handle').dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', altKey: true }))
    await flush()
    await click('添加卡片')
    await input('input[aria-label="卡片1标题"]', '测试功能')
    await click('联系方式')
    await click('添加联系方式')
    await input(all('input[placeholder="名称"]').at(-1), '测试联系')
    await click('页脚')
    await click('添加分组')
    await input(all('input[placeholder="分组标题"]').at(-1), '测试分组')
    await click('价格区')
    get('summary').click()
    await input('input[aria-label="价格表头"]', '模型, 分组,')
    await click('添加行')
    await input(all('input[aria-label="模型"]').at(-1), '测试模型')
    authorizedJSON.mockResolvedValueOnce(draft(config(), 2))
    await click('保存草稿')
    const sent = authorizedJSON.mock.lastCall[1].body.config
    expect(sent.brand.features[1]).toEqual(defaults.brand.features[0])
    expect(sent.brand.features[0].title).toBe('测试功能')
    expect(sent.brand.features).toHaveLength(defaults.brand.features.length + 1)
    expect(sent.brand.contacts.at(-1)?.name).toBe('测试联系')
    expect(sent.brand.footer_groups.at(-1)?.title).toBe('测试分组')
    expect(sent.brand.pricing_table.headings).toEqual(['模型', '分组'])
    expect(sent.brand.pricing_table.rows.at(-1)?.model).toBe('测试模型')
    expect(sent.brand.stats).toEqual(defaults.brand.stats)
  })
})

describe('editor assets and access', () => {
  const file = new File(['test'], 'logo.png', { type: 'image/png' })
  const path = '/content-assets/logo.png'
  async function choose(value) {
    const picker = get('input[aria-label="上传浅色 Logo"]')
    Object.defineProperty(picker, 'files', { configurable: true, value: [value] })
    picker.dispatchEvent(new Event('change'))
    await flush()
  }
  beforeEach(() => {
    class AssetURL extends URL {
      static createObjectURL = vi.fn().mockReturnValueOnce('blob:first').mockReturnValueOnce('blob:second')
      static revokeObjectURL = vi.fn()
    }
    vi.stubGlobal('URL', AssetURL)
  })

  it('validates uploads, locks save in flight and previews each private asset once without storing blob URLs', async () => {
    await edit()
    await choose(new File(['text'], 'wrong.txt', { type: 'text/plain' }))
    expect(get('[role="alert"]').textContent).toContain('PNG / JPEG')
    await choose(new File([new Uint8Array(2 * 1024 * 1024 + 1)], 'large.png', { type: 'image/png' }))
    expect(authorizedJSON).toHaveBeenCalledTimes(1)
    let finish
    authorizedJSON.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await choose(file)
    expect(authorizedJSON).toHaveBeenLastCalledWith('/api/home/assets', {
      method: 'POST', rawBody: file, contentType: file.type
    })
    expect(button('发布已保存草稿').disabled).toBe(true)
    expect(button('预览草稿').disabled).toBe(true)
    finish({ ok: true, data: { path } })
    await flush()
    expect(get('.editor-image img').src).toBe('blob:first')
    await input('input[aria-label="深色 Logo地址"]', path)
    authorizedJSON.mockResolvedValueOnce({ ok: true, data: file })
    await click('预览草稿')
    expect(get('[data-testid="home-logo"]').src).toBe('blob:second')
    expect(authorizedJSON).toHaveBeenCalledTimes(3)
    expect(authorizedJSON).toHaveBeenLastCalledWith('/api/home/assets/logo.png', { responseType: 'blob' })
    await click('返回编辑')
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:second')
    expect(URL.revokeObjectURL).not.toHaveBeenCalledWith('blob:first')
    authorizedJSON.mockResolvedValueOnce(draft({ ...config(), logo_light: path, logo_dark: path }, 2))
    await click('保存草稿')
    expect(authorizedJSON.mock.lastCall[1].body.config).toMatchObject({ logo_light: path, logo_dark: path })
    window.dispatchEvent(new Event('sources:locked'))
    await flush()
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:first')
    expect(all('.editor-layout, .editor-preview')).toHaveLength(0)
    expect(get('[role="alert"]').textContent).toContain('主站已退出')
  })

  it('releases partial previews on failure and ignores late responses after lock', async () => {
    await edit({ ...config(), logo_light: path, logo_dark: '/content-assets/dark.jpg' })
    authorizedJSON.mockResolvedValueOnce({ ok: true, data: file }).mockResolvedValueOnce({ ok: false })
    await click('预览草稿')
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:first')
    expect(get('[role="alert"]').textContent).toContain('预览图片暂不可用')
    let finish
    authorizedJSON.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await click('预览草稿')
    window.dispatchEvent(new Event('sources:locked'))
    finish({ ok: true, data: file })
    await flush()
    expect(URL.createObjectURL).toHaveBeenCalledTimes(1)
    expect(all('.editor-preview, .editor-layout')).toHaveLength(0)
    expect(get('[role="alert"]').textContent).toContain('主站已退出')
  })

  it('shows no draft or enabled writes to a non-admin viewer', async () => {
    authorizedJSON.mockResolvedValueOnce({ ok: false, status: 403 })
    await render(() => h(HomeEditor))
    expect(get('[role="alert"]').textContent).toContain('仅限管理员')
    expect(all('.editor-layout, .editor-preview')).toHaveLength(0)
    expect(button('保存草稿').disabled).toBe(true)
    expect(button('发布已保存草稿').disabled).toBe(true)
    expect(authorizedJSON).toHaveBeenCalledTimes(1)
  })
})
