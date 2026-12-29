import { ref, watch } from 'vue'
import { useDocumentVisibility, useEventListener } from '@vueuse/core'
import apiClient from '@/api/client'
import { getStoredUserID } from '@/api/tokenRefresh'
import { useAuthStore } from '@/stores'

function safeLink(raw: unknown): string | undefined {
  if (typeof raw !== 'string' || !/^https:\/\/[a-z0-9.-]+(:\d+)?(\/[a-z0-9_~-][a-z0-9._~-]*)*\/?$/i.test(raw)) return
  try {
    const url = new URL(raw)
    if (url.origin === window.location.origin) return
    if (url.hostname === '127.0.0.1') {
      // URL normalizes numeric hosts and ports. Only accept the exact canonical root.
      return raw === url.href && url.pathname === '/' && Number(url.port) >= 1024 ? raw : undefined
    }
    if (url.hostname.length > 253 || !/^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,}$/.test(url.hostname)) return
    if (url.port === '0' || url.hostname.endsWith('.localhost')) return
    return raw
  } catch {
    return
  }
}

export function usePrivateConsoleLink() {
  const auth = useAuthStore()
  const visibility = useDocumentVisibility()
  const href = ref<string>()
  const storageVersion = ref(0)
  // Another tab can replace the credentials used by the API client.
  useEventListener(window, 'storage', event => {
    if (!event.key || event.key === 'auth_token' ||
      (event.key === 'auth_user' && getStoredUserID() !== auth.user?.id)) storageVersion.value++
  })

  watch([() => auth.isAdmin && auth.user?.id, () => auth.token, visibility, storageVersion],
    ([id, token, visible], _, onCleanup) => {
      href.value = undefined
      if (!id || !token || visible !== 'visible') return
      const sameAccount = () => !!localStorage.getItem('auth_token') && getStoredUserID() === id
      if (!sameAccount()) return

      const controller = new AbortController()
      const { signal } = controller
      let timer: number | undefined
      onCleanup(() => {
        controller.abort()
        window.clearTimeout(timer)
      })

      async function refresh() {
        try {
          const { data } = await apiClient.get<{ url?: string }>('/auth/private-console-link', { signal })
          if (signal.aborted) return
          href.value = sameAccount() ? safeLink(data?.url) : undefined
        } catch {
          if (!signal.aborted) href.value = undefined
        }
        // Recheck a visible link without polling on unconfigured sites.
        if (href.value && !signal.aborted) timer = window.setTimeout(refresh, 60_000)
      }
      void refresh()
    }, { immediate: true })

  return href
}
