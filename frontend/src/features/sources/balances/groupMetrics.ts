import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core'
import { adminAPI } from '@/api/admin'

export type GroupCapacity = Awaited<ReturnType<typeof adminAPI.groups.getCapacitySummary>>[number]
export type GroupUsage = Awaited<ReturnType<typeof adminAPI.groups.getUsageSummary>>[number]

function useGroupSummary<T extends { group_id: number }>(
  active: Readonly<Ref<boolean>>,
  interval: number,
  fetchSummary: () => Promise<T[]>
) {
  const values = shallowRef(new Map<number, T>())
  const failed = ref(false)
  let generation = 0
  let inFlight: { generation: number; result: Promise<void> } | undefined
  let disposed = false

  async function refresh(): Promise<void> {
    if (disposed || !active.value) return
    const request = generation
    if (inFlight) {
      if (inFlight.generation === request) return inFlight.result
      // Do not start another whole-site read while the previous view's request is in flight.
      await inFlight.result
      if (request === generation) return refresh()
      return
    }
    const isCurrent = () => !disposed && active.value && request === generation
    const result = Promise.resolve().then(async () => {
      if (!isCurrent()) return
      try {
        const rows = await fetchSummary()
        if (!isCurrent()) return
        values.value = new Map(rows.map(item => [item.group_id, item]))
        failed.value = false
      } catch {
        if (!isCurrent()) return
        failed.value = true
      }
    }).finally(() => { inFlight = undefined })
    inFlight = { generation: request, result }
    return result
  }

  const { pause, resume } = useIntervalFn(refresh, interval, { immediate: false })
  watch(active, visible => {
    generation++
    if (visible) {
      void refresh()
      resume()
    } else {
      pause()
      values.value = new Map()
      failed.value = false
    }
  }, { immediate: true, flush: 'sync' })
  onScopeDispose(() => { disposed = true })
  return { values, failed, refresh }
}

/** Reuse group management summaries without attributing shared account usage to groups. */
export function useWalletGroupMetrics(enabled: Readonly<Ref<boolean>>) {
  const visibility = useDocumentVisibility()
  const active = computed(() => enabled.value && visibility.value === 'visible')
  // Capacity and usage run independently; a slow usage query shouldn't delay current concurrency.
  const capacity = useGroupSummary(active, 15_000, () => adminAPI.groups.getCapacitySummary())
  const usage = useGroupSummary(active, 60_000, () => adminAPI.groups.getUsageSummary())
  return {
    capacity: capacity.values,
    usage: usage.values,
    capacityFailed: capacity.failed,
    usageFailed: usage.failed,
    refresh: async () => { await Promise.all([capacity.refresh(), usage.refresh()]) }
  }
}
