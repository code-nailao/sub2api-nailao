import { inject, shallowRef, watch, type InjectionKey, type Ref } from 'vue'
import { useDocumentVisibility } from '@vueuse/core'
import { dashboardAPI } from '@/api/admin/dashboard'
import type { DashboardStats } from '@/types'

type Summary = Pick<DashboardStats, 'today_tokens' | 'rpm'>
export const adminOverviewKey: InjectionKey<{
  stats: Readonly<Ref<Summary | null>>
  refresh: () => void
}> = Symbol('adminOverview')

export function formatDashboardCount(value?: number): string {
  if (value == null || !Number.isFinite(value) || value < 0) return '—'
  if (value >= 1e12) return `${(value / 1e12).toFixed(2)}T`
  if (value >= 1e9) return `${(value / 1e9).toFixed(2)}B`
  if (value >= 1e6) return `${(value / 1e6).toFixed(2)}M`
  if (value >= 1e3) return `${(value / 1e3).toFixed(2)}K`
  return value.toLocaleString()
}

const refreshMs = 60_000
// Reuse only these two counters across layout remounts for the same admin.
interface CacheEntry {
  userId: number
  until: number
  data?: Summary
  pending?: Promise<void>
}
let last: CacheEntry | undefined

function remember(stats: Summary): Summary {
  return { today_tokens: stats.today_tokens, rpm: stats.rpm }
}

function summaryFor(userId: number) {
  if (last?.userId === userId && (last.pending || last.until > Date.now())) return last
  const entry: CacheEntry = { userId, until: 0 }
  last = entry
  entry.pending = dashboardAPI.getStats()
    .then(stats => { entry.data = remember(stats) })
    .catch(() => { /* A failed read stays unknown, distinct from a real zero. */ })
    .finally(() => {
      entry.until = Date.now() + refreshMs
      entry.pending = undefined
    })
  return entry
}

export function useAdminMetrics(userId: () => number) {
  const overview = inject(adminOverviewKey, null)
  const visible = useDocumentVisibility()
  const summary = shallowRef<Summary>()
  if (overview) {
    // A manual dashboard refresh updates the card and seeds subsequent pages.
    watch(overview.stats, stats => {
      if (stats) last = { userId: userId(), until: Date.now() + refreshMs, data: remember(stats) }
    }, { immediate: true })
  }
  watch([userId, visible], ([id, state], previous, onCleanup) => {
    if (id !== previous?.[0]) summary.value = undefined
    if (!id || state !== 'visible') return
    let active = true
    let timer: number | undefined
    onCleanup(() => { active = false; window.clearTimeout(timer) })
    const update = async () => {
      if (overview) {
        // The dashboard owns the initial request. Never retry a failed request in a tight loop.
        const remaining = last?.userId === id ? last.until - Date.now() : 0
        if (remaining <= 0 && overview.stats.value) overview.refresh()
        timer = window.setTimeout(update, remaining > 0 ? remaining : refreshMs)
        return
      }
      const entry = summaryFor(id)
      if (entry.pending) await entry.pending
      if (!active) return
      summary.value = entry.data
      timer = window.setTimeout(update, Math.max(1000, entry.until - Date.now()))
    }
    void update()
  }, { immediate: true })
  return overview?.stats ?? summary
}
