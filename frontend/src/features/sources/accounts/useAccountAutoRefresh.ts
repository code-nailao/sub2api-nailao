import { onMounted, ref } from 'vue'
import { useIntervalFn } from '@vueuse/core'

const AUTO_REFRESH_STORAGE_KEY = 'account-auto-refresh'
export const autoRefreshIntervals = [5, 10, 15, 30] as const
type RefreshInterval = (typeof autoRefreshIntervals)[number]
const AUTO_REFRESH_SILENT_WINDOW_MS = 15000

export function useAccountAutoRefresh(paused: () => boolean, refresh: () => Promise<void>) {
  const autoRefreshEnabled = ref(false)
  const autoRefreshIntervalSeconds = ref<RefreshInterval>(30)
  const autoRefreshCountdown = ref(0)
  const autoRefreshSilentUntil = ref(0)
  let refreshing = false

  const loadSavedAutoRefresh = () => {
    try {
      const saved = localStorage.getItem(AUTO_REFRESH_STORAGE_KEY)
      if (!saved) return
      const parsed = JSON.parse(saved) as { enabled?: boolean; interval_seconds?: number }
      autoRefreshEnabled.value = parsed.enabled === true
      const interval = autoRefreshIntervals.find(seconds => seconds === Number(parsed.interval_seconds))
      if (interval) autoRefreshIntervalSeconds.value = interval
    } catch (e) {
      console.error('Failed to load saved auto refresh settings:', e)
    }
  }

  const saveAutoRefreshToStorage = () => {
    try {
      localStorage.setItem(
        AUTO_REFRESH_STORAGE_KEY,
        JSON.stringify({
          enabled: autoRefreshEnabled.value,
          interval_seconds: autoRefreshIntervalSeconds.value
        })
      )
    } catch (e) {
      console.error('Failed to save auto refresh settings:', e)
    }
  }

  if (typeof window !== 'undefined') loadSavedAutoRefresh()

  const setAutoRefreshEnabled = (enabled: boolean) => {
    autoRefreshEnabled.value = enabled
    saveAutoRefreshToStorage()
    if (enabled) {
      autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
      resumeAutoRefresh()
    } else {
      pauseAutoRefresh()
      autoRefreshCountdown.value = 0
    }
  }

  const setAutoRefreshInterval = (seconds: RefreshInterval) => {
    autoRefreshIntervalSeconds.value = seconds
    saveAutoRefreshToStorage()
    if (autoRefreshEnabled.value) {
      autoRefreshCountdown.value = seconds
    }
  }

  const enterAutoRefreshSilentWindow = () => {
    autoRefreshSilentUntil.value = Date.now() + AUTO_REFRESH_SILENT_WINDOW_MS
    autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
  }

  const { pause: pauseAutoRefresh, resume: resumeAutoRefresh } = useIntervalFn(async () => {
    if (!autoRefreshEnabled.value || document.hidden || paused() || refreshing) return
    const remaining = autoRefreshSilentUntil.value - Date.now()
    if (remaining > 0) {
      autoRefreshCountdown.value = Math.ceil(remaining / 1000)
      return
    }
    if (autoRefreshCountdown.value > 0) {
      autoRefreshCountdown.value--
      return
    }

    autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
    refreshing = true
    try {
      await refresh()
    } catch (error) {
      console.error('Auto refresh failed:', error)
    } finally {
      refreshing = false
    }
  }, 1000, { immediate: false })

  onMounted(() => {
    if (!autoRefreshEnabled.value) return
    autoRefreshCountdown.value = autoRefreshIntervalSeconds.value
    resumeAutoRefresh()
  })

  return {
    autoRefreshEnabled, autoRefreshCountdown, autoRefreshIntervalSeconds,
    setAutoRefreshEnabled, setAutoRefreshInterval, enterAutoRefreshSilentWindow
  }
}
