import { watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import type { UsageLog } from '@/types'

const replaced = Symbol('usage export session changed')

// Axios reads the current browser session on every request. Keep an export tied
// to the initiating store identity AND the persisted session, including while
// an import, network read or rate-limit timer is pending.
export function guardUsageExport(controller: AbortController, admin: boolean) {
  const auth = useAuthStore()
  const { signal } = controller
  const owner = auth.user?.id
  const role = auth.user?.role
  const token = auth.token

  function matchesStoredUser(raw: string | null) {
    try {
      const user = raw && JSON.parse(raw)
      return user?.id === owner && user.role === role && user.status === 'active' && !user.deleted_at
    } catch {
      return false
    }
  }

  function authorized() {
    try {
      return !!owner && Number.isSafeInteger(owner) && owner > 0 && auth.isAuthenticated &&
        (role === 'admin' || role === 'user') && (!admin || (auth.isAdmin && role === 'admin')) &&
        auth.user?.id === owner && auth.user.role === role && auth.user.status === 'active' && !auth.user.deleted_at &&
        !!token && auth.token === token && localStorage.getItem('auth_token') === token &&
        matchesStoredUser(localStorage.getItem('auth_user'))
    } catch {
      return false
    }
  }

  function storage(event: StorageEvent) {
    if (event.key === null ||
      (event.key === 'auth_token' && event.newValue !== token) ||
      (event.key === 'auth_user' && !matchesStoredUser(event.newValue))) controller.abort(replaced)
  }
  const stop = watch(authorized, valid => {
    if (!valid) controller.abort(replaced)
  }, { flush: 'sync' })
  window.addEventListener('storage', storage)
  function dispose() {
    stop()
    window.removeEventListener('storage', storage)
    signal.removeEventListener('abort', dispose)
  }
  signal.addEventListener('abort', dispose, { once: true })

  function check(rows?: UsageLog[]) {
    if (!authorized() || (!admin && rows?.some(row => row.user_id !== owner))) controller.abort(replaced)
    signal.throwIfAborted()
  }

  function delay(ms: number) {
    check()
    return new Promise<void>(resolve => {
      const timer = window.setTimeout(done, ms)
      function done() {
        window.clearTimeout(timer)
        signal.removeEventListener('abort', done)
        resolve()
      }
      signal.addEventListener('abort', done, { once: true })
    })
  }

  function changed(error: unknown) {
    if (signal.aborted) return signal.reason === replaced
    const status = (error as { status?: number } | null)?.status
    return !authorized() || status === 401 || status === 403
  }
  return { signal, check, delay, changed, dispose }
}
