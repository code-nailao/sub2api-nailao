import { beforeEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { all, button, click, flush, get, input, render } from './portalDom'
import { MonitorError, monitorRead, monitorRequest } from '../intelligence-api'

vi.mock('../intelligence-api', async importOriginal => ({
  ...await importOriginal(),
  monitorRead: vi.fn(),
  monitorRequest: vi.fn()
}))

const oldModel = 'gpt-6-astra', newModel = 'gpt-6.3-astra'
const plan = {
  id: 'a'.repeat(32), group_id: 1, revision: 2,
  name: '展示分组', model: oldModel, reasoning_effort: 'medium', enabled: false,
  visibility: 'authenticated', candy_interval_seconds: 300, pelican_interval_seconds: 1200,
  daily_limit: 1, quota: 0, key_status: 'active'
}
const other = { ...plan, group_id: 2, id: 'b'.repeat(32), name: '第二分组' }
const settings = {
  revision: 5, models: [newModel, oldModel], default_model: newModel, plans: [plan, other], viewer_access: 'admin',
  groups: [{ id: 1, name: plan.name }, { id: 2, name: other.name }, { id: 3, name: '新增分组' }]
}
const candy = {
  id: 'c'.repeat(32), plan_id: plan.id, name: plan.name, model: plan.model,
  started_at: '2026-01-01T09:00:00Z', benchmark: 'candy', status: 'succeeded', verdict: 'passed',
  duration_ms: 800, has_result: true, has_html: false
}
const runs = [
  candy,
  { ...candy, id: 'd'.repeat(32), benchmark: 'creative', verdict: 'normal', has_html: true },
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

async function editFirst(value = settings) {
  await show(true)
  monitorRequest.mockResolvedValueOnce(value)
  await openManager('检测设置')
  get('.plan-select').click()
  await flush()
}

const switched = { ...plan, model: newModel, revision: plan.revision + 1 }
function confirmSave(updated = switched, options = settings) {
  const plans = [updated, other]
  monitorRequest.mockResolvedValueOnce(updated).mockResolvedValueOnce({ ...options, plans })
  monitorRead.mockResolvedValueOnce({ ...snapshot(true), viewer_access: options.viewer_access, plans })
}

beforeEach(() => {
  monitorRead.mockReset()
  monitorRequest.mockReset()
  sessionStorage.clear()
  vi.stubGlobal('IntersectionObserver', class {
    observe() {}
    disconnect() {}
  })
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
    expect(get('select[aria-label="模型"]').value).toBe(oldModel)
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
    confirmSave({ ...plan, revision: plan.revision + 1, daily_limit: 1.25, name: '新展示名称',
      candy_interval_seconds: 0, pelican_interval_seconds: 420, creative_every_five: true })
    await click('保存配置')
    expect(monitorRequest).toHaveBeenNthCalledWith(2, '/plans/' + plan.id, 'PUT', {
      revision: plan.revision, group_id: plan.group_id, visibility: 'authenticated', name: '新展示名称',
      model: oldModel, previous_model: oldModel, reasoning_effort: 'medium', enabled: false, creative_every_five: true,
      candy_interval_seconds: 0, pelican_interval_seconds: 420, daily_limit: 1.25, quota: 0
    })
    expect(monitorRequest).toHaveBeenCalledTimes(3)
  })

  it('uses the server default for creation and preserves a deliberate older selection', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(settings)
    await openManager('检测设置')
    const field = get('select[aria-label="模型"]')
    expect([...field.options].map(o => o.value)).toEqual(settings.models)
    expect(field.value).toBe(newModel)
    const created = { ...plan, name: '新增分组', id: 'f'.repeat(32), group_id: 3, model: newModel }
    monitorRequest.mockResolvedValueOnce(created).mockResolvedValueOnce({ ...settings, plans: [plan, other, created] })
    await click('创建专用 Key 并保存')
    expect(monitorRequest).toHaveBeenNthCalledWith(2, '/plans', 'POST', expect.objectContaining({ model: newModel, group_id: 3 }))
    expect(field.value).toBe(newModel)
    expect(get('.settings-drawer .eyebrow').textContent).toContain('已保存 ' + newModel)
    await input(field, oldModel)
    expect(button('测鹈鹕', all('.plan-row')[2]).disabled).toBe(true)
    expect(get('select[aria-label="模型"]')).toBe(field)
    const reverted = { ...created, model: oldModel, revision: created.revision + 1 }
    monitorRequest.mockResolvedValueOnce(reverted).mockResolvedValueOnce({ ...settings, plans: [plan, other, reverted] })
    await click('保存配置')
    expect(monitorRequest).toHaveBeenNthCalledWith(4, '/plans/' + created.id, 'PUT', expect.objectContaining({
      previous_model: newModel, model: oldModel, revision: created.revision, model_only: true
    }))
    expect(field.value).toBe(oldModel)
    expect(all('.plan-select')[2].textContent).toContain(oldModel)
    expect(button('测鹈鹕', all('.plan-row')[2]).disabled).toBe(false)
  })

  it('creates with a deliberately selected legacy model and the new-key lifetime', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(settings)
    await openManager('检测设置')
    await input('select[aria-label="模型"]', oldModel)
    const created = { ...plan, id: 'f'.repeat(32), group_id: 3, name: '新增分组' }
    confirmSave(created)
    await click('创建专用 Key 并保存')
    expect(monitorRequest).toHaveBeenNthCalledWith(2, '/plans', 'POST', expect.objectContaining({
      model: oldModel, group_id: 3, expires_in_days: 30
    }))
    expect(get('select[aria-label="模型"]').value).toBe(oldModel)
  })

  it('guards a model-only switch with the exact original name, limits and non-minute cadences', async () => {
    const original = { ...plan, name: ' 展示分组 ', candy_interval_seconds: 90, pelican_interval_seconds: 123,
      expires_at: '2027-01-01T00:00:00Z', daily_limit: 0.005, quota: 3.125 }
    await editFirst({ ...settings, plans: [original, other] })
    await input('select[aria-label="模型"]', newModel)
    expect(get('.monitor-form').checkValidity()).toBe(true)
    const [candyInterval, drawingInterval] = all('.monitor-form input[type="number"]')
    expect([candyInterval.value, drawingInterval.value]).toEqual(['90', '123'])
    await input(candyInterval, '90.5')
    expect(get('.monitor-form').checkValidity()).toBe(false)
    await input(candyInterval, '90')
    confirmSave({ ...original, model: newModel, revision: original.revision + 1 })
    await click('保存配置')
    expect(monitorRequest.mock.calls[1]).toEqual(['/plans/' + original.id, 'PUT', {
      revision: original.revision, group_id: original.group_id, name: original.name, visibility: original.visibility,
      previous_model: oldModel, model: newModel, model_only: true, reasoning_effort: 'medium', enabled: false,
      creative_every_five: false, candy_interval_seconds: 90, pelican_interval_seconds: 123, daily_limit: 0.005, quota: 3.125
    }])
    expect(get('.history-footer').textContent).toContain('90 秒')
    expect(get('.gallery-group-identity').textContent).toContain('123 秒')
    expect(get('.settings-drawer .eyebrow').textContent).toContain('已保存 ' + newModel)
  })

  it.each([
    ['pause', 0, 0], ['model', 4, 2], ['visibility', 2, 100001],
  ])('allows a %s change while preserving existing nonstandard limits', async (field, daily_limit, quota) => {
    const original = { ...plan, enabled: true, daily_limit, quota }
    await editFirst({ ...settings, plans: [original] })
    const change = field === 'pause' ? { enabled: false } : field === 'model' ? { model: newModel } : { visibility: 'admin' }
    if (field === 'pause') all('.monitor-form input[type=checkbox]')[1].click()
    if (field === 'model') await input('select[aria-label="模型"]', newModel)
    if (field === 'visibility') await input('select[aria-label="本组可见范围"]', 'admin')
    await flush()
    expect(get('.monitor-form').checkValidity()).toBe(true)
    confirmSave({ ...original, ...change, revision: original.revision + 1 })
    await click('保存配置')
    expect(monitorRequest.mock.calls[1][2]).toMatchObject({ ...change, daily_limit, quota })
    expect(Boolean(monitorRequest.mock.calls[1][2].model_only)).toBe(field === 'model')
    expect(get('.settings-drawer .eyebrow').textContent).toContain('已保存')
  })

  it.each(['0.5', '100001'])('rejects an explicit invalid total quota of %s before saving', async quota => {
    await editFirst()
    await input(all('.monitor-form input[type=number]')[3], quota)
    await click('保存配置')
    expect(monitorRequest.mock.calls).toEqual([['/settings']])
    expect(get('.form-error').textContent).toContain('总额度')
  })

  it.each(['visibility', 'quota', 'daily_limit'])('preserves an explicit %s edit alongside the model switch', async field => {
    await editFirst()
    await input('select[aria-label="模型"]', newModel)
    if (field === 'visibility') await input('select[aria-label="本组可见范围"]', 'admin')
    else await input(all('.monitor-form input[type="number"]')[field === 'quota' ? 3 : 2], '4')
    const change = { [field]: field === 'visibility' ? 'admin' : 4 }
    confirmSave({ ...switched, ...change, revision: field === 'visibility' ? switched.revision : plan.revision + 2 })
    await click('保存配置')
    const payload = monitorRequest.mock.calls[1][2]
    expect(payload).toMatchObject({ model: newModel, previous_model: oldModel, revision: plan.revision,
      visibility: plan.visibility, daily_limit: plan.daily_limit, quota: plan.quota, ...change })
    expect(payload.model_only).toBeFalsy()
    expect(payload).not.toHaveProperty('expires_in_days')
    expect(get('.settings-drawer .eyebrow').textContent).toContain('已保存 ' + newModel)
  })

  it('serializes access changes with saving and rejects a late read from a closed panel', async () => {
    await editFirst()
    const pending = Promise.withResolvers()
    const visible = { ...settings, revision: settings.revision + 1, viewer_access: 'authenticated' }
    monitorRequest.mockResolvedValueOnce({ revision: visible.revision }).mockReturnValueOnce(pending.promise)
    await input('select[aria-label="访问范围"]', visible.viewer_access)
    await flush()
    expect(monitorRequest.mock.lastCall).toEqual(['/settings'])
    expect(button('保存配置').disabled).toBe(true)
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    monitorRequest.mockResolvedValueOnce(visible)
    await openManager('检测设置')
    get('.plan-select').click()
    await flush()
    await input('select[aria-label="模型"]', newModel)
    confirmSave(switched, visible)
    await click('保存配置')
    pending.resolve(visible)
    await flush()
    expect(get('.plan-select').textContent).toContain(newModel)
    expect(get('select[aria-label="模型"]').value).toBe(newModel)
    expect(button('测糖果').disabled).toBe(false)
    expect(get('.inline-notice').textContent).toContain('检测配置已保存')
  })

  it('keeps the original revision and unsaved edits when an access read sees another model', async () => {
    await editFirst()
    await input('input[aria-label="展示名称"]', '编辑中')
    await input('select[aria-label="模型"]', newModel)
    const visible = { ...settings, revision: settings.revision + 1, viewer_access: 'authenticated', plans: [switched, other] }
    monitorRequest.mockResolvedValueOnce({ revision: visible.revision }).mockResolvedValueOnce(visible)
    await input('select[aria-label="访问范围"]', visible.viewer_access)
    await flush()
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'settings_changed'))
    await click('保存配置')
    expect(monitorRequest.mock.lastCall[2]).toMatchObject({
      revision: plan.revision, previous_model: oldModel, model: newModel, name: '编辑中'
    })
    expect(get('.settings-body [role="alert"]').textContent).toContain('配置或型号已变化')
    expect(get('input[aria-label="展示名称"]').value).toBe('编辑中')
  })

  it('updates both result panels after an edit, ignoring an older snapshot in flight', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(settings)
    await openManager('检测设置')
    get('.plan-select').click()
    await flush()
    const pending = Promise.withResolvers()
    monitorRead.mockReturnValueOnce(pending.promise)
    document.dispatchEvent(new Event('visibilitychange'))
    const updated = { ...plan, model: newModel, revision: plan.revision + 1 }
    await input('select[aria-label="模型"]', newModel)
    monitorRequest.mockResolvedValueOnce(updated).mockResolvedValueOnce({ ...settings, plans: [updated, other] })
    monitorRead.mockResolvedValueOnce({ ...snapshot(true), plans: [updated, other] })
    await click('保存配置')
    pending.resolve(snapshot(true))
    await flush()
    expect(get('.model-line').textContent).toContain(newModel)
    expect(get('.gallery-group-identity').textContent).toContain(newModel)
    expect(get('select[aria-label="模型"]').value).toBe(newModel)
    expect(all('.history-bar.passed, .art-card')).toHaveLength(0)
    expect(get('.history-label').textContent).toContain('等待首次检测')
    await input('select[aria-label="记录模型"]', oldModel)
    expect(get('.model-line').textContent).toContain('历史型号')
    expect(get('.gallery-group-identity').textContent).toContain('历史型号')
    expect(all('.history-bar.passed')).toHaveLength(1)
    expect(all('.art-card')).toHaveLength(2)
    expect(monitorRequest).toHaveBeenCalledTimes(3)
  })

  it('separates models in rates, art filters and detail navigation, even with old grades', async () => {
    const { default: Intelligence } = await import('../Intelligence.vue')
    const next = { ...plan, model: newModel }
    const wrong = { ...candy, id: '1'.repeat(32), model: newModel, verdict: 'incorrect', has_result: false }
    const reference = { ...runs[1], id: '2'.repeat(32), model: newModel, verdict: 'degraded' }
    const missing = { ...candy, id: '3'.repeat(32), model: '', has_result: false }
    monitorRead.mockResolvedValue({ ...snapshot(false), plans: [next, other], runs: [...runs, wrong, reference, missing] })
    await render(() => h(Intelligence))
    expect(get('.metric-value').textContent).toContain('0.0%')
    expect(all('.history-bar.incorrect')).toHaveLength(1)
    expect(all('.history-bar.passed')).toHaveLength(0)
    get('.history-bar.incorrect').click()
    await flush()
    expect(get('.detail-meta').textContent).toContain(newModel)
    expect(button('下一条 →').disabled).toBe(true)
    expect(button('← 上一条').disabled).toBe(true)
    get('[aria-label="关闭结果"]').click()
    await flush()
    for (const state of ['normal', 'degraded', 'unknown', 'failed']) {
      await input('select[aria-label="作品状态"]', state)
      expect(all('.art-card')).toHaveLength(0)
    }
    await input('select[aria-label="作品状态"]', 'reference')
    expect(get('.art-status').textContent).toBe('仅供参考')
    monitorRead.mockResolvedValueOnce({ run: reference, html: '<svg></svg>' })
    get('.art-overlay').click()
    await flush()
    expect(get('.detail-meta [data-verdict]').textContent).toBe('仅供参考')
    expect(button('下一条 →').disabled).toBe(true)
    get('[aria-label="关闭结果"]').click()
    await flush()
    await input('select[aria-label="记录模型"]', oldModel)
    expect(get('.metric-value').textContent).toContain('100.0%')
    expect(all('.art-card')).toHaveLength(0)
    await input('select[aria-label="作品状态"]', 'normal')
    expect(get('.art-card strong').textContent).toBe(oldModel)
    await input('select[aria-label="记录模型"]', '')
    expect(get('.model-line').textContent).toContain('型号未记录')
    expect(all('.history-bar.passed')).toHaveLength(1)
    expect(monitorRequest).not.toHaveBeenCalled()
  })

  it('does not silently substitute a missing option or submit without the catalog', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce({ ...settings, models: [newModel] })
    await openManager('检测设置')
    get('.plan-select').click()
    await flush()
    const field = get('select[aria-label="模型"]')
    expect(field.value).toBe(oldModel)
    expect(field.selectedOptions[0].textContent).toContain('不可用')
    expect(button('保存配置').disabled).toBe(true)
    expect(button('测糖果').disabled).toBe(true)
    await input(field, newModel)
    monitorRequest.mockRejectedValueOnce(new MonitorError(403, 'plan_owner_required'))
    await click('保存配置')
    expect(get('.settings-body [role="alert"]').textContent).toContain('创建该计划的管理员')
    expect(field.value).toBe(newModel)
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    monitorRequest.mockResolvedValueOnce({ ...settings, models: undefined, default_model: undefined })
    await openManager('检测设置')
    expect(button('创建专用 Key 并保存').disabled).toBe(true)
    expect(get('.monitor-form [role="alert"]').textContent).toContain('模型选项')
    expect(monitorRequest).toHaveBeenCalledTimes(3)
  })

  it.each([['model_unavailable', '型号不可用'], ['test_access_denied', '访问权限'], ['model_mismatch', '型号与请求不一致']])(
    'explains %s in the administrator result', async (error_code, message) => {
      const { default: Intelligence } = await import('../Intelligence.vue')
      const failed = { ...candy, status: error_code === 'model_mismatch' ? 'unknown' : 'failed', verdict: 'unknown', has_result: false, error_code }
      monitorRead.mockResolvedValue({ ...snapshot(true), runs: [failed] })
      await render(() => h(Intelligence))
      get('.history-bar.error').click()
      await flush()
      expect(get('.detail-modal .settings-note').textContent).toContain(message)
      expect(monitorRequest).not.toHaveBeenCalled()
    })

  it.each(['lock', 'snapshot', 'detail', 'demotion'])('clears the tooltip, private result and late responses on %s', async cause => {
    await show(true)
    const bar = get('.history-bar.passed')
    bar.dispatchEvent(new MouseEvent('mouseenter'))
    await flush()
    expect(get('[role=tooltip]').textContent).toContain(oldModel)
    const pending = Promise.withResolvers()
    monitorRead.mockReturnValueOnce(pending.promise)
    bar.click()
    await flush()
    expect(get('.detail-modal').open).toBe(true)
    if (cause === 'lock') window.dispatchEvent(new Event('sources:locked'))
    else if (cause === 'detail') pending.reject(new MonitorError(403, 'admin_required'))
    else {
      if (cause === 'snapshot') monitorRead.mockRejectedValueOnce(new MonitorError(403, 'admin_required'))
      else monitorRead.mockResolvedValueOnce({ ...snapshot(false), plans: [other], runs: [] })
      document.dispatchEvent(new Event('visibilitychange'))
    }
    await flush()
    pending.resolve({ run: candy, answer: '旧结果' })
    await flush()
    expect(all('[role=tooltip], .detail-modal[open], .detail-modal pre, .section-actions button')).toHaveLength(0)
    expect(document.body.textContent).not.toContain(plan.name)
  })

  it.each(['save', 'readback', 'visibility', 'manual', 'order'])('rechecks the read-only view on admin_required from %s', async source => {
    const denied = new MonitorError(403, 'admin_required')
    const recheck = Promise.withResolvers()
    if (source === 'order') await show(true)
    else await editFirst()
    monitorRead.mockReturnValueOnce(recheck.promise)
    if (source === 'readback') monitorRequest.mockResolvedValueOnce(switched)
    monitorRequest.mockRejectedValueOnce(denied)
    if (source === 'order') await openManager('调整顺序')
    else if (source === 'visibility') await input('select[aria-label="访问范围"]', 'authenticated')
    else if (source === 'manual') await click('测糖果')
    else {
      await input('select[aria-label="模型"]', newModel)
      await click('保存配置')
    }
    await flush()
    expect(all('dialog[open], .plan-row, .monitor-form, .candy-card, .section-actions button')).toHaveLength(0)
    expect(monitorRead).toHaveBeenCalledTimes(2)
    recheck.resolve({ ...snapshot(false), plans: [other], runs: [] })
    await flush()
    expect(get('.candy-card h3').textContent).toBe(other.name)
    expect(document.body.textContent).not.toContain(plan.name)
    expect(get('.inline-notice').textContent).toContain('管理员权限')
  })

  it.each(['pelican', 'creative'])('keeps blank %s results unknown in the list and detail even with a stale HTML flag', async benchmark => {
    const { default: Intelligence } = await import('../Intelligence.vue')
    const blank = { ...candy, benchmark, model: newModel, has_html: true, verdict: 'unknown' }
    monitorRead.mockResolvedValueOnce({ ...snapshot(false), plans: [switched], runs: [blank] })
      .mockResolvedValueOnce({ run: blank, html: ' \n\t ' })
    await render(() => h(Intelligence))
    await input('select[aria-label="作品状态"]', 'reference')
    expect(all('.art-card')).toHaveLength(0)
    await input('select[aria-label="作品状态"]', 'unknown')
    expect(get('.art-status').textContent).toBe('无法判定')
    get('.art-overlay').click()
    await flush()
    expect(get('.detail-meta [data-verdict]').textContent).toBe('无法判定')
    expect(get('.detail-preview .failed-preview').textContent).toContain('未产生')
    expect(all('.art-viewport, iframe, .preview-modes')).toHaveLength(0)
  })

  it('does not create a thumbnail or a reference verdict from an empty result body', async () => {
    const { default: Intelligence } = await import('../Intelligence.vue')
    const blank = { ...runs[1], model: newModel, verdict: 'reference' }
    vi.stubGlobal('IntersectionObserver', class {
      constructor(callback) { this.callback = callback }
      observe() { this.callback([{ isIntersecting: true }]) }
      disconnect() {}
    })
    monitorRead.mockResolvedValueOnce({ ...snapshot(false), plans: [switched], runs: [blank] })
      .mockResolvedValueOnce({ run: blank, html: '  \t' })
    await render(() => h(Intelligence))
    await flush()
    expect(monitorRead.mock.lastCall).toEqual(['/runs/' + blank.id])
    expect(all('.art-viewport, iframe')).toHaveLength(0)
    expect(get('.art-status').textContent).toBe('无法判定')
    await input('select[aria-label="作品状态"]', 'reference')
    expect(all('.art-card')).toHaveLength(0)
  })

  it('shows an explicit refresh requirement and drops obsolete records', async () => {
    await show(true)
    monitorRead.mockRejectedValueOnce(new MonitorError(409, 'model_refresh_required'))
    get('[aria-label="刷新记录"]').click()
    await flush()
    expect(all('.candy-card, .art-card')).toHaveLength(0)
    expect(get('.access-state').textContent).toContain('刷新页面')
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
    expect(request).toEqual({ benchmark: 'candy', request_id: expect.any(String), model: oldModel })
    expect(get('.settings-body [role="alert"]').textContent).toContain('提交结果待核对')
    expect(monitorRequest).toHaveBeenCalledTimes(2)
    monitorRequest.mockResolvedValueOnce({model: oldModel})
    await click('找回糖果请求')
    expect(monitorRequest).toHaveBeenCalledTimes(3)
    expect(monitorRequest).toHaveBeenLastCalledWith(url + '/lookup', method, { benchmark: 'candy', request_id: request.request_id })
  })

  it('recovers the original intent after the displayed model changed without a new request id', async () => {
    await editFirst()
    monitorRequest.mockRejectedValueOnce(new MonitorError(503, 'operation_failed'))
    await click('测糖果')
    const original = monitorRequest.mock.lastCall[2]
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    monitorRequest.mockResolvedValueOnce({ ...settings, plans: [switched] })
    await openManager('检测设置')
    monitorRequest.mockResolvedValueOnce(candy)
    await click('找回糖果请求')
    expect(monitorRequest.mock.lastCall).toEqual(['/plans/' + plan.id + '/run/lookup', 'POST', {
      benchmark: 'candy', request_id: original.request_id
    }])
    expect(get('.inline-notice').textContent).toContain('原请求')
    expect(monitorRequest.mock.calls.filter(([path]) => path.endsWith('/run'))).toHaveLength(1)
  })

  it('keeps the lookup when an acknowledgement arrives after closing the drawer', async () => {
    await editFirst()
    const delayed = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(delayed.promise)
    await click('测糖果')
    const original = monitorRequest.mock.lastCall[2]
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    delayed.resolve(candy)
    await flush()
    monitorRequest.mockResolvedValueOnce(settings)
    await openManager('检测设置')
    monitorRequest.mockResolvedValueOnce(candy)
    await click('找回糖果请求')
    expect(monitorRequest.mock.lastCall).toEqual(['/plans/' + plan.id + '/run/lookup', 'POST', {
      benchmark: 'candy', request_id: original.request_id
    }])
    expect(monitorRequest.mock.calls.filter(([path]) => path.endsWith('/run'))).toHaveLength(1)
  })

  it('submits exactly the displayed model and stops on a model conflict', async () => {
    await editFirst({ ...settings, plans: [switched, other] })
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'settings_changed'))
    await click('测鹈鹕')
    expect(monitorRequest.mock.lastCall).toEqual(['/plans/' + plan.id + '/run', 'POST', {
      request_id: expect.any(String), benchmark: 'pelican', model: newModel
    }])
    expect(get('.form-error').textContent).toContain('配置或型号已变化')
    expect(monitorRequest).toHaveBeenCalledTimes(2)
  })

  it('does not retry an ambiguous 408 or fall back to a new submission when lookup is unavailable', async () => {
    await editFirst()
    monitorRequest.mockRejectedValueOnce(new MonitorError(408, 'operation_failed'))
    await click('自由发挥')
    const original = monitorRequest.mock.lastCall[2]
    monitorRequest.mockRejectedValueOnce(new MonitorError(503, 'operation_failed'))
    await click('找回自由发挥请求')
    expect(monitorRequest.mock.lastCall).toEqual(['/plans/' + plan.id + '/run/lookup', 'POST', {
      benchmark: 'creative', request_id: original.request_id
    }])
    expect(get('.form-error').textContent).toContain('未找回')
    expect(button('找回自由发挥请求').disabled).toBe(false)
    expect(monitorRequest).toHaveBeenCalledTimes(3)
  })

  it('ignores a late history read and manual acknowledgement after access was revoked', async () => {
    await editFirst()
    vi.stubGlobal('confirm', () => true)
    const historyRead = Promise.withResolvers()
    monitorRequest.mockResolvedValueOnce({ removed_ids: [candy.id] }).mockReturnValueOnce(historyRead.promise)
    await click('重置记录')
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    monitorRequest.mockResolvedValueOnce(settings)
    await openManager('检测设置')
    const manual = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(manual.promise)
    await click('测糖果')
    monitorRead.mockResolvedValueOnce({ ...snapshot(false), plans: [other], runs: [] })
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    historyRead.resolve(settings)
    manual.resolve(candy)
    await flush()
    expect(all('.settings-body, .inline-notice, .section-actions button')).toHaveLength(0)
    expect(document.body.textContent).not.toContain(plan.name)
    expect(monitorRead).toHaveBeenCalledTimes(2)
  })

  it('rejects an unexpected version for a model-only switch without accepting it as saved', async () => {
    await editFirst()
    await input('select[aria-label="模型"]', newModel)
    monitorRequest.mockResolvedValueOnce({ ...switched, revision: plan.revision + 2 })
    await click('保存配置')
    expect(get('.form-error').textContent).toContain('配置或型号已变化')
    expect(button('测糖果').disabled).toBe(true)
    expect(monitorRequest).toHaveBeenCalledTimes(2)
  })

  it('ignores a poll started before an order guard conflict and keeps drag, keyboard and save disabled', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(structuredClone(settings))
    await openManager('调整顺序')
    await input('.order-position-select', '1')
    const stale = Promise.withResolvers()
    monitorRead.mockReturnValueOnce(stale.promise)
    document.dispatchEvent(new Event('visibilitychange'))
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'model_guard_active'))
    await click('保存顺序')
    expect(button('保存顺序').disabled).toBe(true)
    stale.resolve({ ...snapshot(true), model_guard: false })
    await flush()
    const controls = all('.order-position-select, .order-handle')
    expect.soft(controls).toHaveLength(4)
    expect.soft(controls.every(el => el.disabled)).toBe(true)
    expect.soft(button('调整顺序').disabled).toBe(true)
    expect.soft(button('保存顺序').disabled).toBe(true)
    await click('保存顺序')
    expect.soft(monitorRequest.mock.calls.filter(([, method]) => method === 'PUT')).toHaveLength(1)
    get('.order-handle').dispatchEvent(new KeyboardEvent('keydown', { altKey: true, key: 'ArrowDown' }))
    await flush()
    expect.soft(get('.order-row strong').textContent).toBe(other.name)
    monitorRead.mockResolvedValueOnce({ ...snapshot(true), model_guard: false })
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    expect(button('保存顺序').disabled).toBe(false)
    expect(all('.order-dialog [role="alert"], .inline-notice.is-warning')).toHaveLength(0)
  })

  it('keeps the settings guard across a late poll, drawer close and an inconclusive read', async () => {
    await show(true)
    const stale = Promise.withResolvers()
    monitorRead.mockReturnValueOnce(stale.promise)
    document.dispatchEvent(new Event('visibilitychange'))
    monitorRequest.mockResolvedValueOnce({ ...settings, model_guard: true })
    await openManager('检测设置')
    stale.resolve({ ...snapshot(true), model_guard: false })
    await flush()
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    expect(button('调整顺序').disabled).toBe(true)
    monitorRead.mockResolvedValueOnce(snapshot(true))
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    expect(button('调整顺序').disabled).toBe(true)
    monitorRequest.mockResolvedValueOnce({ ...settings, model_guard: false })
    await openManager('检测设置')
    expect(button('调整顺序').disabled).toBe(false)
    expect(button('测糖果').disabled).toBe(false)
  })

  it('applies a late guard to a reopened drawer and rejects older settings without issuing a second write', async () => {
    await editFirst()
    const write = Promise.withResolvers(), read = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(write.promise).mockReturnValueOnce(read.promise)
    await click('保存配置')
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    await openManager('检测设置')
    write.reject(new MonitorError(409, 'model_guard_active'))
    await flush()
    read.resolve({ ...settings, model_guard: false })
    await flush()
    expect(button('调整顺序').disabled).toBe(true)
    expect(all('.monitor-form, .plan-row')).toHaveLength(0)
    expect(monitorRequest.mock.calls.filter(([, method]) => method)).toHaveLength(1)
  })

  it('does not fill the drawer from settings issued before a guarded snapshot', async () => {
    await show(true)
    const stale = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(stale.promise)
    await openManager('检测设置')
    monitorRead.mockResolvedValueOnce({ ...snapshot(true), model_guard: true })
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    stale.resolve({ ...settings, model_guard: false })
    await flush()
    expect(all('.monitor-form, .plan-row')).toHaveLength(0)
    expect(button('调整顺序').disabled).toBe(true)
    monitorRequest.mockResolvedValueOnce({ ...settings, model_guard: true })
    await click('重新载入', get('.settings-body'))
    await vi.dynamicImportSettled()
    expect(button('测糖果').disabled).toBe(true)
    expect(button('创建专用 Key 并保存').disabled).toBe(true)
    expect(get('select[aria-label="访问范围"]').disabled).toBe(true)
    expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/settings']])
  })

  it('keeps polling after an explicit guard even if the previous read has not settled', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      const { default: Intelligence } = await import('../Intelligence.vue')
      const pending = Promise.withResolvers()
      monitorRead.mockResolvedValueOnce(snapshot(true)).mockReturnValueOnce(pending.promise)
        .mockResolvedValueOnce({ ...snapshot(true), model_guard: false })
      const mount = render(() => h(Intelligence))
      await vi.advanceTimersByTimeAsync(1)
      await mount
      document.dispatchEvent(new Event('visibilitychange'))
      monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'model_guard_active'))
      button('调整顺序').click()
      await vi.advanceTimersByTimeAsync(5)
      expect(button('调整顺序').disabled).toBe(true)
      await vi.advanceTimersByTimeAsync(60000)
      expect(monitorRead).toHaveBeenCalledTimes(3)
      expect(button('调整顺序').disabled).toBe(false)
      pending.resolve({ ...snapshot(true), model_guard: true })
      await vi.advanceTimersByTimeAsync(1)
      expect(button('调整顺序').disabled).toBe(false)
    } finally { vi.useRealTimers() }
  })

  it('blocks all writes when a guard arrives before a delayed reconciliation read, even across recovery', async () => {
    const flagged = { ...settings, model_guard: false, plans: [{ ...plan, limits_need_review: true }, other] }
    await editFirst(flagged)
    const pending = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(pending.promise)
    await click('已核对主站，同步限额')
    monitorRead.mockResolvedValueOnce({ ...snapshot(true), model_guard: true })
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    expect(all('.monitor-form input, .monitor-form select, .monitor-form button').every(el => el.disabled)).toBe(true)
    expect(button('已核对主站，同步限额').disabled).toBe(true)
    monitorRead.mockResolvedValueOnce({ ...snapshot(true), model_guard: false })
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    pending.resolve(flagged)
    await flush()
    expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/settings']])
    expect(get('.form-error').textContent).toContain('变化')
    expect(button('已核对主站，同步限额').disabled).toBe(false)
  })

  it('does not let a guard hide revocation returned by an earlier poll', async () => {
    await editFirst()
    const pending = Promise.withResolvers()
    monitorRead.mockReturnValueOnce(pending.promise)
    document.dispatchEvent(new Event('visibilitychange'))
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'model_guard_active'))
    await click('保存配置')
    pending.resolve({ ...snapshot(false), model_guard: false, plans: [other], runs: [] })
    await flush()
    expect(all('.section-actions button, .settings-body, dialog[open]')).toHaveLength(0)
    expect(document.body.textContent).not.toContain(plan.name)
    expect(get('.candy-card h3').textContent).toBe(other.name)
  })

  it('uses effective snapshot enablement for the public cards without revealing why a plan was held', async () => {
    await show()
    for (const enabled of [true, false, true]) {
      monitorRead.mockResolvedValueOnce({ ...snapshot(false), plans: [{ ...plan, enabled }], runs: [] })
      document.dispatchEvent(new Event('visibilitychange'))
      await flush()
      expect(all('.model-line .paused')).toHaveLength(enabled ? 0 : 1)
      expect(get('.gallery-group-identity').textContent.includes('下一次')).toBe(enabled)
      expect(document.body.textContent).not.toMatch(/待核对|限额|主站密钥/)
      expect(monitorRequest).not.toHaveBeenCalled()
    }
  })

  it('keeps guarded snapshots readable and prevents changing order even for a previously open panel', async () => {
    await show(true)
    monitorRequest.mockResolvedValueOnce(structuredClone(settings))
    await openManager('调整顺序')
    await input('.order-position-select', '1')
    expect(button('保存顺序').disabled).toBe(false)
    monitorRead.mockResolvedValueOnce({ ...snapshot(true), model_guard: true })
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    expect(get('.inline-notice').textContent).toContain('只读')
    expect(button('保存顺序').disabled).toBe(true)
    expect(button('调整顺序').disabled).toBe(true)
    expect(all('.candy-card')).toHaveLength(2)
    expect(monitorRequest).toHaveBeenCalledTimes(1)
  })

  it.each([[404, 'record_unavailable'], [409, 'settings_changed']])(
    'allows lookup alone during a guard and never creates another request on %s', async (status, code) => {
      const id = 'pending-synthetic-id'
      sessionStorage.setItem('sources:intelligence-manual:' + plan.id + ':candy', id)
      await editFirst({ ...settings, model_guard: true })
      expect(get('.settings-body').textContent).toContain('只读')
      expect(get('select[aria-label="访问范围"]').disabled).toBe(true)
      expect(get('select[aria-label="模型"]').disabled).toBe(true)
      for (const label of ['测鹈鹕', '自由发挥', '重置记录', '删除分组', '保存配置', '＋ 添加分组']) {
        expect(button(label).disabled).toBe(true)
      }
      monitorRequest.mockRejectedValueOnce(new MonitorError(status, code))
      await click('找回糖果请求')
      expect(get('.form-error').textContent).toContain('未找回')
      expect(button('找回糖果请求').disabled).toBe(false)
      expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/plans/' + plan.id + '/run/lookup', 'POST', {
        benchmark: 'candy', request_id: id
      }]])
    })

  it('turns a late guard conflict into read-only controls without retrying or discarding edits', async () => {
    await editFirst()
    await input('select[aria-label="模型"]', newModel)
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'model_guard_active'))
    await click('保存配置')
    expect(get('.form-error').textContent).toContain('只读')
    expect(get('select[aria-label="模型"]').value).toBe(newModel)
    expect(button('保存配置').disabled).toBe(true)
    expect(button('测糖果', all('.plan-row')[1]).disabled).toBe(true)
    expect(monitorRequest).toHaveBeenCalledTimes(2)
  })

  it('syncs pending limits only on confirmation using a fresh, unmodified full plan, then reads it back', async () => {
    await editFirst()
    await input('input[aria-label="展示名称"]', '草稿')
    await input('select[aria-label="模型"]', newModel)
    await input(all('.monitor-form input[type="number"]')[3], '4')
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'key_limits_need_review'))
    await click('保存配置')
    expect(get('.settings-body').textContent).toContain('核对主站')
    expect(button('保存配置').disabled).toBe(true)
    expect(monitorRequest).toHaveBeenCalledTimes(2)
    const latest = { ...plan, name: ' 核对 ', revision: 5, daily_limit: 2, quota: 7, limits_need_review: true }
    const checked = { ...latest, revision: 6, quota: 5, limits_need_review: false, limits_resume_required: true }
    monitorRequest.mockResolvedValueOnce({ ...settings, plans: [latest, other] })
    confirmSave(checked)
    await click('已核对主站，同步限额')
    expect(monitorRequest.mock.calls.slice(2)).toEqual([
      ['/settings'], ['/plans/' + plan.id, 'PUT', {
        revision: latest.revision, group_id: plan.group_id, name: latest.name, visibility: plan.visibility, model: oldModel,
        previous_model: oldModel, reasoning_effort: 'medium', enabled: false, creative_every_five: false,
        candy_interval_seconds: 300, pelican_interval_seconds: 1200, daily_limit: 2, quota: 7
      }], ['/settings']
    ])
    expect(get('select[aria-label="模型"]').value).toBe(oldModel)
    expect(all('.monitor-form input[type="number"]')[3].value).toBe('5')
    expect(button('保存配置').disabled).toBe(true)
    expect(get('.settings-body').textContent).toContain('已核对')
    expect(get('.settings-body').textContent).toContain('暂停')
    expect(button('测糖果').disabled).toBe(true)
    expect(monitorRequest).toHaveBeenCalledTimes(5)
  })

  const flagged = { ...plan, enabled: true, limits_need_review: true }
  const held = { ...flagged, enabled: false, revision: flagged.revision + 1, daily_limit: 2,
    limits_need_review: false, limits_resume_required: true }
  const pendingSettings = { ...settings, plans: [flagged] }
  const syncLabel = '已核对主站，同步限额'
  const missing = { ...held, key_status: 'key_unavailable', limits_resume_required: false, daily_limit: flagged.daily_limit }

  it('keeps confirmed plans paused until the administrator explicitly enables the unchanged plan', async () => {
    await editFirst(pendingSettings)
    const enable = all('.monitor-form input[type=checkbox]')[1]
    expect(enable.checked).toBe(true)
    expect(enable.disabled).toBe(true)
    monitorRequest.mockResolvedValueOnce(pendingSettings)
    confirmSave(held)
    await click(syncLabel)
    expect(monitorRequest.mock.calls[2][2]).toMatchObject({ enabled: true, daily_limit: flagged.daily_limit })
    expect(enable.checked).toBe(false)
    expect(enable.disabled).toBe(false)
    expect(get('input[aria-label="展示名称"]').disabled).toBe(true)
    expect(get('.model-line').textContent).toContain('已暂停')
    expect(get('.gallery-group-identity').textContent).not.toContain('下一次')
    expect(button('测糖果').disabled).toBe(true)
    get('.monitor-form').dispatchEvent(new Event('submit', { cancelable: true }))
    await flush()
    expect(monitorRequest).toHaveBeenCalledTimes(4)
    enable.click()
    await flush()
    expect(get('select[aria-label="模型"]').disabled).toBe(true)
    expect(button('测糖果').disabled).toBe(true)
    confirmSave({ ...held, enabled: true, limits_resume_required: false, revision: held.revision + 1 })
    await click('保存配置')
    expect(monitorRequest.mock.calls[4][2]).toEqual({
      ...monitorRequest.mock.calls[2][2], revision: held.revision, enabled: true, daily_limit: held.daily_limit
    })
    expect(button('测糖果').disabled).toBe(false)
    expect(get('.model-line').textContent).not.toContain('已暂停')
    expect(get('.gallery-group-identity').textContent).toContain('下一次')
  })

  it('keeps the owner-only resume action paused on conflict without replay', async () => {
    await editFirst({ ...settings, plans: [held] })
    all('.monitor-form input[type=checkbox]')[1].click()
    await flush()
    monitorRequest.mockRejectedValueOnce(new MonitorError(409, 'settings_changed'))
    await click('保存配置')
    expect(get('.form-error').textContent).toContain('变化')
    expect(button('测糖果').disabled).toBe(true)
    expect(monitorRequest).toHaveBeenCalledTimes(2)
  })

  const resuming = { ...held, key_id: 7, owner_id: 8 }
  const unavailable = { ...resuming, revision: resuming.revision + 1, limits_resume_required: false, key_status: 'key_unavailable' }
  async function denyResume() {
    await editFirst({ ...settings, plans: [resuming, other] })
    all('.monitor-form input[type=checkbox]')[1].click()
    await flush()
    monitorRequest.mockRejectedValueOnce(new MonitorError(403, 'monitor_key_unavailable'))
  }

  it('checks a refused resume once and uses the confirmed disabled revision for the next deliberate edit', async () => {
    await denyResume()
    monitorRequest.mockResolvedValueOnce({ ...settings, plans: [unavailable, other] })
    await click('保存配置')
    expect(monitorRequest.mock.calls).toEqual([
      ['/settings'], ['/plans/' + plan.id, 'PUT', expect.objectContaining({ enabled: true, revision: resuming.revision })], ['/settings']
    ])
    expect(get('.form-error').textContent).toContain('未恢复')
    expect(get('.form-error').textContent).toContain('主站密钥已不存在')
    expect(get('.plan-select').textContent).not.toContain('待手动启用')
    const enable = all('.monitor-form input[type=checkbox]')[1]
    expect(enable.checked).toBe(false)
    expect(enable.disabled).toBe(true)
    expect(button('测糖果').disabled).toBe(true)
    expect(button('保存配置').disabled).toBe(true)
    await input('select[aria-label="模型"]', newModel)
    confirmSave({ ...unavailable, model: newModel, revision: unavailable.revision + 1 })
    await click('保存配置')
    expect(monitorRequest.mock.calls[3][2]).toMatchObject({ revision: unavailable.revision, enabled: false, model_only: true })
  })

  it.each([
    ['unchanged', resuming], ['stale', { ...unavailable, revision: resuming.revision }],
    ['different key', { ...unavailable, key_id: 9 }], ['still held', { ...unavailable, limits_resume_required: true }],
    ['failed read', null],
  ])('does not infer deletion from a refused resume with %s settings', async (_, row) => {
    await denyResume()
    if (row) monitorRequest.mockResolvedValueOnce({ ...settings, plans: [row] })
    else monitorRequest.mockRejectedValueOnce(new MonitorError(503, 'operation_failed'))
    await click('保存配置')
    expect(get('.form-error').textContent).toContain('未恢复')
    expect(get('.settings-body').textContent).not.toContain('已不存在')
    expect(all('.monitor-form input[type=checkbox]')[1].checked).toBe(false)
    expect(monitorRequest.mock.calls.map(([, method]) => method || 'GET')).toEqual(['GET', 'PUT', 'GET'])
  })

  it('preserves a model edit when an ordinary key rejection is unrelated to resume', async () => {
    await editFirst({ ...settings, plans: [resuming] })
    await input('select[aria-label="模型"]', newModel)
    monitorRequest.mockRejectedValueOnce(new MonitorError(403, 'monitor_key_unavailable'))
    await click('保存配置')
    expect(get('select[aria-label="模型"]').value).toBe(newModel)
    expect(get('.form-error').textContent).toContain('检测密钥不可用')
    expect(monitorRequest).toHaveBeenCalledTimes(2)
  })

  it('does not recheck a refused resume when ownership is denied', async () => {
    await editFirst({ ...settings, plans: [resuming] })
    all('.monitor-form input[type=checkbox]')[1].click()
    await flush()
    monitorRequest.mockRejectedValueOnce(new MonitorError(403, 'plan_owner_required'))
    await click('保存配置')
    expect(get('.form-error').textContent).toContain('创建该计划')
    expect(monitorRequest).toHaveBeenCalledTimes(2)
  })

  it('clears management data on permission loss during the refused resume readback', async () => {
    await denyResume()
    monitorRequest.mockRejectedValueOnce(new MonitorError(403, 'admin_required'))
    monitorRead.mockResolvedValueOnce({ ...snapshot(false), plans: [other], runs: [] })
    await click('保存配置')
    expect(all('.monitor-form, .plan-row, .section-actions button')).toHaveLength(0)
    expect(get('.inline-notice').textContent).toContain('管理员权限')
    expect(document.body.textContent).not.toContain('已不存在')
    expect(monitorRequest.mock.calls.map(([, method]) => method || 'GET')).toEqual(['GET', 'PUT', 'GET'])
  })

  it.each(['reopen', 'lock'])('ignores a refused resume readback after %s', async mode => {
    await denyResume()
    const pending = Promise.withResolvers()
    monitorRequest.mockReturnValueOnce(pending.promise)
    await click('保存配置')
    expect(monitorRequest.mock.calls[2]).toEqual(['/settings'])
    if (mode === 'reopen') {
      get('[aria-label="关闭检测设置"]').click()
      await flush()
      monitorRequest.mockResolvedValueOnce(settings)
      await openManager('检测设置')
      await input('input[aria-label="展示名称"]', '新草稿')
    } else window.dispatchEvent(new Event('sources:locked'))
    pending.resolve({ ...settings, plans: [unavailable] })
    await flush()
    expect(document.body.textContent).not.toMatch(/已不存在|未恢复/)
    if (mode === 'reopen') expect(get('input[aria-label="展示名称"]').value).toBe('新草稿')
    else expect(all('.monitor-form, .plan-row')).toHaveLength(0)
    expect(monitorRequest.mock.calls.filter(([, method]) => method)).toHaveLength(1)
  })

  it('keeps metadata-only actions separate from an explicit resume while held', async () => {
    const drift = { ...held, quota: 1 }
    await editFirst({ ...settings, plans: [drift] })
    const enable = all('.monitor-form input[type=checkbox]')[1]
    await input('select[aria-label="模型"]', newModel)
    expect(enable.disabled).toBe(true)
    const retargeted = { ...drift, model: newModel, revision: drift.revision + 1 }
    confirmSave(retargeted)
    await click('保存配置')
    expect(monitorRequest.mock.calls[1][2]).toMatchObject({ model_only: true, enabled: false, quota: 1, daily_limit: 2 })
    await input('select[aria-label="本组可见范围"]', 'admin')
    expect(enable.disabled).toBe(true)
    confirmSave({ ...retargeted, visibility: 'admin', revision: retargeted.revision + 1 })
    await click('保存配置')
    expect(monitorRequest.mock.calls[3][2]).toMatchObject({ visibility: 'admin', enabled: false, quota: 1, daily_limit: 2 })
    expect(button('测糖果').disabled).toBe(true)
  })

  it('will not submit incomplete settings as a limit synchronization', async () => {
    await editFirst(pendingSettings)
    monitorRequest.mockResolvedValueOnce({ ...settings, plans: [{ ...flagged, enabled: undefined }] })
    await click(syncLabel)
    expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/settings']])
    expect(get('.form-error').textContent).toContain('待核对')
    expect(button('测糖果').disabled).toBe(true)
  })

  it('reports a deleted key only to administrators and allows lookup alone without recreating it', async () => {
    sessionStorage.setItem('sources:intelligence-manual:' + plan.id + ':candy', 'existing-manual-intent')
    await editFirst(pendingSettings)
    monitorRequest.mockResolvedValueOnce(pendingSettings)
    confirmSave(missing)
    await click(syncLabel)
    expect(get('.settings-body').textContent).toContain('主站密钥已不存在，计划已停用，保留原限额记录')
    expect(document.body.textContent).not.toContain('已读取最新限额')
    expect(button('测鹈鹕').disabled).toBe(true)
    expect(button('保存配置').disabled).toBe(true)
    monitorRequest.mockResolvedValueOnce(candy)
    await click('找回糖果请求')
    expect(button('测糖果').disabled).toBe(true)
    expect(monitorRequest.mock.calls.filter(([, method]) => method).map(([path]) => path))
      .toEqual(['/plans/' + plan.id, '/plans/' + plan.id + '/run/lookup'])
    monitorRead.mockResolvedValueOnce(snapshot(false))
    document.dispatchEvent(new Event('visibilitychange'))
    await flush()
    expect(document.body.textContent).not.toMatch(/主站密钥|限额|已停用/)
  })

  it.each([
    ['missing quota', { ...held, quota: undefined }, held],
    ['missing status', { ...held, key_status: undefined }, held],
    ['missing daily amount', held, { ...held, daily_limit: null }],
    ['conflicting status', held, missing],
    ['lost original limit', { ...missing, quota: 8 }, { ...missing, quota: 8 }],
    ['still pending', { ...held, limits_need_review: true }, held],
    ['unexpectedly enabled', { ...held, enabled: true }, { ...held, enabled: true }],
    ['incomplete hold', { ...held, limits_resume_required: undefined }, { ...held, limits_resume_required: undefined }],
  ])('does not acknowledge an invalid limit reconciliation with %s', async (_, receipt, readback) => {
    await editFirst(pendingSettings)
    monitorRequest.mockResolvedValueOnce(pendingSettings).mockResolvedValueOnce(receipt)
      .mockResolvedValueOnce({ ...settings, plans: [readback] })
    await click(syncLabel)
    expect(get('.form-error').textContent).toContain('待核对')
    expect(get('.settings-body').textContent).not.toMatch(/已读取最新限额|主站密钥已不存在/)
    expect(button('测糖果').disabled).toBe(true)
    expect(monitorRequest.mock.calls.filter(([, method]) => method)).toHaveLength(1)
  })

  it('never replays a pending limit write when the read is inconclusive', async () => {
    await editFirst(pendingSettings)
    monitorRequest.mockResolvedValueOnce(pendingSettings).mockRejectedValueOnce(new MonitorError(409, 'key_limits_need_review'))
    await click(syncLabel)
    expect(get('.form-error').textContent).toContain('待核对')
    expect(button('测糖果').disabled).toBe(true)
    expect(button(syncLabel).disabled).toBe(false)
    expect(monitorRequest).toHaveBeenCalledTimes(3)
  })

  it('discards a late reconciliation receipt from a closed drawer', async () => {
    await editFirst(pendingSettings)
    const pending = Promise.withResolvers()
    monitorRequest.mockResolvedValueOnce(pendingSettings).mockReturnValueOnce(pending.promise)
    await click(syncLabel)
    get('[aria-label="关闭检测设置"]').click()
    await flush()
    monitorRequest.mockResolvedValueOnce(pendingSettings)
    await openManager('检测设置')
    pending.resolve(missing)
    await flush()
    expect(get('.settings-body').textContent).not.toMatch(/已读取最新限额|主站密钥已不存在/)
    expect(button('测糖果').disabled).toBe(true)
    expect(monitorRequest).toHaveBeenCalledTimes(4)
  })

  it('blocks edits while the plan needs review and skips writing if someone already synchronized it', async () => {
    await editFirst({ ...settings, plans: [{ ...plan, limits_need_review: true }, other] })
    expect(get('.plan-row').textContent).toContain('限额待核对')
    expect(button('保存配置').disabled).toBe(true)
    expect(button('测糖果').disabled).toBe(true)
    monitorRequest.mockResolvedValueOnce({ ...settings, plans: [switched, other] })
    await click('已核对主站，同步限额')
    expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/settings']])
    expect(get('select[aria-label="模型"]').value).toBe(newModel)
  })

  it('aborts reconciliation when the latest settings enter the guard', async () => {
    const flagged = { ...settings, plans: [{ ...plan, limits_need_review: true }, other] }
    await editFirst(flagged)
    monitorRequest.mockResolvedValueOnce({ ...flagged, model_guard: true })
    await click('已核对主站，同步限额')
    expect(button('已核对主站，同步限额').disabled).toBe(true)
    expect(get('.form-error').textContent).toContain('只读')
    expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/settings']])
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
