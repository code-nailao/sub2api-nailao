import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import type { AccountListItem } from '@/types'
import { qualityAPI, type AccountQualityMetrics, type QualitySummary } from './api'

export interface MetricReading extends AccountQualityMetrics {
  as_of?: string
  stale?: boolean
}

interface QualityRow extends QualitySummary {
  metrics: MetricReading | null
}

export function useQualityBatch(
  accounts: Readonly<Ref<AccountListItem[]>>,
  visible: (column: string) => boolean,
  viewer: () => number | undefined
) {
  const rows = shallowRef<Record<number, QualityRow>>({})
  const failed = ref(false)
  const loading = ref(false)
  const metricsUnavailable = ref(false)
  const asOf = ref('')
  const metrics = computed(() => visible('quality_metrics'))
  // Routing holds must remain visible under the manual scheduling switch
  // even when the compact probe badge is hidden in the name column.
  const enabled = computed(() => metrics.value || visible('quality_probe') || visible('schedulable'))
  const ids = computed(() => enabled.value
    ? [...new Set(accounts.value.filter(a => a.platform === 'openai').map(a => a.id))].sort((a, b) => a - b)
    : [])
  let active: AbortController | undefined
  let disposed = false
  let previousViewer: number | undefined
  const identity = computed(() => [viewer(), metrics.value, ids.value.join(',')].join(':'))

  async function refresh() {
    if (disposed || !viewer()) return
    const page = ids.value
    if (!page.length || active) return
    const controller = new AbortController()
    active = controller
    loading.value = true
    try {
      const next: Record<number, QualityRow> = {}
      let unavailable = false
      let measured = ''
      // Respect large custom page sizes without fanning out concurrent queries.
      for (let start = 0; start < page.length; start += 100) {
        const batch = await qualityAPI.batch(page.slice(start, start + 100), metrics.value, controller.signal)
        if (controller.signal.aborted) return
        unavailable ||= batch.metrics_unavailable
        if (!measured || Date.parse(batch.as_of) < Date.parse(measured)) measured = batch.as_of
        Object.assign(next, batch.rows)
      }
      rows.value = next
      asOf.value = measured
      metricsUnavailable.value = unavailable
      failed.value = false
    } catch {
      if (controller.signal.aborted) return
      // A transport failure retains the last snapshot, not a successful
      // refresh. Do not renew its timestamp or mark other slices as fresh.
      const retained = { ...rows.value }
      for (const id of page) {
        const row = retained[id]
        if (row?.metrics) retained[id] = { ...row, metrics: { ...row.metrics, stale: true } }
      }
      rows.value = retained
      failed.value = true
    } finally {
      if (active === controller) {
        loading.value = false
        active = undefined
      }
    }
  }
  function cancel() {
    active?.abort()
    active = undefined
    loading.value = false
  }

  function reload() {
    cancel()
    return refresh()
  }

  function refreshAfterScheduling(accountIds: ReadonlySet<number>, schedulable: boolean) {
    const affected = ids.value.filter(id => accountIds.has(id))
    if (!affected.length) return
    if (!schedulable) {
      const next = { ...rows.value }
      for (const id of affected) {
        const row = next[id]
        // The stop is committed. Do not show the old schedule if routing
        // gets switched back on before this read completes.
        if (row?.scheduled) next[id] = { ...row, scheduled: false, next_run_at: null }
      }
      rows.value = next
    }
    void reload()
  }

  watch(identity, () => {
    cancel()
    const currentViewer = viewer()
    const overlap: Record<number, QualityRow> = {}
    // Keep only fresh rows still on screen during a filter/page transition.
    // Never reuse rows across administrators, or skip the probe status read.
    if (currentViewer && currentViewer === previousViewer && metrics.value) {
      const now = Date.now()
      for (const id of ids.value) {
        const row = rows.value[id]
        const reading = row?.metrics
        if (!reading?.as_of || reading.stale) continue
        const age = now - Date.parse(reading.as_of)
        if (age >= 0 && age < 30_000) overlap[id] = row
      }
    }
    previousViewer = currentViewer
    rows.value = overlap
    failed.value = false
    metricsUnavailable.value = false
    asOf.value = ''
    void refresh()
  }, { immediate: true, flush: 'sync' })
  onScopeDispose(() => { disposed = true; cancel() })
  return { rows, failed, loading, metricsUnavailable, asOf, refresh, reload, refreshAfterScheduling }
}
