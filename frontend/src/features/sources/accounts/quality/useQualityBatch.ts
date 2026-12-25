import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import type { AccountListItem } from '@/types'
import { qualityAPI, type MetricsRow } from './api'
import type { QualityVisibilityRow } from './visibilityApi'

export type MetricReading = NonNullable<MetricsRow['metrics']>
type Reading = MetricsRow & { asOf: string; unavailable: boolean }

// Each endpoint owns its cancellation, retries and publication. A late metrics
// response must never be able to replace a schedule or a routing decision.
function useSlices<T>(
  ids: Readonly<Ref<number[]>>,
  viewer: () => number | undefined,
  enabled: () => boolean,
  read: (slice: number[], signal: AbortSignal) => Promise<Record<number, T>>,
  onFailure?: (previous: T) => T | undefined
) {
  const rows = shallowRef<Record<number, T>>({})
  const loading = ref(false)
  const errors = shallowRef(new Set<number>())
  const failed = computed(() => errors.value.size > 0)
  const page = computed(() => viewer() && enabled() ? ids.value : [])
  let active: AbortController | undefined
  let disposed = false

  function cancel() {
    active?.abort()
    active = undefined
    loading.value = false
  }

  async function refresh() {
    const current = page.value
    if (disposed || !current.length || active) return
    const controller = new AbortController()
    active = controller
    loading.value = true
    errors.value = new Set()
    try {
      for (let start = 0; start < current.length; start += 100) {
        // Chunk in display order. Sorting the full page would put the first
        // visible row in the slow tail when the list is sorted by descending ID.
        const slice = current.slice(start, start + 100).sort((a, b) => a - b)
        let result: Record<number, T> | undefined
        try {
          result = await read(slice, controller.signal)
        } catch (error) {
          if (controller.signal.aborted) return
          // Never retain readings on access denial or a successful omission.
          const status = (error as { status?: number } | null)?.status
          if (status && status >= 400 && status < 500) result = {}
        }
        if (controller.signal.aborted) return
        const next = { ...rows.value }
        const missing = new Set(errors.value)
        for (const id of slice) {
          if (result?.[id]) {
            next[id] = result[id]
          } else {
            missing.add(id)
            const fallback = !result && next[id] && onFailure?.(next[id])
            if (fallback) next[id] = fallback
            else delete next[id]
          }
        }
        errors.value = missing
        rows.value = next
      }
    } finally {
      if (active === controller) {
        active = undefined
        loading.value = false
      }
    }
  }

  function reload() {
    cancel()
    rows.value = {}
    errors.value = new Set()
    return refresh()
  }

  const identity = computed(() => [viewer(), [...page.value].sort((a, b) => a - b).join(',')].join(':'))
  watch(identity, reload, { immediate: true, flush: 'sync' })
  onScopeDispose(() => { disposed = true; cancel() })
  return { rows, loading, errors, failed, refresh, reload, cancel }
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
  const metrics = useSlices<Reading>(
    ids, viewer, () => visible('quality_metrics'),
    async (slice, signal) => {
      const batch = await qualityAPI.metricsBatch(slice, signal)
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
    previous => previous.metrics_hidden ? previous : previous.metrics ? {
      ...previous, metrics: { ...previous.metrics, stale: true }, unavailable: true
    } : undefined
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
    metrics, retrySummary: summary.refresh, invalidateRouting, refreshAfterScheduling,
    refresh: () => Promise.all([summary.refresh(), metrics.refresh()]),
    reload: () => Promise.all([summary.reload(), metrics.reload()])
  }
}
