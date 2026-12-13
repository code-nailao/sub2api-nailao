import { ref, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import { usageAPI } from '@/api/usage'

// AppLayout remounts on navigation. Share only the current user's daily subtotal,
// including in-flight reads, without loading their full dashboard history.
interface TodayCostEntry {
  userId: number
  balance: number
  date: string
  until: number
  value?: number
  result: Promise<number | undefined>
}
let last: TodayCostEntry | undefined

function todayCostEntry(userId: number, balance: number) {
  const now = new Date()
  const date = now.toDateString()
  if (last && last.userId === userId && last.balance === balance && last.date === date && last.until > now.getTime()) {
    return last
  }
  const result = usageAPI.getStats('today')
    .then(stats => Number.isFinite(stats.total_actual_cost) ? stats.total_actual_cost : undefined)
    .catch(() => undefined)
  const entry: TodayCostEntry = { userId, balance, date, until: now.getTime() + 60_000, result }
  // A remount can render the settled amount without waiting for another promise callback.
  void result.then(value => { entry.value = value })
  last = entry
  return entry
}

export function readTodayCost(userId: number, balance: number) {
  return todayCostEntry(userId, balance).result
}

export function useTodayCost(userId: () => number, balance: () => number, enabled: () => boolean) {
  const today = ref<number>()
  const visible = ref(!document.hidden)
  const day = ref(new Date().toDateString())
  useEventListener(document, 'visibilitychange', () => { visible.value = !document.hidden })
  watch(() => [userId(), balance(), enabled(), visible.value, day.value], (_, __, onCleanup) => {
    if (!enabled() || !userId() || !visible.value) {
      today.value = undefined
      return
    }
    let current = true
    const midnight = new Date()
    midnight.setHours(24, 0, 0, 0)
    const timer = window.setTimeout(() => { day.value = new Date().toDateString() }, midnight.getTime() - Date.now() + 100)
    onCleanup(() => {
      current = false
      window.clearTimeout(timer)
    })
    const entry = todayCostEntry(userId(), balance())
    today.value = entry.value
    void entry.result.then(value => {
      if (current) today.value = value
    })
  }, { immediate: true })
  return today
}
