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
