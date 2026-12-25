import { describe, expect, it } from 'vitest'
import { routes } from '@/router/records'

describe('account operations navigation', () => {
  it('keeps every tab, notice section and the original balance view admin-only', () => {
    const paths = [
      'upstream-monitor', 'account-ops', 'account-ops/channels', 'account-ops/rules',
      'account-ops/records', 'ops-automation', 'credential-guard'
    ]
    expect(routes.filter(route => route.meta?.accountOperations).map(route => route.path))
      .toEqual(paths.map(path => '/admin/' + path))
    for (const path of [...paths, 'upstream-balances']) {
      const route = routes.find(record => record.path === '/admin/' + path)
      expect(route?.meta).toMatchObject({ requiresAuth: true, requiresAdmin: true })
      expect(route?.component).toBeTypeOf('function')
      if (path.includes('/')) expect(route?.props).toEqual({ section: path.split('/')[1] })
    }
    expect(routes.find(route => route.path === '/custom/sources-upstream-balance')?.redirect)
      .toBe('/admin/upstream-balances')
  })
})
