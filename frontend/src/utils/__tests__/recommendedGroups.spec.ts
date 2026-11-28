import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  KEY_GROUP_SCOPE_STORAGE_KEY,
  groupsInScope,
  keepSelectionInScope,
  parseGroupScope,
  pickRecommendedGroups,
  readStoredGroupScope,
  resolveGroupScope,
  sortGroupsByAdminOrder,
  storeGroupScope
} from '../recommendedGroups'

const available = [
  { id: 3, name: 'Group C' },
  { id: 1, name: 'Group A' },
  { id: 2, name: 'Group B' }
]

describe('recommended group scope helpers', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    localStorage.clear()
  })

  it('intersects recommended IDs with available groups and keeps the available order', () => {
    expect(pickRecommendedGroups(available, [2, 3, 99]).map((group) => group.id)).toEqual([3, 2])
  })

  it('ignores IDs the user cannot use', () => {
    expect(pickRecommendedGroups(available, [98, 99])).toEqual([])
  })

  it('returns nothing when the setting is empty or missing', () => {
    expect(pickRecommendedGroups(available, [])).toEqual([])
    expect(pickRecommendedGroups(available, undefined)).toEqual([])
    expect(pickRecommendedGroups(available, null)).toEqual([])
  })

  it('only keeps the recommended scope when a recommended group is usable', () => {
    expect(resolveGroupScope('recommended', 2)).toBe('recommended')
    expect(resolveGroupScope('all', 2)).toBe('all')
    expect(resolveGroupScope('recommended', 0)).toBe('all')
  })

  it('narrows groups in the recommended scope and restores them in the all scope', () => {
    expect(groupsInScope(available, [1], 'recommended').map((group) => group.id)).toEqual([1])
    expect(groupsInScope(available, [1], 'all')).toHaveLength(3)
  })

  it('shows every group when nothing is configured or the intersection is empty', () => {
    expect(groupsInScope(available, [], 'recommended')).toHaveLength(3)
    expect(groupsInScope(available, [99], 'recommended')).toHaveLength(3)
  })

  it('clears a selection that falls outside the scope', () => {
    const scoped = pickRecommendedGroups(available, [1, 2])
    expect(keepSelectionInScope(1, scoped)).toBe(1)
    expect(keepSelectionInScope(3, scoped)).toBeNull()
    expect(keepSelectionInScope(null, scoped)).toBeNull()
  })

  it('parses stored values, treating anything unknown as the recommended default', () => {
    expect(parseGroupScope('all')).toBe('all')
    expect(parseGroupScope('recommended')).toBe('recommended')
    expect(parseGroupScope('garbage')).toBe('recommended')
    expect(parseGroupScope(null)).toBe('recommended')
  })

  it('defaults to recommended when nothing is stored and reads a stored all', () => {
    expect(readStoredGroupScope()).toBe('recommended')
    localStorage.setItem(KEY_GROUP_SCOPE_STORAGE_KEY, 'all')
    expect(readStoredGroupScope()).toBe('all')
  })

  it('writes the choice under keys.createGroupScope', () => {
    storeGroupScope('all')
    expect(KEY_GROUP_SCOPE_STORAGE_KEY).toBe('keys.createGroupScope')
    expect(localStorage.getItem('keys.createGroupScope')).toBe('all')
  })

  it('treats unreadable storage as the default scope', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(readStoredGroupScope()).toBe('recommended')
  })

  it('does not throw when the choice cannot be stored', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(() => storeGroupScope('all')).not.toThrow()
  })
})

describe('sortGroupsByAdminOrder', () => {
  it('orders by sort_order then id and does not mutate the input', () => {
    const input = [
      { id: 7, sort_order: 2 },
      { id: 3, sort_order: 0 },
      { id: 5, sort_order: 2 },
      { id: 9, sort_order: -1 },
      { id: 1 }
    ]
    const snapshot = input.map((group) => group.id)
    expect(sortGroupsByAdminOrder(input).map((group) => group.id)).toEqual([9, 1, 3, 5, 7])
    expect(input.map((group) => group.id)).toEqual(snapshot)
  })
})
