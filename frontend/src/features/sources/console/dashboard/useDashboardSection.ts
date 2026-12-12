import { onScopeDispose, shallowReactive, watch, type WatchSource } from 'vue'

// Only a filter change invalidates the visible result. A refresh can fail without
// discarding it. Snapshot and quota APIs cannot cancel HTTP, so check the signal
// before publishing their results as well as passing it to cancellable reads.
export function useDashboardSection<T>(read: (signal: AbortSignal) => Promise<T>, filters: WatchSource[] = []) {
  let request: AbortController | undefined
  const section = shallowReactive({ data: undefined as T | undefined, loading: false, failed: false, load, clear })

  function clear() {
    request?.abort()
    section.data = undefined
    section.loading = false
    section.failed = false
  }

  async function load() {
    request?.abort()
    request = new AbortController()
    const { signal } = request
    section.loading = true
    section.failed = false
    try {
      const data = await read(signal)
      if (!signal.aborted) section.data = data
    } catch {
      if (!signal.aborted) section.failed = true
    } finally {
      if (!signal.aborted) section.loading = false
    }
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
