// Vite emits this event for *all* dynamic imports. A failed hover/idle
// prefetch must not reload a page that still contains unsaved form data.
// Let Vite throw normally; only an error reaching bootstrap or the active
// navigation can request a reload.
const preloadFailures = new WeakSet<object>()

export function trackPreloadError(event: Event) {
  const failure = (event as Event & { payload?: unknown }).payload
  if (failure && typeof failure === 'object') preloadFailures.add(failure)
}

export function recoverPreloadError(error: unknown, reload = () => window.location.reload()): boolean {
  if (!(error instanceof Error) || !(preloadFailures.has(error) || error.name === 'ChunkLoadError' ||
      /Failed to fetch dynamically imported module|Loading (CSS )?chunk|Unable to preload CSS/.test(error.message))) {
    return false
  }
  const key = 'chunk_reload_attempted'
  const now = Date.now()
  try {
    const last = sessionStorage.getItem(key)
    if (last && now - Number(last) <= 10_000) {
      console.error('Chunk load error persists after reload. Please clear browser cache.')
      return false
    }
    sessionStorage.setItem(key, String(now))
  } catch {
    // Without a persistent guard a reload can loop indefinitely.
    return false
  }
  reload()
  return true
}
