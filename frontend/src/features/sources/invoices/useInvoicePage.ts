import { onScopeDispose, ref, shallowRef, watch } from 'vue'
import type { Page, PageQuery } from '@/api/invoices'
import { formatCurrency } from '@/utils/format'
import { useSupportAccess } from '../console/useSupportAccess'

export function validEmail(value: string) {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value.trim()) && new TextEncoder().encode(value.trim()).length <= 254
}

export function money(cents: number, currency = 'CNY') {
  if (!/^[a-z]{3}$/i.test(currency)) return `${(cents / 100).toFixed(2)} ${currency}`.trim()
  return formatCurrency(cents / 100, currency)
}

export function useInvoicePage<T, F extends string, P extends Page<T> = Page<T>>(
  initialFilter: F,
  request: (query: PageQuery, filter: F) => Promise<P>,
  onLoaded?: (data: P) => void
) {
  const page = ref(1)
  const pageSize = ref(20)
  const search = ref('')
  const query = ref('')
  const filter = shallowRef<F>(initialFilter)
  const items = shallowRef<T[]>([])
  const total = ref(0)
  const loading = ref(true)
  const failed = ref(false)
  const ready = ref(false)
  const { handleAccessError } = useSupportAccess()
  let sequence = 0

  // Preserve the previous rows during refresh. Only the most recent query can commit results.
  async function refresh() {
    const ticket = ++sequence
    loading.value = true
    failed.value = false
    try {
      const data = await request({ page: page.value, page_size: pageSize.value, q: query.value }, filter.value)
      if (ticket !== sequence) return
      const lastPage = Math.max(1, Math.ceil(data.total / pageSize.value))
      if (page.value > lastPage) {
        page.value = lastPage
        return
      }
      items.value = data.items
      total.value = data.total
      onLoaded?.(data)
      ready.value = true
    } catch (error) {
      if (ticket === sequence && !handleAccessError(error)) failed.value = true
    } finally {
      if (ticket === sequence) loading.value = false
    }
  }

  function find(value: string) {
    query.value = value.trim()
  }
  watch([query, filter, pageSize], () => { page.value = 1 }, { flush: 'sync' })
  watch([page, pageSize, query, filter], refresh, { immediate: true })
  onScopeDispose(() => { sequence++ })
  return { page, pageSize, search, find, filter, items, total, loading, failed, ready, refresh }
}
