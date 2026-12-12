import { describe, expect, it } from 'vitest'
import type { CustomMenuItem } from '@/types'
import { adminSections, userSections } from './navigation'

const origin = 'https://main.example'
function custom(id: string, url: string, label = id): CustomMenuItem {
  return { id, label, url, sort_order: 0, visibility: 'user', icon_svg: '' }
}
const examples = [
  custom('tools', origin + '/studio'), custom('art', origin + '/canvas'),
  custom('test', origin + '/intelligence-tests'), custom('gifts', 'https://example.org/me/main-entry'),
  custom('vouchers', 'https://example.org', '兑换码购买'), custom('external', 'https://example.org/studio'),
  custom('new', 'https://example.org/docs'),
]
function sectionsFor(paths: string[]) {
  return Object.fromEntries(userSections(paths.map(path => ({ path })), examples, origin)
    .map(section => [section.name, section.items.map(item => item.path)]))
}

describe('user console navigation', () => {
  it('only groups available entries and keeps unknown custom links in their original order', () => {
    const items = ['/dashboard', '/keys', '/usage', '/model-plaza?embedded=1', '/monitor', '/orders', '/profile', '/settings/mcp']
    expect(sectionsFor([...items, ...examples.map(item => '/custom/' + item.id)])).toEqual({
      workspace: ['/dashboard', '/keys', '/usage', '/settings/mcp', '/model-plaza?embedded=1', '/monitor', '/custom/test'],
      tools: ['/custom/tools', '/custom/art'],
      billing: ['/custom/vouchers', '/orders'], personal: ['/custom/gifts', '/profile'],
      more: ['/custom/external', '/custom/new'],
    })
  })

  it('does not restore hidden routes, widgets or empty headings', () => {
    expect(sectionsFor(['/keys', '/profile'])).toEqual({ workspace: ['/keys'], personal: ['/profile'] })
    expect(sectionsFor([])).toEqual({})
  })
})

describe('customer billing order', () => {
  const items = ['/orders', '/purchase', '/redeem', '/custom/vouchers'].map(path => ({ path }))
  const billing = (saved?: string[]) => userSections(items, examples, origin, saved)[0].items.map(item => item.path)
  it('uses the requested default, and accepts all four reordered slots including custom purchases', () => {
    expect(billing()).toEqual(['/purchase', '/custom/vouchers', '/redeem', '/orders'])
    expect(billing(['orders', 'redeem', 'vouchers', 'purchase'])).toEqual(['/orders', '/redeem', '/custom/vouchers', '/purchase'])
  })
  it('drops unknown and repeated slots without duplicating or enabling unavailable menu links', () => {
    const visible = userSections([{ path: '/redeem' }], [], origin, ['purchase', 'hidden', 'redeem', 'redeem'])
    expect(visible).toEqual([{ name: 'billing', items: [{ path: '/redeem' }] }])
    expect(billing(['orders', 'unknown', 'orders'])).toEqual(['/orders', '/purchase', '/custom/vouchers', '/redeem'])
  })
})

describe('administrator sections', () => {
  it('places ops after the dashboard and keeps unmatched routes in adminMore', () => {
    const paths = [
      '/custom/help', '/admin/image-tasks', '/admin/accounts', '/admin/security-audit',
      '/admin/ops', '/admin/new', '/admin/dashboard', '/admin/usage',
    ]
    const sections = adminSections(paths.map(path => ({ path })))
    expect(sections.map(({ name, items }) => [name, items.map(item => item.path)])).toEqual([
      ['adminCore', ['/admin/dashboard', '/admin/ops', '/admin/accounts', '/admin/usage']],
      ['adminResources', ['/admin/image-tasks']],
      ['adminSystem', ['/admin/security-audit']],
      ['adminMore', ['/custom/help', '/admin/new']],
    ])
    expect(adminSections([])).toEqual([])
  })
})
