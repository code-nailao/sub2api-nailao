import { computed, onMounted, ref, shallowRef, watch, type Ref } from 'vue'
import { useDocumentVisibility, useEventListener, useIntersectionObserver } from '@vueuse/core'
import { getStoredUserID } from '@/api/tokenRefresh'
import type { PaginatedResponse, UsageLog } from '@/types'
import type { AdminInflightQuery, AdminInflightUsage, InflightSnapshot } from './inflight'
import { liveKey, liveScope, localDay, outstandingRows, type LiveListParams } from './liveRows'

export interface LiveUsageProps {
  params: LiveListParams
  admin?: boolean
  busy: boolean
  history: UsageLog[]
  read: (query: AdminInflightQuery, options: { signal: AbortSignal }) => Promise<InflightSnapshot<AdminInflightUsage>>
  readPage: (signal: AbortSignal) => Promise<PaginatedResponse<UsageLog>>
}

const pollMs = 4000
const historyMs = 30000
const minHistoryMs = 8000
const hasModal = () => !!document.querySelector('[aria-modal="true"],dialog[open],.theme-tour-popover')

export function useLiveUsage(
  props: LiveUsageProps, panel: Ref<HTMLElement | undefined>, paused: Ref<boolean>,
  apply: (page: PaginatedResponse<UsageLog>) => void,
) {
  const viewer = getStoredUserID()
  const accountChanged = ref(false)
  const visible = useDocumentVisibility()
  const intersecting = ref(false)
  const modal = ref(false)
  const today = ref(localDay(new Date()))
  const snapshot = shallowRef<InflightSnapshot<AdminInflightUsage>>()
  const unavailable = ref(false)
  const historyStale = ref(false)
  const retry = ref(0)
  const elapsed = ref(0)
  const scope = computed(() => liveScope(props.params, !!props.admin, today.value))
  const identity = computed(() => JSON.stringify([viewer, props.admin, props.params, today.value]))
  const active = computed(() => !scope.value.reason && !accountChanged.value && !props.busy && !paused.value
    && visible.value === 'visible' && intersecting.value && !modal.value)
  const rows = computed(() => {
    const data = snapshot.value
    if (!data || unavailable.value || scope.value.reason || accountChanged.value) return []
    const items = outstandingRows(data.items, props.history, !!props.admin, viewer, data.truncated)
    const { start_date, end_date } = props.params
    if (!start_date || !end_date) return items
    return items.filter(item => {
      const day = localDay(new Date(item.started_at))
      return day >= start_date && day <= end_date
    })
  })

  const { isSupported } = useIntersectionObserver(panel, entries => {
    intersecting.value = entries[entries.length - 1]?.isIntersecting === true
  })
  const checkModal = () => { modal.value = hasModal() }
  onMounted(() => {
    if (!isSupported.value) intersecting.value = true
  })
  watch([intersecting, visible], ([inView, state], _, cleanup) => {
    if (!inView || state !== 'visible') return
    checkModal()
    // The first-visit tour, dialogs and console search mount on the body.
    const observer = new MutationObserver(checkModal)
    observer.observe(document.body, { childList: true, attributes: true, attributeFilter: ['class'] })
    cleanup(() => observer.disconnect())
  })
  function checkViewer() {
    if (viewer !== getStoredUserID()) {
      accountChanged.value = true
      snapshot.value = undefined
    }
  }
  useEventListener(window, 'storage', event => {
    if (!event.key || event.key === 'auth_user') checkViewer()
  })

  let lastHistory = Date.now()
  let historyDue = false
  let failures = 0
  watch(identity, () => {
    snapshot.value = undefined
    unavailable.value = false
    historyStale.value = false
    lastHistory = Date.now()
    historyDue = false
    failures = 0
  }, { flush: 'sync' })

  // A single cancellable generation owns both reads and the local elapsed clock.
  // Validate again after each await even when an adapter ignores cancellation.
  watch([identity, active, retry], ([key, enabled], _, cleanup) => {
    if (!enabled) return
    const controller = new AbortController()
    const { signal } = controller
    let readingHistory = false
    let timer: number | undefined
    let tick: number | undefined
    cleanup(() => {
      controller.abort()
      window.clearTimeout(timer)
      window.clearInterval(tick)
    })

    function current() {
      if (signal.aborted) return false
      checkViewer()
      checkModal()
      today.value = localDay(new Date())
      return key === identity.value && active.value && !signal.aborted
    }

    async function updateHistory() {
      const now = Date.now()
      if (readingHistory || now - lastHistory < (historyDue ? minHistoryMs : historyMs)) return
      readingHistory = true
      lastHistory = now
      historyDue = false
      try {
        const page = await props.readPage(signal)
        if (!current()) return
        if (!Array.isArray(page.items) || !Number.isSafeInteger(page.total) || page.total < page.items.length
          || (page.page != null && page.page !== 1)) throw new TypeError('Invalid usage page')
        apply(page)
        historyStale.value = false
      } catch {
        if (current()) historyStale.value = true
      } finally {
        readingHistory = false
      }
    }

    async function refresh() {
      if (!current()) return
      const target = scope.value
      if (target.reason) return
      let delay = pollMs
      try {
        const data = await props.read(target.query, { signal })
        if (!current()) return
        const previous = snapshot.value
        if (!data.available || (previous && Date.parse(data.as_of) < Date.parse(previous.as_of))) {
          throw new Error('Live usage unavailable')
        }
        const keys = new Set(data.items.map(liveKey))
        if (previous?.items.some(item => !keys.has(liveKey(item)))) historyDue = true
        if (data.items.some(item => item.stage === 'settling')) historyDue = true
        snapshot.value = data
        unavailable.value = false
        failures = 0
        window.clearInterval(tick)
        const asOf = Date.parse(data.as_of)
        elapsed.value = previous ? Math.max(elapsed.value, asOf) : asOf
        if (data.items.length) {
          const received = Date.now()
          tick = window.setInterval(() => {
            elapsed.value = Math.max(elapsed.value, asOf + Date.now() - received)
          }, 1000)
        }
        // A slow ledger read must not stall the lightweight status stream.
        void updateHistory()
      } catch (error) {
        if (!current()) return
        window.clearInterval(tick)
        unavailable.value = true
        const wait = Number((error as { retry_after_seconds?: number })?.retry_after_seconds)
        delay = Math.max(Math.min(60000, pollMs * 2 ** ++failures), Number.isFinite(wait) ? wait * 1000 : 0)
      }
      if (current()) timer = window.setTimeout(refresh, delay)
    }
    void refresh()
  }, { immediate: true })

  return {
    scope, active, snapshot, unavailable, historyStale, rows, elapsed, accountChanged,
    retry: () => { retry.value++ },
  }
}
