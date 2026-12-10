import { beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import type { UpdateAccountRequest } from '@/types'

const { put } = vi.hoisted(() => ({ put: vi.fn() }))

vi.mock('@/api/client', () => ({ apiClient: { put } }))

import { update } from '@/api/admin/accounts'
import { drainAccountUpdates } from '@/features/sources/accounts/accountUpdateQueue'

function gate() {
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  return { pending, release }
}

describe('admin account update API', () => {
  beforeEach(() => {
    put.mockReset()
  })

  it('preserves both concurrent edits when the server reads and rewrites an account row', async () => {
    let stored = { id: 7, priority: 3, load_factor: 4 }
    const firstWrite = gate()
    const firstStarted = gate()
    put.mockImplementation(async (_path, patch: Pick<UpdateAccountRequest, 'priority' | 'load_factor'>) => {
      const snapshot = { ...stored, ...patch }
      if (patch.load_factor !== undefined) {
        firstStarted.release()
        await firstWrite.pending
      }
      stored = snapshot
      return { data: stored }
    })

    const loadFactor = update(7, { load_factor: 5 })
    const priority = update(7, { priority: 2 })
    await firstStarted.pending
    const beforeFirstWrite = put.mock.calls.length
    firstWrite.release()
    const responses = await Promise.all([loadFactor, priority])

    expect(stored).toEqual({ id: 7, priority: 2, load_factor: 5 })
    expect(beforeFirstWrite).toBe(1)
    expect(put.mock.calls).toEqual([
      ['/admin/accounts/7', { load_factor: 5 }],
      ['/admin/accounts/7', { priority: 2 }]
    ])
    expect(responses).toEqual([
      { id: 7, priority: 3, load_factor: 5 },
      { id: 7, priority: 2, load_factor: 5 }
    ])
  })

  it('reports a failure to its caller, then runs the next update and accepts new work after draining', async () => {
    const firstWrite = gate()
    const failure = new Error('Save failed')
    const saved = { id: 7, priority: 2, load_factor: 4 }
    const savedLater = { id: 7, priority: 2, load_factor: 6 }
    put.mockImplementationOnce(async () => {
      await firstWrite.pending
      throw failure
    })
    put.mockResolvedValueOnce({ data: saved }).mockResolvedValueOnce({ data: savedLater })

    const rejected = expect(update(7, { load_factor: 5 })).rejects.toBe(failure)
    const queued = update(7, { priority: 2 })
    firstWrite.release()
    await rejected
    await expect(queued).resolves.toBe(saved)
    await expect(update(7, { load_factor: 6 })).resolves.toBe(savedLater)

    expect(put.mock.calls).toEqual([
      ['/admin/accounts/7', { load_factor: 5 }],
      ['/admin/accounts/7', { priority: 2 }],
      ['/admin/accounts/7', { load_factor: 6 }]
    ])
  })

  it('sends the original JSON payload even if the queued form data is edited later', async () => {
    const firstWrite = gate()
    put.mockImplementationOnce(async () => {
      await firstWrite.pending
      return { data: { id: 7, priority: 2 } }
    })
    put.mockResolvedValueOnce({ data: { id: 7 } })
    const form = reactive({
      load_factor: null,
      notes: undefined,
      credentials: { model_mapping: { alias: 'original' } },
      extra: { labels: ['original'] }
    })

    const first = update(7, { priority: 2 })
    const queued = update(7, form)
    form.credentials.model_mapping.alias = 'edited'
    form.extra.labels.push('edited')
    firstWrite.release()
    await Promise.all([first, queued])

    expect(put).toHaveBeenNthCalledWith(2, '/admin/accounts/7', {
      load_factor: null,
      credentials: { model_mapping: { alias: 'original' } },
      extra: { labels: ['original'] }
    })
  })

  it('allows another account to finish while one account has a pending update', async () => {
    const firstWrite = gate()
    put.mockImplementation(async (path: string) => {
      if (path === '/admin/accounts/7') {
        await firstWrite.pending
        return { data: { id: 7, load_factor: 5 } }
      }
      return { data: { id: 8, priority: 2 } }
    })

    const first = update(7, { load_factor: 5 })
    const other = update(8, { priority: 2 })

    try {
      await vi.waitFor(() => expect(put).toHaveBeenCalledWith('/admin/accounts/8', { priority: 2 }))
      await expect(other).resolves.toEqual({ id: 8, priority: 2 })
    } finally {
      firstWrite.release()
      await Promise.allSettled([first, other])
    }
  })

  it('drains after failure and includes later updates to the same account', async () => {
    const firstWrite = gate()
    const secondWrite = gate()
    const secondStarted = gate()
    const failure = new Error('Save failed')
    put.mockImplementationOnce(async () => {
      await firstWrite.pending
      throw failure
    })
    put.mockImplementationOnce(async () => {
      secondStarted.release()
      await secondWrite.pending
      return { data: { id: 7, priority: 2 } }
    })

    const rejected = expect(update(7, { load_factor: 5 })).rejects.toBe(failure)
    let drained = false
    const draining = drainAccountUpdates(7).then(() => { drained = true })
    const later = update(7, { priority: 2 })
    firstWrite.release()

    try {
      await rejected
      await secondStarted.pending
      expect(drained).toBe(false)
      await expect(drainAccountUpdates(8)).resolves.toBeUndefined()
    } finally {
      secondWrite.release()
      await Promise.allSettled([later, draining])
    }
    await expect(later).resolves.toEqual({ id: 7, priority: 2 })
    await expect(draining).resolves.toBeUndefined()
    await expect(drainAccountUpdates(7)).resolves.toBeUndefined()
  })
})
