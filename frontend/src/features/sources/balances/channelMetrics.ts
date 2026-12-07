import { onScopeDispose, ref, watch, type Ref } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { apiClient } from '@/api/client'
import type { WindowStats } from '@/types'

interface ChannelMetrics {
  account_id: number
  concurrency: number
  current_concurrency: number | null
  usage: WindowStats | null
  usage_error?: boolean
}

interface ChannelMetricsResponse {
  generated_at: string
  window_start: string
  window_end: string
  timezone: string
  channels: ChannelMetrics[]
  concurrency_error?: boolean
}

export const walletChannelMetricsAPI = {
  async list(accountIDs: number[], includeUsage: boolean, signal: AbortSignal): Promise<ChannelMetricsResponse> {
    const { data } = await apiClient.post<ChannelMetricsResponse>('/admin/accounts/wallet-overview/channels', {
      account_ids: accountIDs,
      include_usage: includeUsage
    }, { signal, timeout: 15000 })
    return data
  }
}

interface ChannelSnapshot extends Omit<ChannelMetrics, 'usage_error' | 'concurrency'> {
  concurrency: number | null
  concurrencyFailed: boolean
  concurrencyReadAt: number | null
  usageFailed: boolean
  usageDay: string | null
  usageReadAt: number | null
}

const MAX_CHANNELS_PER_REQUEST = 100
const USAGE_REFRESH_MS = 60_000
const CONCURRENCY_REFRESH_MS = 15_000

/** Keep one metrics snapshot for the displayed page. Balance timing remains independent. */
export function useWalletChannelMetrics(accountIDs: Readonly<Ref<number[]>>) {
  const byID = ref<Record<number, ChannelSnapshot | undefined>>({})
  const usageWindow = ref<Pick<ChannelMetricsResponse, 'window_start' | 'window_end' | 'timezone'> | null>(null)
  const loading = ref(false)
  let active: AbortController | undefined
  let lastUsageStartedAt = Number.NEGATIVE_INFINITY

  function replaceWindow(result: ChannelMetricsResponse) {
    if (!result.window_start || !result.window_end || !result.timezone) return
    const previous = usageWindow.value
    if (!previous || previous.window_start !== result.window_start || previous.timezone !== result.timezone ||
        Date.parse(result.window_end) >= Date.parse(previous.window_end)) {
      usageWindow.value = { window_start: result.window_start, window_end: result.window_end, timezone: result.timezone }
    }
  }

  function applyBatch(ids: number[], includeUsage: boolean, result?: ChannelMetricsResponse) {
    if (includeUsage && result) replaceWindow(result)
    const next = { ...byID.value }
    const found = new Map(result?.channels.map(item => [item.account_id, item]))
    const receivedAt = Date.now()
    for (const id of ids) {
      const old = next[id]
      const channel = found.get(id)
      const concurrencyFailed = result?.concurrency_error === true || channel?.current_concurrency == null
      const usageFailed = includeUsage ? channel?.usage_error === true || channel?.usage == null || !result?.window_start : old?.usageFailed ?? false
      next[id] = {
        account_id: id,
        concurrency: channel?.concurrency ?? old?.concurrency ?? null,
        current_concurrency: concurrencyFailed ? old?.current_concurrency ?? null : channel?.current_concurrency ?? null,
        usage: includeUsage && !usageFailed ? channel?.usage ?? null : old?.usage ?? null,
        usageDay: includeUsage && !usageFailed ? result?.window_start ?? null : old?.usageDay ?? null,
        usageReadAt: includeUsage && !usageFailed ? receivedAt : old?.usageReadAt ?? null,
        concurrencyFailed,
        concurrencyReadAt: concurrencyFailed ? old?.concurrencyReadAt ?? null : receivedAt,
        usageFailed
      }
    }
    byID.value = next
  }

  async function load(includeUsage: boolean, restart = false) {
    if (active) {
      if (!restart) return
      active.abort()
    }
    const ids = [...accountIDs.value]
    if (!ids.length) {
      active = undefined
      loading.value = false
      return
    }
    const request = new AbortController()
    active = request
    if (includeUsage) lastUsageStartedAt = Date.now()
    loading.value = true
    try {
      // Sequential chunks cap database/cache load even for a large shared wallet.
      for (let index = 0; index < ids.length; index += MAX_CHANNELS_PER_REQUEST) {
        const batch = ids.slice(index, index + MAX_CHANNELS_PER_REQUEST)
        try {
          const result = await walletChannelMetricsAPI.list(batch, includeUsage, request.signal)
          if (active !== request) return
          applyBatch(batch, includeUsage, result)
        } catch {
          if (active !== request) return
          applyBatch(batch, includeUsage)
        }
      }
    } finally {
      if (active === request) {
        active = undefined
        loading.value = false
      }
    }
  }

  // The ID set, not row order/object identity, drives a reload. Don't blank
  // surviving rows when filters, sort or a periodic overview response reorders them.
  watch(() => accountIDs.value.join(','), () => {
    const previous = byID.value
    byID.value = Object.fromEntries(accountIDs.value.flatMap(id => previous[id] ? [[id, previous[id]]] : []))
    void load(true, true)
  }, { immediate: true })

  useIntervalFn(() => {
    if (document.visibilityState !== 'visible') return
    const elapsed = Date.now() - lastUsageStartedAt
    void load(elapsed >= USAGE_REFRESH_MS || elapsed < 0)
  }, CONCURRENCY_REFRESH_MS)

  onScopeDispose(() => {
    active?.abort()
    active = undefined
  })

  return {
    byID,
    usageWindow,
    loading,
    refresh: () => load(true, true)
  }
}
