import { computed, inject, provide, shallowRef, watch, type InjectionKey, type Ref, type ShallowRef } from 'vue'
import { useDocumentVisibility } from '@vueuse/core'
import { dashboardAPI } from '@/api/admin/dashboard'
import { useAdminComplianceStore } from '@/stores/adminCompliance'
import { useAuthStore } from '@/stores/auth'
import type { DashboardStats } from '@/types'
import { consolePageKey, type ConsolePage } from './consoleShell'

type Summary = Pick<DashboardStats, 'today_tokens' | 'rpm'>
type ConsoleHost = ShallowRef<ConsolePage | undefined>

interface AdminOverview {
  userId?: number
  stats: Readonly<Ref<Summary | null>>
  refresh: () => void
}
export const adminOverviewKey: InjectionKey<AdminOverview> = Symbol('adminOverview')

export function formatDashboardCount(value?: number): string {
  if (value == null || !Number.isFinite(value) || value < 0) return '—'
  if (value >= 1e12) return `${(value / 1e12).toFixed(2)}T`
  if (value >= 1e9) return `${(value / 1e9).toFixed(2)}B`
  if (value >= 1e6) return `${(value / 1e6).toFixed(2)}M`
  if (value >= 1e3) return `${(value / 1e3).toFixed(2)}K`
  return value.toLocaleString()
}

const refreshMs = 60_000
interface CacheEntry {
  userId: number
  until: number
  data?: Summary
  pending?: Promise<void>
}
interface Cache { last?: CacheEntry }

// The page ref lives for one authenticated layout, including drawer remounts.
// Standalone layouts still share in-flight reads across page navigations.
const layouts = new WeakMap<ConsoleHost, Cache>()
const standalone: Cache = {}

function cacheFor(page: ConsoleHost | null) {
  if (!page) return standalone
  let cache = layouts.get(page)
  if (!cache) {
    cache = {}
    layouts.set(page, cache)
  }
  return cache
}

function remember(stats: Summary): Summary {
  return { today_tokens: stats.today_tokens, rpm: stats.rpm }
}

function rememberOverview(cache: Cache, userId: number, stats: Summary) {
  cache.last = { userId, until: Date.now() + refreshMs, data: remember(stats) }
}

export function provideAdminOverview(overview: AdminOverview) {
  const cache = cacheFor(inject(consolePageKey, null))
  const auth = useAuthStore()
  const userId = auth.user?.id
  provide(adminOverviewKey, { ...overview, userId })
  // A completed read renews freshness even with unchanged data or a closed drawer.
  return (stats: Summary) => {
    if (userId && auth.user?.id === userId) rememberOverview(cache, userId, stats)
  }
}

function summaryFor(cache: Cache, userId: number) {
  const last = cache.last
  if (last?.userId === userId && (last.pending || last.until > Date.now())) return last
  const entry: CacheEntry = { userId, until: 0 }
  cache.last = entry
  entry.pending = dashboardAPI.getStats()
    .then(stats => { entry.data = remember(stats) })
    .catch(error => {
      // The dialog pauses polling. Don't keep its rejection for another minute after acceptance.
      if (error?.code === 'ADMIN_COMPLIANCE_ACK_REQUIRED' && cache.last === entry) cache.last = undefined
    })
    .finally(() => {
      entry.until = Date.now() + refreshMs
      entry.pending = undefined
    })
  return entry
}

export function useAdminMetrics(userId: () => number) {
  const page = inject(consolePageKey, null)
  const direct = inject(adminOverviewKey, null)
  const initialId = userId()
  const cache = cacheFor(page)
  const compliance = useAdminComplianceStore()
  const overview = computed(() => page ? page.value?.overview : direct)
  const activeId = computed(() => {
    if (page && (!page.value || page.value.mode === 'studio-standalone')) return 0
    if (compliance.shouldShow || (!compliance.initialized && compliance.loading)) return 0
    if (overview.value && (overview.value.userId ?? initialId) !== userId()) return 0
    return userId()
  })
  const visible = useDocumentVisibility()
  const summary = shallowRef<Summary>()
  // Plain overview providers publish through their stats ref.
  watch(() => overview.value?.userId == null ? overview.value?.stats.value : null, stats => {
    if (stats && userId() === initialId) rememberOverview(cache, initialId, stats)
  }, { immediate: true })

  watch([activeId, visible, overview], ([id, state, owner], previous, onCleanup) => {
    if (id !== previous?.[0] || owner !== previous?.[2]) summary.value = undefined
    if (!id || state !== 'visible') return
    let active = true
    let timer: number | undefined
    onCleanup(() => { active = false; window.clearTimeout(timer) })
    // An already populated overview without a recorded age gets one interval.
    const firstRefresh = Date.now() + refreshMs
    const update = async () => {
      if (owner) {
        // The dashboard owns the initial request. Never retry a failed request in a tight loop.
        const last = cache.last
        const remaining = (last?.userId === id ? last.until : firstRefresh) - Date.now()
        if (remaining <= 0 && owner.stats.value) owner.refresh()
        timer = window.setTimeout(update, remaining > 0 ? remaining : refreshMs)
        return
      }
      const entry = summaryFor(cache, id)
      if (entry.pending) await entry.pending
      if (!active) return
      summary.value = entry.data
      timer = window.setTimeout(update, Math.max(1000, entry.until - Date.now()))
    }
    void update()
  }, { immediate: true })
  return computed(() => {
    if (!activeId.value) return
    return overview.value ? overview.value.stats.value : summary.value
  })
}
