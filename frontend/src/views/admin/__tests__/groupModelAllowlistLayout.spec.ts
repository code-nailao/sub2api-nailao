import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const readGroupComponent = (name: string) =>
  readFileSync(resolve('src/features/sources/groups', name + '.vue'), 'utf8')

describe('groups model allowlist layout', () => {
  it('keeps the toolbar outside of the scrolling list content', () => {
    const allowlist = readGroupComponent('GroupModelAllowlist')
    expect(allowlist).toContain('overflow-hidden rounded-lg border')
    expect(allowlist).toContain('max-h-64 space-y-2 overflow-y-auto p-2')
    expect(allowlist).not.toContain('sticky top-0')
    expect(allowlist.indexOf('modelAllowlist.selectAll')).toBeLessThan(allowlist.indexOf('overflow-y-auto'))
  })

  it('uses a wide dialog and keeps model pricing controls responsive', () => {
    const dialog = readGroupComponent('GroupFormDialog')
    expect(dialog).toContain('width="wide"')
    expect(dialog).toContain('<GroupModelAllowlist')
    expect(dialog).toContain('<GroupModelPricingFields')
    expect(readGroupComponent('GroupModelPricingFields')).toContain('btn btn-secondary shrink-0 whitespace-nowrap')
  })
})
