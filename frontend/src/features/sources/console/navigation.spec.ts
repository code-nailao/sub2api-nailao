import { describe, expect, it } from 'vitest'
import type { CustomMenuItem } from '@/types'
import { adminSections, isNavigationActive, userSections } from './navigation'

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
  it('places invoices after previously ranked orders until explicitly moved, without changing the saved order', () => {
    const visible = ['/orders', '/redeem', '/invoices', '/tickets'].map(path => ({ path }))
    const billing = ['/orders', '/redeem']
    const ordered = (personal: string[]) => userSections(visible, [], origin, undefined, {
      items: { billing, personal },
    }).map(section => section.items.map(item => item.path))
    expect(ordered([])).toEqual([['/orders', '/invoices', '/redeem'], ['/tickets']])
    expect(ordered(['/tickets', '/invoices'])).toEqual([billing, ['/tickets', '/invoices']])
    expect(billing).toEqual(['/orders', '/redeem'])
  })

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

  it('normalizes legacy slot whitespace before deduplication when no saved path applies', () => {
    const sections = userSections(items, examples, origin, [' orders ', 'redeem', 'orders', '  '], {
      items: { billing: ['/custom/removed', '/purchase?invalid=1', '/admin/orders'] },
    })
    expect(sections[0].items.map(item => item.path)).toEqual(['/orders', '/redeem', '/purchase', '/custom/vouchers'])
  })
})

describe('administrator sections', () => {
  it('places diagnostics under operations and keeps unmatched routes in adminMore', () => {
    const paths = [
      '/custom/help', '/admin/image-tasks', '/admin/accounts', '/admin/security-audit',
      '/admin/ops', '/admin/new', '/admin/dashboard', '/admin/usage',
    ]
    const sections = adminSections(paths.map(path => ({ path })))
    expect(sections.map(({ name, items }) => [name, items.map(item => item.path)])).toEqual([
      ['adminCore', ['/admin/dashboard', '/admin/accounts', '/admin/usage']],
      ['adminResources', ['/admin/ops', '/admin/image-tasks']],
      ['adminSystem', ['/admin/security-audit']],
      ['adminMore', ['/custom/help', '/admin/new']],
    ])
    expect(adminSections([])).toEqual([])
  })
})

describe('site sidebar ordering', () => {
  it('reserves moves into later and originally empty groups before filling missing entries, retaining query strings', () => {
    const paths = ['/dashboard', '/usage', '/keys', '/model-plaza?embedded=1', '/redeem', '/custom/new', '/profile', '/future']
    const input = paths.map(path => ({ path, label: path }))
    const sections = userSections(input, examples, origin, [], {
      sections: ['personal', 'tools', 'personal', 'adminCore', 'deleted'],
      items: {
        workspace: ['/custom/new', '/custom/deleted', '/admin/ops', '/purchase', '/custom/new'],
        tools: ['/model-plaza', '/keys'], personal: ['/usage'], more: ['/keys'], adminCore: ['/dashboard'],
      },
    })
    expect(sections.map(({ name, items }) => [name, items.map(item => item.path)])).toEqual([
      ['personal', ['/usage', '/profile']], ['tools', ['/model-plaza?embedded=1', '/keys']],
      ['workspace', ['/custom/new', '/dashboard']], ['billing', ['/redeem']], ['more', ['/future']],
    ])
    expect(sections[1].items[0]).toBe(input[3])
    expect(input.map(item => item.path)).toEqual(paths)
  })

  it('uses real custom IDs, even when several links share a destination, name or voucher slot', () => {
    const shops = [custom('one', origin, '兑换码购买'), custom('two', origin, '兑换码购买')]
    const visible = ['/redeem', '/orders', '/custom/one', '/custom/two', '/purchase'].map(path => ({ path }))
    const order = { items: { tools: ['/custom/one'], billing: ['/custom/two', '/purchase'] } }
    const result = userSections(visible, shops, origin, ['orders', 'redeem'], order)
    expect(result.map(group => group.items.map(item => item.path))).toEqual([
      ['/custom/one'], ['/custom/two', '/purchase', '/orders', '/redeem'],
    ])
    expect(userSections(visible, [custom('one', origin, 'renamed'), shops[1]], origin, ['orders', 'redeem'], order)).toEqual(result)
  })

  it('ignores malformed hints and groups duplicates by the first visible path without losing fallback order', () => {
    const visible = ['/orders', '/redeem', '/keys', '/keys?duplicate=1', '/profile'].map(path => ({ path }))
    const result = userSections(visible, [], origin, 'bad' as never, {
      sections: 'billing' as never,
      items: { workspace: null as never, personal: [null, {}, '/orders?x=1', '/missing'] as never, billing: '/keys' as never },
    })
    expect(result.map(group => group.items.map(item => item.path))).toEqual([['/keys'], ['/redeem', '/orders'], ['/profile']])
    expect(userSections([], [], origin, undefined, { sections: ['more'], items: { more: ['/keys'] } })).toEqual([])
  })

  it('keeps children within their parent, even for sibling routes and the order parent that links to itself', () => {
    const links = (...paths: string[]) => paths.map(path => ({ path }))
    const orders = { path: '/admin/orders', children: links('/admin/orders/dashboard', '/admin/orders', '/admin/orders/plans') }
    const audit = { path: '/admin/security-audit', children: links('/admin/risk-control', '/admin/prompt-audit') }
    const result = adminSections([orders, audit, ...links('/custom/help', '/admin/new')], {
      sections: ['adminMore', 'adminCore'],
      items: { adminCore: ['/admin/orders/dashboard', '/custom/help', '/admin/orders', '/admin/security-audit'] },
      children: {
        '/admin/orders': ['/admin/orders', '/admin/orders', '/admin/prompt-audit', '/admin/orders/plans'],
        '/admin/security-audit': ['/admin/orders', '/admin/prompt-audit', '/admin/hidden'],
      },
    })
    expect(result).toEqual([
      { name: 'adminMore', items: links('/admin/new') },
      { name: 'adminCore', items: [
        { path: '/custom/help' },
        { ...orders, children: links('/admin/orders', '/admin/orders/plans', '/admin/orders/dashboard') },
        { ...audit, children: links('/admin/prompt-audit', '/admin/risk-control') },
      ] },
    ])
    expect(orders.children[0].path).toBe('/admin/orders/dashboard')
    expect(audit.children[0].path).toBe('/admin/risk-control')
  })
})

describe('history and diagnostics shortcuts', () => {
  const links = (...paths: string[]) => paths.map(path => ({ path }))
  it('inserts new destinations next to their context without rewriting saved preferences', () => {
    const billing = ['/orders', '/invoices', '/redeem']
    const user = userSections(links(...billing), [], origin, [], { items: { billing: [...billing, '/billing'] } })
    expect(user[0].items).toEqual(links(...billing))
    expect(isNavigationActive('/billing', '/orders')).toBe(true)
    expect(billing).toEqual(['/orders', '/invoices', '/redeem'])
    const adminResources = ['/admin/ops', '/admin/proxies']
    const visible = links(...adminResources, '/admin/connections')
    expect(adminSections(visible, { items: { adminResources } })[0].items)
      .toEqual(links('/admin/ops', '/admin/connections', '/admin/proxies'))
    expect(adminSections(visible, { items: { adminResources, adminSystem: ['/admin/connections'] } })
      .map(section => section.items)).toEqual([links(...adminResources), links('/admin/connections')])
  })
})
