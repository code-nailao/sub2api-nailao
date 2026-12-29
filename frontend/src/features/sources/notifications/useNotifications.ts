import { computed, onScopeDispose, ref, watch } from 'vue'
import { useDocumentVisibility } from '@vueuse/core'
import { notificationsAPI, type NotificationItem, type NotificationScope } from '@/api/notifications'

export function notificationPath({ kind, target_id: id }: NotificationItem) {
  switch (kind) {
    case 'wallet_eta':
      return '/admin/upstream-balances'
    case 'balance_exhausted':
    case 'balance_low':
    case 'balance_eta':
      return '/profile?tab=notifications'
    case 'ticket_new':
    case 'ticket_reply':
      return `/admin/tickets/${id}`
    case 'ticket_response':
      return `/tickets/${id}`
    case 'invoice_new':
      return `/admin/orders/invoices?invoice=${id}`
    case 'invoice_ready':
    case 'invoice_rejected':
      return `/invoices/records?invoice=${id}`
  }
}

export function useNotifications(scope: NotificationScope) {
  const controller = new AbortController()
  const { signal } = controller
  const api = notificationsAPI(scope, signal)
  onScopeDispose(() => controller.abort())

  const items = ref<NotificationItem[]>([])
  const unread = ref(0)
  const total = ref(0)
  const loading = ref(false)
  const failed = ref(false)
  const writing = ref(false)
  const more = computed(() => items.value.length < total.value)
  let page = 0
  let revision = 0
  let refreshAfterWrite = false

  // A late badge response must not overwrite a newer page or read acknowledgement.
  async function poll() {
    if (loading.value || writing.value || document.visibilityState !== 'visible') return
    const request = ++revision
    try {
      const count = await api.unread()
      if (!signal.aborted && request === revision) unread.value = count
    } catch {
      // Retain the last confirmed count. Opening the dialog has its own retry UI.
    }
  }

  watch(useDocumentVisibility(), (visibility, _, onCleanup) => {
    if (visibility !== 'visible') return
    void poll()
    const timer = window.setInterval(poll, 60_000)
    onCleanup(() => window.clearInterval(timer))
  }, { immediate: true })

  async function load(nextPage = 1) {
    if (writing.value) {
      refreshAfterWrite = true
      return
    }
    const request = ++revision
    loading.value = true
    failed.value = false
    try {
      const data = await api.list(nextPage)
      if (signal.aborted || request !== revision) return
      const incoming = data.items ?? []
      if (scope === 'user' && incoming.some(item => notificationPath(item).startsWith('/admin/'))) {
        throw new Error('Unexpected notification scope')
      }
      // New arrivals can shift the page boundary while the dialog stays open.
      const previous = nextPage === 1 ? [] : items.value
      const seen = new Set(previous.map(item => item.id))
      items.value = previous.concat(incoming.filter(item => !seen.has(item.id)))
      total.value = incoming.length ? data.total : items.value.length
      unread.value = data.unread
      page = nextPage
    } catch {
      if (!signal.aborted && request === revision) {
        failed.value = true
        page = nextPage - 1
      }
    } finally {
      if (request === revision) loading.value = false
    }
  }

  async function markRead(item?: NotificationItem) {
    if (signal.aborted || writing.value || (item && !item.unread)) return
    writing.value = true
    ++revision
    refreshAfterWrite = loading.value
    loading.value = false
    try {
      await api.read(item ? { ids: [item.id] } : { all: true })
      if (signal.aborted) return
      items.value.forEach(row => {
        if (!item || item.id === row.id) row.unread = false
      })
      unread.value = item ? Math.max(0, unread.value - 1) : 0
      return true
    } catch {
      if (!signal.aborted) return false
    } finally {
      writing.value = false
      if (refreshAfterWrite && !signal.aborted) void load()
    }
  }

  return { items, unread, loading, failed, writing, more, load, loadMore: () => load(page + 1), markRead, signal }
}
