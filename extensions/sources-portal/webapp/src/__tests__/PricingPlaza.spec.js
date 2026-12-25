import { expect, it, vi } from 'vitest'
import { h } from 'vue'
import PricingPlaza from '../PricingPlaza.vue'
import { all, flush, get, render } from './portalDom'

it('renders the shared empty state without revealing static prices while loading or after filtering', async () => {
  const catalog = Promise.withResolvers()
  vi.stubGlobal('fetch', path => path === '/api/v1/model-plaza'
    ? catalog.promise
    : Promise.resolve(Response.json({ data: { key_recommended_group_ids: [1] } })))
  const fallback = vi.fn(() => h('table', 'static-model'))
  await render(() => h(PricingPlaza, null, { fallback }))
  expect(get('.plaza-skeleton').getAttribute('role')).toBe('status')
  expect(fallback).not.toHaveBeenCalled()

  catalog.resolve(Response.json({ code: 0, data: { groups: [] } }))
  await flush()
  const statuses = all('.model-plaza [role="status"]').map(node => node.textContent)
  expect(statuses).toContain('暂无可展示的分组')
  expect(fallback).not.toHaveBeenCalled()
})

it('shows the anonymous tool guide once and keeps the tool ID hint in the column header', async () => {
  const group = {
    id: 1, name: 'Tools', platform: 'deepseek', subscription_type: 'standard',
    rate_multiplier: 2, models: [], tool_pricing: [
      { tool: 'search', price: 12, base_price: 6, rate_multiplier: 2, unit: 'per_1k_requests', currency: 'CNY' },
      { tool: 'fetch', price: 4, unit: 'per_1k_requests', currency: 'CNY' }
    ]
  }
  const fetcher = vi.fn(path => Promise.resolve(Response.json({ data: path === '/api/v1/model-plaza'
    ? { groups: [group] } : { key_recommended_group_ids: [1] } })))
  vi.stubGlobal('fetch', fetcher)
  await render(() => h(PricingPlaza))
  await flush()
  expect(fetcher).toHaveBeenCalledWith('/api/v1/model-plaza', expect.objectContaining({ credentials: 'omit' }))
  const tools = get('.model-plaza h3').closest('section')
  expect(all('header dt', tools).map(el => el.textContent)).toEqual(['调用方式', '计费说明'])
  expect(all('header dd', tools).map(el => el.textContent)).toEqual([
    '使用对应分组的 API Key 请求下方接口。',
    '表中价格已包含适用倍率，按实际用量计费。直接调用仅收取工具费用，在模型对话中使用时另计模型费用。'
  ])
  expect(tools.textContent).toContain('¥12.00')
  expect(tools.textContent).not.toMatch(/旧固定价|历史|兼容/)
  const trigger = get('thead summary[aria-label="工具 ID 说明"]', tools)
  trigger.click()
  await flush()
  expect(trigger.parentElement.open).toBe(true)
  expect(get('thead details p', tools).textContent).toBe('工具 ID 用于标识工具，请勿把它填入模型名字段。')
  trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
  expect(trigger.parentElement.open).toBe(false)
})
