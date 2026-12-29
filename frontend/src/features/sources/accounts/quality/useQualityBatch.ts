import { computed, onScopeDispose, ref, shallowReactive, shallowRef, watch, type Ref } from 'vue'
import type { AccountListItem } from '@/types'
import { defaultMetricWindowHours, metricWindowHours, qualityAPI, type MetricsRow } from './api'
import type { QualityVisibilityRow } from './visibilityApi'

export type MetricReading = NonNullable<MetricsRow['metrics']>
type Reading = MetricsRow & { asOf: string; unavailable: boolean }

function metricWindowStorageKey(viewerID: number) {
  return `sources.accountQuality.windowHours.${viewerID}`
}

function useMetricWindow(viewer: () => number | undefined) {
  const preferences = shallowReactive(new Map<number, number>())
  return computed<number>({
    get() {
      const id = viewer()
      if (!id) return defaultMetricWindowHours
      const selected = preferences.get(id)
      if (selected !== undefined) return selected
      try {
        const stored = localStorage.getItem(metricWindowStorageKey(id))
        return metricWindowHours.find(hours => String(hours) === stored) ?? defaultMetricWindowHours
      } catch {
        return defaultMetricWindowHours
      }
    },
    set(hours) {
      const id = viewer()
      if (!id || !metricWindowHours.some(option => option === hours)) return
      try {
        localStorage.setItem(metricWindowStorageKey(id), String(hours))
      } catch { /* The current view can still use the preference. */ }
      preferences.set(id, hours)
    }
  })
}

// Each endpoint owns its cancellation, retries and publication. A late metrics
// response must never be able to replace a schedule or a routing decision.
function useSlices<T>(
  ids: Readonly<Ref<number[]>>,
  viewer: () => number | undefined,
  enabled: () => boolean,
  read: (slice: number[], signal: AbortSignal) => Promise<Record<number, T>>,
  options: { windowHours?: Ref<number>; onFailure?: (previous: T) => T | undefined } = {}
) {
  const rows = shallowRef<Record<number, T>>({})
  const loading = ref(false)
  const retries = shallowReactive(new Map<number, AbortController>())
  const loadingIds = computed(() => new Set(retries.keys()))
  const errors = shallowRef(new Set<number>())
  const failed = computed(() => errors.value.size > 0)
  const page = computed(() => viewer() && enabled() ? ids.value : [])
  let active: { controller: AbortController; retriedIds: Set<number> } | undefined
  let disposed = false

  function cancel() {
    active?.controller.abort()
    active = undefined
    for (const controller of retries.values()) controller.abort()
    retries.clear()
    loading.value = false
  }

  async function readSlice(slice: number[], signal: AbortSignal, retriedIds?: ReadonlySet<number>) {
    let result: Record<number, T> | undefined
    try {
      result = await read(slice, signal)
    } catch (error) {
      // Never retain readings on access denial or a successful omission.
      const status = (error as { status?: number } | null)?.status
      if (status && status >= 400 && status < 500) result = {}
    }
    if (signal.aborted) return
    const next = { ...rows.value }
    const missing = new Set(errors.value)
    for (const id of slice) {
      if (retriedIds?.has(id)) continue
      if (result?.[id]) {
        next[id] = result[id]
        missing.delete(id)
      } else {
        missing.add(id)
        const previous = next[id]
        const fallback = !result && previous && options.onFailure?.(previous)
        if (fallback) next[id] = fallback
        else delete next[id]
      }
    }
    errors.value = missing
    rows.value = next
  }

  async function refresh() {
    if (disposed || active) return
    const current = page.value.filter(id => !retries.has(id))
    if (!current.length) return
    const controller = new AbortController()
    const retriedIds = new Set<number>()
    active = { controller, retriedIds }
    loading.value = true
    errors.value = new Set([...errors.value].filter(id => retries.has(id)))
    try {
      for (let start = 0; start < current.length && !controller.signal.aborted; start += 100) {
        // Chunk in display order. Sorting the full page would put the first
        // visible row in the slow tail when the list is sorted by descending ID.
        const slice = current.slice(start, start + 100).filter(id => !retriedIds.has(id)).sort((a, b) => a - b)
        if (slice.length) await readSlice(slice, controller.signal, retriedIds)
      }
    } finally {
      if (active?.controller === controller) {
        active = undefined
        loading.value = false
      }
    }
  }

  async function retry(id: number) {
    if (disposed || !page.value.includes(id) || retries.has(id)) return
    const controller = new AbortController()
    // A batch already in progress must leave publication for this row to its retry.
    active?.retriedIds.add(id)
    retries.set(id, controller)
    try {
      await readSlice([id], controller.signal)
    } finally {
      if (retries.get(id) === controller) retries.delete(id)
    }
  }

  function reload() {
    cancel()
    rows.value = {}
    errors.value = new Set()
    return refresh()
  }

  const identity = computed(() => [
    viewer(), [...page.value].sort((a, b) => a - b).join(','), options.windowHours?.value
  ].join(':'))
  watch(identity, reload, { immediate: true, flush: 'sync' })
  onScopeDispose(() => { disposed = true; cancel() })
  return { rows, loading, loadingIds, errors, failed, refresh, reload, retry, cancel }
}

export function useQualityBatch(
  accounts: Readonly<Ref<AccountListItem[]>>,
  visible: (column: string) => boolean,
  viewer: () => number | undefined
) {
  const ids = computed(() => [...new Set(accounts.value
    .filter(a => a.platform === 'openai').map(a => a.id))])
  const summary = useSlices<QualityVisibilityRow>(
    ids, viewer, () => visible('quality_probe') || visible('schedulable'),
    async (slice, signal) => (await qualityAPI.batch(slice, false, signal)).rows
  )
  const windowHours = useMetricWindow(viewer)
  const metrics = useSlices<Reading>(
    ids, viewer, () => visible('quality_metrics'),
    async (slice, signal) => {
      const hours = windowHours.value
      const batch = await qualityAPI.metricsBatch(slice, hours, signal)
      if (batch.window_hours !== hours) return {}
      const readings: Record<number, Reading> = {}
      for (const id of slice) {
        const row = batch.rows[id]
        if (!row) continue
        readings[id] = {
          metrics_hidden: row.metrics_hidden, metrics_status: row.metrics_status,
          metrics: row.metrics_hidden ? null : row.metrics,
          asOf: batch.as_of, unavailable: batch.metrics_unavailable
        }
      }
      return readings
    },
    {
      windowHours,
      onFailure: previous => previous.metrics_hidden ? previous : previous.metrics ? {
        ...previous, metrics: { ...previous.metrics, stale: true }, unavailable: true
      } : undefined
    }
  )

  // An ETag poll can change routing without changing the page identity.
  // Invalidate before publishing the list so its watcher and the poll share
  // one replacement read, even if the ID set changes at the same time.
  function invalidateRouting(changed: number[]) {
    if (!changed.length) return
    summary.cancel()
    const next = { ...summary.rows.value }
    for (const id of changed) delete next[id]
    summary.rows.value = next
  }

  function refreshAfterScheduling(accountIds: ReadonlySet<number>, schedulable: boolean) {
    const affected = ids.value.filter(id => accountIds.has(id))
    if (!affected.length) return
    summary.cancel()
    const next = { ...summary.rows.value }
    for (const id of affected) {
      const row = next[id]
      if (!row) continue
      // Stopping commits the plan change. Enabling routing cannot revive it.
      if (!schedulable) next[id] = { ...row, scheduled: false, next_run_at: null }
      else if (row.isolated || row.scheduled) delete next[id]
    }
    summary.rows.value = next
    void summary.refresh()
  }

  return {
    rows: summary.rows, loading: summary.loading, failed: summary.failed, errors: summary.errors,
    metrics: { ...metrics, windowHours }, retrySummary: summary.refresh, invalidateRouting, refreshAfterScheduling,
    refresh: () => Promise.all([summary.refresh(), metrics.refresh()]),
    reload: () => Promise.all([summary.reload(), metrics.reload()])
  }
}
