import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import { useEventListener, useIntervalFn } from '@vueuse/core'
import { apiClient } from '@/api/client'
import type { WindowStats } from '@/types'

type UsageErrorReason = 'timeout' | 'unavailable'

interface ChannelMetrics {
  account_id: number
  concurrency: number
  current_concurrency: number | null
  usage: WindowStats | null
  usage_error?: boolean
  usage_error_reason?: UsageErrorReason
}

interface ChannelMetricsResponse {
  generated_at: string
  window_start: string
  window_end: string
  next_window_start?: string
  timezone: string
  channels: ChannelMetrics[]
  concurrency_error?: boolean
}

export const walletChannelMetricsAPI = {
  async list(accountIDs: number[], includeUsage: boolean, signal: AbortSignal): Promise<ChannelMetricsResponse> {
    const { data } = await apiClient.post<ChannelMetricsResponse>('/admin/accounts/wallet-overview/channels', {
      account_ids: accountIDs,
      include_usage: includeUsage
    }, { signal, timeout: includeUsage ? 40_000 : 15_000 })
    return data
  }
}

interface ChannelSnapshot extends Omit<ChannelMetrics, 'usage_error' | 'concurrency'> {
  concurrency: number | null
  concurrencyFailed: boolean
  concurrencyReadAt: number | null
  concurrencySequence: number
  usageFailed: boolean
  usageWindow: Pick<ChannelMetricsResponse, 'window_start' | 'window_end' | 'timezone'> | null
  usageReadAt: number | null
  usageAttemptAt: number | null
}

const emptyUsage = {
  usage: null, usageWindow: null, usageReadAt: null, usageAttemptAt: null,
  usageFailed: false, usage_error_reason: undefined
}

const MAX_CHANNELS_PER_REQUEST = 100
const USAGE_REFRESH_MS = 60_000
const CONCURRENCY_REFRESH_MS = 15_000

// One sequential queue per metric. A filter change can keep the useful part of a
// running batch and enqueue new IDs without restarting a slow usage aggregation.
function batchQueue(read: (ids: number[], signal: AbortSignal) => Promise<void>, onSlow?: (ids: number[]) => void) {
  const pending = new Set<number>()
  const awaiting = new Set<number>()
  let timer: ReturnType<typeof setTimeout> | undefined
  const busy = ref(false)
  let active: { controller: AbortController; ids: number[]; done: Promise<void> } | undefined

  function clearFallback() {
    clearTimeout(timer)
    timer = undefined
    awaiting.clear()
  }

  function cancel() {
    clearFallback()
    active?.controller.abort()
    active = undefined
    pending.clear()
    busy.value = false
  }

  function enqueue(ids: number[]) {
    for (const id of ids) {
      if (active?.ids.includes(id) || pending.has(id)) continue
      pending.add(id)
      if (onSlow) awaiting.add(id)
    }
    // Cover queued chunks too, even if the first batch is still waiting for SQL.
    if (onSlow && awaiting.size && timer === undefined) {
      timer = setTimeout(() => {
        onSlow([...awaiting])
        clearFallback()
      }, 1000)
    }
    if (active || !pending.size) return active?.done
    const job = { controller: new AbortController(), ids: [] as number[], done: Promise.resolve() }
    active = job
    busy.value = true
    job.done = (async () => {
      try {
        while (active === job && pending.size) {
          job.ids = Array.from(pending).slice(0, MAX_CHANNELS_PER_REQUEST)
          for (const id of job.ids) pending.delete(id)
          await read(job.ids, job.controller.signal)
          if (active !== job) return
          for (const id of job.ids) awaiting.delete(id)
        }
      } finally {
        if (active === job) {
          clearFallback()
          active = undefined
          busy.value = false
        }
      }
    })()
    return job.done
  }

  function retain(visible: Set<number>) {
    for (const id of pending) {
      if (visible.has(id)) continue
      pending.delete(id)
      awaiting.delete(id)
    }
    if (active && !active.ids.some(id => visible.has(id))) cancel()
  }

  onScopeDispose(cancel)
  return { busy, enqueue, retain, cancel }
}

function requestErrorReason(error: unknown): UsageErrorReason {
  const failure = error as { code?: string; status?: number } | null
  return failure?.code === 'ECONNABORTED' || failure?.code === 'ETIMEDOUT' ||
    failure?.status === 408 || failure?.status === 504 ? 'timeout' : 'unavailable'
}

// Older servers omit the next boundary. Respect DST when the browser
// recognizes the site zone, otherwise keep the offset of the supplied start.
function nextSiteDay(start: number, result: ChannelMetricsResponse) {
  const end = Date.parse(result.next_window_start ?? '')
  if (end > start && end <= start + 48 * 3600_000) return end
  let format: Intl.DateTimeFormat
  try { format = new Intl.DateTimeFormat('en-GB', { timeZone: result.timezone }) }
  catch { return start + 24 * 3600_000 }
  const date = format.format(start)
  let lo = 0
  let hi = 48 * 60 * 60
  while (hi - lo > 1) {
    const mid = Math.floor((lo + hi) / 2)
    if (format.format(start + mid * 1000) === date) lo = mid
    else hi = mid
  }
  return start + hi * 1000
}

/** Keep successful usage across brief page/filter changes, scoped to this view. */
export function useWalletChannelMetrics(accountIDs: Readonly<Ref<number[]>>) {
  const byID = shallowRef<Record<number, ChannelSnapshot | undefined>>({})
  const cache = new Map<number, ChannelSnapshot>()
  let visible = new Set<number>()
  const concurrency = batchQueue((ids, signal) => read(ids, false, signal))
  const usage = batchQueue((ids, signal) => read(ids, true, signal), ids => {
    if (document.visibilityState === 'visible') void concurrency.enqueue(ids.filter(id => visible.has(id)))
  })
  let sequence = 0
  let day: { start: number; end: number; timezone: string; expiresAt: number } | undefined
  let midnight: ReturnType<typeof setTimeout> | undefined

  function clearUsage() {
    cache.clear()
    const next = { ...byID.value }
    for (const [key, snapshot] of Object.entries(next)) {
      if (snapshot) next[Number(key)] = { ...snapshot, ...emptyUsage }
    }
    byID.value = next
  }

  function expireDay() {
    if (!day || Date.now() < day.expiresAt) return
    usage.cancel()
    clearUsage()
    day = undefined
    if (document.visibilityState === 'visible') void usage.enqueue([...visible])
  }

  // Concurrency-only reads also report the site day, but never move the
  // timestamp displayed for the last successful usage read.
  function syncDay(result: ChannelMetricsResponse, startedAt: number) {
    const start = Date.parse(result.window_start)
    const observed = Date.parse(result.window_end)
    if (!Number.isFinite(start) || !Number.isFinite(observed) || observed < start || !result.timezone ||
        (day && start < day.start)) return false
    if (!day || start !== day.start || result.timezone !== day.timezone) {
      const end = nextSiteDay(start, result)
      const expiresAt = startedAt + end - observed
      if (expiresAt <= Date.now()) return false
      const changed = !!day
      day = { start, end, timezone: result.timezone, expiresAt }
      clearTimeout(midnight)
      midnight = setTimeout(expireDay, expiresAt - Date.now())
      if (changed) clearUsage()
    }
    return Date.now() < day.expiresAt && observed < day.end
  }

  async function read(ids: number[], includeUsage: boolean, signal: AbortSignal) {
    const order = ++sequence
    const startedAt = Date.now()
    let result: ChannelMetricsResponse | undefined
    let validDay = false
    let changedDay = false
    let reason: UsageErrorReason = 'unavailable'
    try {
      result = await walletChannelMetricsAPI.list(ids, includeUsage, signal)
      if (signal.aborted) return
      const previousDay = day
      validDay = syncDay(result, startedAt)
      changedDay = !!previousDay && day !== previousDay
    } catch (error) {
      if (signal.aborted) return
      reason = requestErrorReason(error)
    }
    const next = { ...byID.value }
    const found = new Map(result?.channels?.map(item => [item.account_id, item]))
    const receivedAt = Date.now()
    const window = result && validDay
      ? { window_start: result.window_start, window_end: result.window_end, timezone: result.timezone }
      : null
    for (const id of ids) {
      if (!visible.has(id)) continue
      const channel = found.get(id)
      const item: ChannelSnapshot = {
        account_id: id, concurrency: null, current_concurrency: null, concurrencyFailed: false,
        concurrencyReadAt: null, concurrencySequence: 0, ...emptyUsage, ...next[id]
      }
      // A faster concurrency-only read can finish before an earlier combined read.
      if (order > item.concurrencySequence) {
        item.concurrencySequence = order
        item.concurrency = channel?.concurrency ?? item.concurrency
        item.concurrencyFailed = result?.concurrency_error === true || channel?.current_concurrency == null
        if (!item.concurrencyFailed && channel?.current_concurrency != null) {
          item.current_concurrency = channel.current_concurrency
          item.concurrencyReadAt = receivedAt
        }
      }
      if (includeUsage) {
        item.usageAttemptAt = startedAt
        if (window && !channel?.usage_error && channel?.usage != null) {
          item.usage = channel.usage
          item.usageWindow = window
          item.usageReadAt = receivedAt
          item.usageFailed = false
          item.usage_error_reason = undefined
        } else {
          item.usageFailed = true
          item.usage_error_reason = channel?.usage_error_reason === 'timeout' ? 'timeout' : reason
        }
      }
      next[id] = item
    }
    byID.value = next
    if (changedDay) {
      if (!includeUsage) usage.cancel()
      void usage.enqueue([...visible].filter(id => next[id]?.usageAttemptAt == null))
    }
  }

  function recent(at: number | null | undefined) {
    if (at == null) return false
    const age = Date.now() - at
    return age >= 0 && age < USAGE_REFRESH_MS
  }

  function prune() {
    for (const [id, item] of cache) if (!recent(item.usageReadAt)) cache.delete(id)
  }

  watch(() => accountIDs.value.join(','), () => {
    const previous = visible
    visible = new Set(accountIDs.value)
    usage.retain(visible)
    concurrency.retain(visible)
    expireDay()
    prune()
    for (const id of previous) {
      const item = byID.value[id]
      if (!visible.has(id) && item?.usage && !item.usageFailed && recent(item.usageReadAt)) cache.set(id, item)
    }
    const next: typeof byID.value = {}
    const missing: number[] = []
    const returning: number[] = []
    for (const id of visible) {
      const item = byID.value[id] ?? cache.get(id)
      if (item) next[id] = item
      cache.delete(id)
      if (!recent(item?.usageReadAt) || item?.usageFailed) missing.push(id)
      else if (!previous.has(id)) returning.push(id)
    }
    byID.value = next
    void usage.enqueue(missing)
    void concurrency.enqueue(returning)
  }, { immediate: true })

  function poll() {
    if (document.visibilityState !== 'visible') return
    expireDay()
    prune()
    const due: number[] = []
    const current: number[] = []
    for (const id of visible) {
      if (!usage.busy.value && !recent(byID.value[id]?.usageAttemptAt)) due.push(id)
      else current.push(id)
    }
    void usage.enqueue(due)
    void concurrency.enqueue(current)
  }

  useIntervalFn(poll, CONCURRENCY_REFRESH_MS)
  useEventListener(document, 'visibilitychange', poll)
  onScopeDispose(() => clearTimeout(midnight))

  return {
    byID,
    loading: computed(() => usage.busy.value || concurrency.busy.value),
    refresh: () => usage.enqueue([...visible])
  }
}
