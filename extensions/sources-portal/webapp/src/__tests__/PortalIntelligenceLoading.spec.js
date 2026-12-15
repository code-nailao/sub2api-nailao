import { expect, it, vi } from 'vitest'
import { h } from 'vue'
import { all, click, flush, get, render } from './portalDom'
import { monitorRead, monitorRequest } from '../intelligence-api'

// Isolate the cold module cache from the interaction suite. Observe the real
// dependency factories so an eager import fails even if the UI stays hidden.
const loaded = vi.hoisted(() => new Set())
vi.mock('vue-draggable-plus', async importOriginal => {
  loaded.add('drag')
  return importOriginal()
})
vi.mock('../IntelligencePlanForm.vue', async importOriginal => {
  loaded.add('form')
  return importOriginal()
})
vi.mock('../intelligence-api', async importOriginal => ({
  ...await importOriginal(),
  monitorRead: vi.fn(),
  monitorRequest: vi.fn()
}))

it('loads each management dependency only on demand, in parallel with its own read', async () => {
  const { default: Intelligence } = await import('../Intelligence.vue')
  const plans = ['A', 'B'].map(name => ({
    name, id: name, visibility: 'authenticated', model: 'test-model', enabled: true
  }))
  const snapshot = { viewer_access: 'authenticated', plans, runs: [] }
  monitorRead.mockResolvedValueOnce({ ...snapshot, can_manage: false })
    .mockResolvedValueOnce({ ...snapshot, can_manage: true })
  await render(() => h(Intelligence))
  await vi.dynamicImportSettled()
  expect(all('.candy-card')).toHaveLength(2)
  expect(all('.section-actions button, .inline-notice.is-warning')).toHaveLength(0)
  expect(loaded.size).toBe(0)

  get('[aria-label="刷新记录"]').click()
  await flush()
  await vi.dynamicImportSettled()
  expect(all('.section-actions button')).toHaveLength(2)
  expect(loaded.size).toBe(0)
  expect(monitorRequest).not.toHaveBeenCalled()

  // jsdom has no native dialog open/close implementation.
  for (const dialog of all('dialog')) {
    dialog.showModal = () => { dialog.open = true }
    dialog.close = () => {
      dialog.open = false
      dialog.dispatchEvent(new Event('close'))
    }
  }

  const settings = Promise.withResolvers()
  monitorRequest.mockReturnValueOnce(settings.promise)
  await click('检测设置')
  await vi.dynamicImportSettled()
  expect(monitorRequest.mock.calls).toEqual([['/settings']])
  expect(get('.settings-drawer').open).toBe(true)
  expect([...loaded]).toEqual(['form'])
  settings.resolve({ revision: 1, viewer_access: 'admin', groups: [], plans })
  await flush()
  expect(get('.monitor-form h4').textContent).toBe('新建检测计划')
  get('[aria-label="关闭检测设置"]').click()
  await flush()

  const order = Promise.withResolvers()
  monitorRequest.mockReturnValueOnce(order.promise)
  await click('调整顺序')
  await vi.dynamicImportSettled()
  expect(monitorRequest.mock.calls).toEqual([['/settings'], ['/order']])
  expect(get('.order-dialog').open).toBe(true)
  expect([...loaded]).toEqual(['form', 'drag'])
  order.resolve({ revision: 1, plans })
  await flush()
  expect(all('.order-handle')).toHaveLength(2)
})
