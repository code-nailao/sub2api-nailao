import { inject, onScopeDispose, shallowReactive, watch, type WatchSource } from 'vue'
import type { UserDashboardStats } from '@/api/usage'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { consolePageKey } from '../consoleShell'
import { activityRange, type ActivityPoint } from './activity'

interface Snapshot<T> {
  key: string
  until: number
  data: T
}

// App.vue creates a new authenticated layout on sign-in or identity change.
// Keep only the last successful value per section and layout, never credentials.
export const overviewSnapshots = new WeakMap<object, Snapshot<UserDashboardStats>>()
export const activitySnapshots = new WeakMap<object, Snapshot<{ end: string; points: ActivityPoint[] }>>()
const maxAgeMs = 5 * 60_000

function useSnapshotKey() {
  const auth = useAuthStore()
  const app = useAppStore()
  return () => {
    const id = auth.user?.id
    if (!id) return undefined
    const range = activityRange(new Date(), app.cachedPublicSettings?.server_timezone)
    return JSON.stringify([
      id, auth.user?.role, auth.isSimpleMode,
      range.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
      range.start_date, range.end_date,
    ])
  }
}

export function useDashboardSection<T>(
  read: (signal: AbortSignal) => Promise<T>,
  filters: WatchSource[] = [],
  snapshots?: WeakMap<object, Snapshot<T>>,
) {
  const layout = snapshots && inject(consolePageKey, null)
  const key = layout ? useSnapshotKey() : () => undefined
  let visibleKey = key()
  let request: AbortController | undefined
  const section = shallowReactive({ data: restore(), loading: false, failed: false, load, clear })

  function restore(): T | undefined {
    if (!layout || !snapshots) return
    const entry = snapshots.get(layout)
    if (entry && entry.key === visibleKey && entry.until > Date.now()) return entry.data
    snapshots.delete(layout)
  }

  function clear() {
    request?.abort()
    section.data = undefined
    section.loading = false
    section.failed = false
  }

  async function load() {
    request?.abort()
    const current = new AbortController()
    request = current
    const { signal } = current
    const startedKey = key()
    if (startedKey !== visibleKey) {
      visibleKey = startedKey
      section.data = restore()
    }
    section.loading = true
    section.failed = false
    try {
      const data = await read(signal)
      if (signal.aborted) return
      if (startedKey !== key()) {
        clear()
        if (key()) void load()
        return
      }
      if (layout && snapshots && startedKey) {
        snapshots.set(layout, { key: startedKey, until: Date.now() + maxAgeMs, data })
      }
      section.data = data
    } catch (error) {
      if (signal.aborted) return
      const status = (error as { status?: number } | null)?.status
      if (layout && snapshots && (status === 401 || status === 403 || key() !== startedKey)) {
        section.data = undefined
        snapshots.delete(layout)
      }
      section.failed = true
      section.loading = false
      // Cancel the other half of a failed profile + overview read.
      current.abort()
    } finally {
      if (!signal.aborted) section.loading = false
    }
  }

  if (layout) {
    watch(key, next => {
      clear()
      if (request && next) void load()
    }, { flush: 'sync' })
  }
  if (filters.length) {
    watch(filters, () => {
      section.data = undefined
      void load()
    })
  }
  onScopeDispose(() => request?.abort())
  return section
}
