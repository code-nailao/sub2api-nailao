import { expect, it, vi } from 'vitest'
import { h } from 'vue'
import { all, click, flush, get, input, render } from './portalDom'

it('uses model-aware reads in the embedded session and drops a late write on an identity change', async () => {
  const parent = { postMessage: vi.fn() }
  let identity = 'synthetic-first'
  vi.stubGlobal('parent', parent)
  vi.stubGlobal('localStorage', { getItem: key => key === 'auth_token' ? identity : null, setItem() {} })
  history.replaceState(null, '', '/intelligence-tests?ui_mode=embedded')
  const model = 'gpt-6-astra', next = 'gpt-6.3-astra'
  const plan = {
    id: 'a'.repeat(32), group_id: 1, revision: 2, model, name: '合成分组', reasoning_effort: 'medium',
    enabled: false, visibility: 'admin', daily_limit: 1, quota: 0, candy_interval_seconds: 60, pelican_interval_seconds: 120
  }
  const pending = Promise.withResolvers(), requests = []
  const base = '/api/intelligence-tests'
  const prior = 'prior-synthetic-id'
  sessionStorage.setItem('sources:intelligence-manual:' + plan.id + ':creative', prior)
  vi.stubGlobal('fetch', vi.fn(async (input, options = {}) => {
    const url = new URL(input, location.origin)
    const path = url.pathname
    const ok = body => ({ ok: true, status: 200, json: async () => body })
    if (path === '/public/runtime') return ok({ main_origin: location.origin })
    requests.push([options.method, path.slice(base.length) + url.search, options.body && JSON.parse(options.body)])
    if (path === base + '/snapshot') return ok({ plans: [plan], runs: [], can_manage: true, viewer_access: 'admin' })
    if (path === base + '/settings') return ok({
      revision: 1, plans: [plan], models: [next, model], default_model: next, viewer_access: 'admin', groups: []
    })
    if (path === base + '/plans/' + plan.id) return ok(pending.promise)
    if (path === base + '/plans/' + plan.id + '/run/lookup') return ok({ model: next })
    throw Error('Unexpected request')
  }))
  const { default: Intelligence } = await import('../Intelligence.vue')
  await render(() => h(Intelligence))
  await vi.dynamicImportSettled()
  await flush()
  expect(all('.app-header')).toHaveLength(0)
  expect(get('.intelligence-app').classList.contains('is-embedded')).toBe(true)
  expect(parent.postMessage).toHaveBeenCalledWith({ type: 'sources:intelligence-appearance-ready' }, location.origin)
  for (const dialog of all('dialog')) {
    dialog.showModal = () => { dialog.open = true }
    dialog.close = () => { dialog.open = false }
  }
  await click('检测设置')
  await vi.dynamicImportSettled()
  await flush()
  await click('找回自由发挥请求')
  expect(get('.settings-body').textContent).toContain('已找到原请求')
  get('.plan-select').click()
  await flush()
  await input('select[aria-label="模型"]', next)
  await click('保存配置')
  identity = 'synthetic-second'
  window.dispatchEvent(new StorageEvent('storage', { key: 'auth_token' }))
  pending.resolve({ ...plan, model: next, revision: plan.revision + 1 })
  await flush()
  expect(all('.candy-card, .plan-select, .monitor-form')).toHaveLength(0)
  expect(get('.access-state').textContent).toContain('登录状态已变化')
  expect(requests).toEqual([
    ['GET', '/snapshot?model_aware=1', undefined],
    ['GET', '/settings?model_aware=1', undefined],
    ['POST', '/plans/' + plan.id + '/run/lookup', { request_id: prior, benchmark: 'creative' }],
    ['GET', '/snapshot?model_aware=1', undefined],
    ['PUT', '/plans/' + plan.id, expect.objectContaining({
      model: next, previous_model: model, revision: plan.revision, model_only: true
    })]
  ])
})
