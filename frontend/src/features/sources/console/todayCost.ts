import { computed, inject, ref, shallowRef, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import { usageAPI } from '@/api/usage'
import { consolePageKey } from './consoleShell'

const ttlMs = 60_000

interface DailyRead {
  midnight: number
  until: number
  result: Promise<number | undefined>
}

// The API client sends the browser timezone with /usage/stats.
function nextMidnight() {
  return new Date().setHours(24, 0, 0, 0)
}

function createTodayCost(userId: number, balance: number, pending?: DailyRead) {
  const amount = ref<number>()
  let cached: DailyRead | undefined
  let readers = 0
  let timer: number | undefined

  function schedule(until: number) {
    if (!readers) return
    window.clearTimeout(timer)
    timer = window.setTimeout(refresh, Math.max(0, until - Date.now()))
  }

  function read() {
    const midnight = nextMidnight()
    if (!cached || cached.midnight !== midnight || cached.until <= Date.now()) {
      if (cached?.midnight !== midnight) amount.value = undefined
      const result = usageAPI.getStats('today')
        .then(stats => Number.isFinite(stats.total_actual_cost) ? stats.total_actual_cost : undefined)
        .catch(() => undefined)
      // While a read is pending, only a new calendar day can supersede it.
      cached = { midnight, until: midnight, result }
      pending = cached
      void result.then(value => {
        if (cached?.result !== result) return
        pending = undefined
        if (Date.now() >= midnight) return
        if (value !== undefined) amount.value = value
        cached.until = Math.min(midnight, Date.now() + ttlMs)
        schedule(cached.until)
      })
    }
    schedule(cached.until)
    return cached.result
  }

  // A wallet update invalidates the figure, but the previous request cannot
  // be cancelled. Only the balance still on screen needs a follow-up read.
  if (pending) void pending.result.then(() => {
    if (cached) return
    pending = undefined
    refresh()
  })

  function refresh() {
    if (!readers || !isVisible()) return
    if (pending?.midnight === nextMidnight()) schedule(pending.midnight)
    else void read()
  }

  function subscribe() {
    readers++
    refresh()
    return () => {
      if (--readers === 0) window.clearTimeout(timer)
    }
  }

  return { userId, balance, amount, read, subscribe, get pending() { return pending } }
}

// The persistent layout owns both the sidebar and orders, and changes on sign-in.
// Standalone mounts still share one entry across navigation.
type TodayCost = ReturnType<typeof createTodayCost>
const layouts = new WeakMap<object, TodayCost>()
const standalone = {}

function todayCostFor(layout: object, userId: number, balance: number) {
  let entry = layouts.get(layout)
  if (entry?.userId !== userId || entry.balance !== balance) {
    entry = createTodayCost(userId, balance, entry?.userId === userId ? entry.pending : undefined)
    layouts.set(layout, entry)
  }
  return entry
}

export function readTodayCost(userId: number, balance: number) {
  return todayCostFor(standalone, userId, balance).read()
}

function isVisible() {
  return !document.hidden && document.visibilityState === 'visible'
}

export function useTodayCost(userId: () => number, balance: () => number, enabled: () => boolean) {
  const layout = inject(consolePageKey, null) ?? standalone
  const current = shallowRef<TodayCost>()
  const visible = ref(isVisible())
  useEventListener(document, 'visibilitychange', () => { visible.value = isVisible() })

  watch([userId, balance, enabled, visible], ([id, funds, allowed, active], _, onCleanup) => {
    if (!allowed || !Number.isFinite(id) || id <= 0) {
      current.value = undefined
      return
    }
    current.value = todayCostFor(layout, id, funds)
    if (active) onCleanup(current.value.subscribe())
  }, { immediate: true })
  return computed(() => current.value?.amount.value)
}
