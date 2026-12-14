import { watch } from 'vue'
import { appearanceSaveFailed } from './useAppearance'
import { apiClient } from '@/api/client'
import type { useAuthStore } from '@/stores/auth'
import type { useAppStore } from '@/stores/app'
import {
  appearance, normalizeChoice, type AppearanceChoice,
} from '../../../../extensions/sources-brand/appearance'

const OWNER = 'sources:appearance-owner'
const endpoint = '/user/appearance'
type Saved = AppearanceChoice & { configured: boolean }
type Patch = Partial<AppearanceChoice>

// A single queue belongs to one signed-in account. Only explicit edits are
// submitted: restoring an existing browser preference must never overwrite a
// choice saved on another device. Partial PUTs merge independent edits.
export function bindAccountAppearance(
  auth: Pick<ReturnType<typeof useAuthStore>, 'user' | 'isAuthenticated' | 'isAdmin'>,
  app: Pick<ReturnType<typeof useAppStore>, 'cachedPublicSettings'>,
  win = window,
  theme = appearance(),
) {
  let refresh: (() => void) | undefined
  const stopPolicy = watch([() => app.cachedPublicSettings, () => auth.isAdmin], ([settings, admin]) => {
    if (settings) theme.configure(settings, admin)
  }, { immediate: true })

  const stopAccount = watch(() => auth.isAuthenticated ? auth.user?.id : undefined, (id, previous, onCleanup) => {
    appearanceSaveFailed.value = false
    const owner = id ? String(id) : ''
    try {
      const prior = win.localStorage.getItem(OWNER)
      if ((prior && prior !== owner) || (previous && previous !== id)) theme.restore(normalizeChoice())
      if (id) win.localStorage.setItem(OWNER, owner)
      else win.localStorage.removeItem(OWNER)
    } catch {
      if (previous) theme.restore(normalizeChoice())
    }
    if (!id) return

    const session = new AbortController()
    const { signal } = session
    const current = () => {
      if (signal.aborted || !auth.isAuthenticated || auth.user?.id !== id) return false
      try {
        const user = win.localStorage.getItem('auth_user')
        return !user || JSON.parse(user)?.id === id
      } catch { return false }
    }
    let edits = 0
    let loading = false
    let saving = false
    let pending: Patch | undefined
    let configured: boolean | undefined
    async function save() {
      if (!pending || saving || loading || !current() || !theme.state.customizable) return
      saving = true
      // Only adopt legacy selections after confirming this account has no cloud record.
      const patch = { ...pending }
      if (configured === false) {
        // Avoid erasing a concurrent first edit of the other field on a different device.
        const legacy = theme.choice
        if (legacy.color) patch.color ??= legacy.color
        if (legacy.mode) patch.mode ??= legacy.mode
      }
      pending = undefined
      try {
        const { data } = await apiClient.put<Saved>(endpoint, patch, { signal })
        if (!current()) return
        if (!data?.configured) throw new Error('Appearance update not acknowledged')
        configured = true
        appearanceSaveFailed.value = false
        if (!pending) theme.restore(normalizeChoice(data))
      } catch {
        if (!current()) return
        // If another edit arrived during this request, flush it immediately
        // with the failed fields. With no newer edit, wait for a retry trigger.
        const queued = pending !== undefined
        pending = Object.assign({}, patch, pending)
        appearanceSaveFailed.value = true
        if (!queued) return
      } finally { saving = false }
      if (pending) void save()
    }
    async function load() {
      if (loading || saving || pending || !current()) return
      loading = true
      const version = edits
      try {
        const { data } = await apiClient.get<Saved>(endpoint, { signal })
        if (!current() || !data || typeof data.configured !== 'boolean') return
        configured = data.configured
        if (version === edits && configured) theme.restore(normalizeChoice(data))
      } catch {
        // Reading preferences never blocks signing in or falling back locally.
      } finally {
        loading = false
        if (pending) void save()
      }
    }
    const unsubscribe = theme.onChange(patch => {
      if (!current()) return
      edits++
      pending = { ...pending, ...patch }
      void save()
    })
    refresh = () => { if (pending) void save(); else void load() }
    onCleanup(() => { session.abort(); unsubscribe(); refresh = undefined })
    void load()
  }, { immediate: true })
  function foreground() {
    if (win.document.visibilityState === 'visible') refresh?.()
  }
  win.document.addEventListener('visibilitychange', foreground)
  win.addEventListener('online', foreground)
  return () => {
    stopPolicy()
    stopAccount()
    win.document.removeEventListener('visibilitychange', foreground)
    win.removeEventListener('online', foreground)
  }
}
