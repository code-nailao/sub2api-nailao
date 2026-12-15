import { beforeEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { all, button, click, flush, get, input, render } from './portalDom'
import { MonitorError, monitorRead, monitorRequest } from '../intelligence-api'

vi.mock('../intelligence-api', async importOriginal => ({
  ...await importOriginal(),
  monitorRead: vi.fn(),
  monitorRequest: vi.fn()
}))

const plan = {
  id: 'a'.repeat(32), group_id: 1, revision: 2,
  name: '展示分组', model: 'test-model', reasoning_effort: 'medium', enabled: false,
  visibility: 'authenticated', candy_interval_seconds: 300, pelican_interval_seconds: 1200,
  daily_limit: 1, quota: 0, key_status: 'active'
}
const other = { ...plan, group_id: 2, id: 'b'.repeat(32), name: '第二分组' }
const settings = {
  revision: 5, plans: [plan, other], viewer_access: 'admin',
  groups: [{ id: 1, name: plan.name }, { id: 2, name: other.name }, { id: 3, name: '新增分组' }]
}
const candy = {
  id: 'c'.repeat(32), plan_id: plan.id, name: plan.name, model: plan.model,
  started_at: '2026-01-01T09:00:00Z', benchmark: 'candy', status: 'succeeded', verdict: 'passed',
  duration_ms: 800, has_result: true, has_html: false
}
const runs = [
  candy,
  { ...candy, id: 'd'.repeat(32), benchmark: 'creative', verdict: 'normal', has_result: false },
  { ...candy, id: 'e'.repeat(32), benchmark: 'pelican', verdict: 'unknown', status: 'failed', has_result: false }
]
function snapshot(admin) {
  return {
    can_manage: admin, viewer_access: admin ? 'admin' : 'authenticated',
    plans: [plan, other], runs, server_time: '2026-01-01T09:30:00Z'
  }
}

async function show(admin = false) {
  const { default: Intelligence } = await import('../Intelligence.vue')
  monitorRead.mockResolvedValue(snapshot(admin))
  await render(() => h(Intelligence))
}

async function openManager(label) {
  await click(label)
  await vi.dynamicImportSettled()
  await flush()
}

beforeEach(() => {
  monitorRead.mockReset()
  monitorRequest.mockReset()
  // jsdom does not implement the native dialog methods.
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value() { this.open = true } },
    close: { configurable: true, value() {
      if (!this.open) return
      this.open = false
      this.dispatchEvent(new Event('close'))
    } }
  })
})

describe('intelligence controls', () => {
  it('filters results, opens the selected record and refreshes without giving viewers write access', async () => {
    await show()
    expect(all('.section-actions button')).toHaveLength(0)
    expect(all('.settings-body, .order-list')).toHaveLength(0)
    expect(all('.history-bar.passed')).toHaveLength(1)
    expect(all('.history-bar.empty').every(bar => bar.tabIndex === -1)).toBe(true)
    expect(all('.art-card')).toHaveLength(2)
    await input('select[aria-label="绘图类型"]', 'creative')
    expect(all('.art-card')).toHaveLength(1)
    expect(get('.art-card .drawing-kind').textContent).toBe('自由发挥')
    await input('select[aria-label="作品状态"]', 'failed')
    expect(all('.art-card')).toHaveLength(0)
    await input('select[aria-label="绘图类型"]', 'all')
    expect(get('.art-card .drawing-kind').textContent).toBe('鹈鹕')
    monitorRead.mockResolvedValueOnce({ run: candy, answer: '测试结果' })
    get('.history-bar.passed').click()
    await flush()
    expect(monitorRead).toHaveBeenLastCalledWith('/runs/' + candy.id)
    expect(get('.detail-modal[open] pre').textContent).toBe('测试结果')
    get('[aria-label="关闭结果"]').click()
    get('[aria-label="刷新记录"]').click()
    await flush()
    expect(monitorRead).toHaveBeenCalledTimes(3)
    expect(monitorRequest).not.toHaveBeenCalled()
    window.dispatchEvent(new Event('sources:locked'))
    await flush()
    expect(all('.candy-card, .art-card')).toHaveLength(0)
    expect(get('.access-state').textContent).toContain('登录状态已变化')
  })

  it('preserves native constraints, disabled groups and units when editing an existing plan', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(settings)
    await openManager('检测设置')
    expect(get('.monitor-form h4').textContent).toBe('新建检测计划')
    expect(get('input[aria-label="展示名称"]').value).toBe('新增分组')
    expect(get('select[aria-label="本组可见范围"]').value).toBe('admin')
    expect(get('.monitor-form input[type="checkbox"]').checked).toBe(false)
    get('.plan-select').click()
    await flush()
    expect(get('select[aria-label="主站分组"]').disabled).toBe(true)
    expect(get('input[aria-label="模型"]').readOnly).toBe(true)
    const [candyInterval, drawingInterval, dailyLimit, quota] = all('.monitor-form input[type="number"]')
    expect([candyInterval.min, candyInterval.max, candyInterval.step]).toEqual(['0', '1440', '1'])
    expect([dailyLimit.min, dailyLimit.step, quota.min]).toEqual(['0.01', '0.01', '0'])
    await input(dailyLimit, '0')
    expect(get('.monitor-form').checkValidity()).toBe(false)
    await input(dailyLimit, '1.25')
    await input(candyInterval, '0')
    await input(drawingInterval, '7')
    await input('input[aria-label="展示名称"]', '新展示名称')
    get('.monitor-form input[type="checkbox"]').click()
    expect(get('.monitor-form').checkValidity()).toBe(true)
    monitorRequest.mockResolvedValueOnce(plan).mockResolvedValueOnce(settings)
    await click('保存配置')
    expect(monitorRequest).toHaveBeenNthCalledWith(2, '/plans/' + plan.id, 'PUT', {
      revision: plan.revision, group_id: plan.group_id, visibility: 'authenticated', name: '新展示名称',
      model: 'gpt-6-astra', reasoning_effort: 'medium', enabled: false, creative_every_five: true,
      candy_interval_seconds: 0, pelican_interval_seconds: 420, daily_limit: 1.25, quota: 0, expires_in_days: 0
    })
    expect(monitorRequest).toHaveBeenCalledTimes(3)
  })

  it('keeps the local order on conflict and reloads only when asked', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(structuredClone(settings))
    await openManager('调整顺序')
    expect(button('保存顺序').disabled).toBe(true)
    get('.order-handle').dispatchEvent(new KeyboardEvent('keydown', { altKey: true, key: 'ArrowDown' }))
    await flush()
    expect(get('.order-row strong').textContent).toBe(other.name)
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'settings_changed'))
    await click('保存顺序')
    expect(monitorRequest).toHaveBeenLastCalledWith('/order', 'PUT', {
      revision: settings.revision, plan_ids: [other.id, plan.id]
    })
    expect(get('.order-dialog[open] [role="alert"]').textContent).toContain('重新载入')
    expect(get('.order-row strong').textContent).toBe(other.name)
    expect(monitorRequest).toHaveBeenCalledTimes(2)
    monitorRequest.mockResolvedValueOnce(structuredClone(settings))
    await click('重新载入')
    expect(get('.order-row strong').textContent).toBe(plan.name)
    expect(button('保存顺序').disabled).toBe(true)
  })

  it('keeps the original manual request id after an uncertain response, with no automatic resubmission', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(settings)
    await openManager('检测设置')
    monitorRequest.mockRejectedValueOnce(new MonitorError(503, 'operation_failed'))
    await click('测糖果')
    const [url, method, request] = monitorRequest.mock.lastCall
    expect(url).toBe('/plans/' + plan.id + '/run')
    expect(method).toBe('POST')
    expect(request).toEqual({ benchmark: 'candy', request_id: expect.any(String) })
    expect(get('.settings-body [role="alert"]').textContent).toContain('提交结果待核对')
    expect(monitorRequest).toHaveBeenCalledTimes(2)
    monitorRequest.mockResolvedValueOnce({})
    await click('测糖果')
    expect(monitorRequest).toHaveBeenCalledTimes(3)
    expect(monitorRequest).toHaveBeenLastCalledWith(url, method, request)
  })

  it.each([
    ['检测设置', '/settings', '.settings-drawer', '.settings-body', '关闭检测设置', '.monitor-form'],
    ['调整顺序', '/order', '.order-dialog', '.order-body', '关闭排序', '.order-list']
  ])('shows %s immediately, then ignores an old response after close and reopen',
    async (label, path, dialog, body, close, content) => {
      await show(true)
      expect(monitorRequest).not.toHaveBeenCalled()
      const first = Promise.withResolvers()
      monitorRequest.mockReturnValueOnce(first.promise)
      await click(label)
      expect(get(dialog).open).toBe(true)
      expect(get(body).getAttribute('aria-busy')).toBe('true')
      expect(all(content)).toHaveLength(0)
      expect(monitorRequest).toHaveBeenCalledWith(path)
      get(`[aria-label="${close}"]`).click()
      await flush()
      expect(get(dialog).open).toBe(false)

      monitorRequest.mockResolvedValueOnce(structuredClone(settings))
      await openManager(label)
      expect(get(body).getAttribute('aria-busy')).toBe('false')
      expect(get(content)).toBeTruthy()
      const stale = structuredClone(settings)
      stale.plans[0].name = '过期分组'
      first.resolve(stale)
      await flush()
      expect(get(dialog).open).toBe(true)
      expect(get(body).textContent).toContain(plan.name)
      expect(get(body).textContent).not.toContain('过期分组')
      expect(monitorRequest.mock.calls).toEqual([[path], [path]])
    })

  it.each([
    ['检测设置', '/settings', '.settings-drawer', '.monitor-form'],
    ['调整顺序', '/order', '.order-dialog', '.order-list']
  ])('keeps %s open on a read failure and reloads only on request', async (label, path, dialog, content) => {
    await show(true)
    monitorRequest.mockRejectedValueOnce(new Error('读取错误'))
    await openManager(label)
    expect(get(dialog).open).toBe(true)
    expect(get(dialog + ' [role="alert"]').textContent).toContain('读取错误')
    expect(all(content)).toHaveLength(0)
    expect(monitorRequest.mock.calls).toEqual([[path]])
    monitorRequest.mockResolvedValueOnce(structuredClone(settings))
    await click('重新载入', get(dialog))
    await vi.dynamicImportSettled()
    expect(get(dialog).open).toBe(true)
    expect(all(dialog + ' [role="alert"]')).toHaveLength(0)
    expect(get(content)).toBeTruthy()
    expect(monitorRequest.mock.calls).toEqual([[path], [path]])
  })

  it('drops pending management reads when access changes or the session locks', async () => {
    await show(true)
    const pending = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(pending.promise)
    await click('检测设置')
    monitorRead.mockResolvedValueOnce(snapshot(false))
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    pending.resolve(settings)
    await vi.dynamicImportSettled()
    await flush()
    expect(get('.settings-drawer').open).toBe(false)
    expect(all('.section-actions button, .monitor-form')).toHaveLength(0)

    monitorRead.mockResolvedValueOnce(snapshot(true))
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    const order = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(order.promise)
    await click('调整顺序')
    window.dispatchEvent(new Event('sources:locked'))
    order.resolve(settings)
    await vi.dynamicImportSettled()
    await flush()
    expect(get('.order-dialog').open).toBe(false)
    expect(all('.order-list, .monitor-form')).toHaveLength(0)
    expect(get('.access-state').textContent).toContain('登录状态已变化')
    expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/order']])
  })

  it('selects an order position, saves one revision and synchronizes both lists', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(structuredClone(settings))
    await openManager('调整顺序')
    await input('.order-position-select', '1')
    expect(get('.order-row strong').textContent).toBe(other.name)
    expect(get('.order-notice').textContent).toContain('第 2 位')
    monitorRequest.mockResolvedValueOnce({ revision: settings.revision + 1 })
    monitorRead.mockResolvedValueOnce({ ...snapshot(true), plans: [other, plan] })
    await click('保存顺序')
    expect(monitorRequest.mock.calls).toEqual([
      ['/order'], ['/order', 'PUT', { revision: settings.revision, plan_ids: [other.id, plan.id] }]
    ])
    expect(get('.order-dialog').open).toBe(false)
    expect(get('.candy-card h3').textContent).toBe(other.name)
    expect(get('.gallery-group h3').textContent).toContain(other.name)
  })
})
