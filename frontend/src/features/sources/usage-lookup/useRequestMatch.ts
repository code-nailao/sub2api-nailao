import { computed, ref } from 'vue'
import type { UsagePage } from '@/types'

type Warning = 'matchIncomplete' | 'matchUnverified' | 'matchChanged'
const fresh = () => ({ revision: '', warning: '' as Warning | '', paged: false })

function problem(page: UsagePage, expected: string): Warning | '' {
  if (page.request_match_incomplete !== undefined && page.request_match_incomplete !== false) return 'matchIncomplete'
  const revision = page.request_match_revision
  if (typeof revision !== 'string' || !revision.trim() || revision !== revision.trim()) return 'matchUnverified'
  return expected && revision !== expected ? 'matchChanged' : ''
}

export class UnconfirmedUsageExport extends Error {}

// The revision is opaque and remains in memory. It belongs to an exact lookup,
// never to a prefix, a primary-key link alone or the ordinary usage list.
export function useRequestMatch() {
  const state = ref(fresh())
  const warning = computed(() => state.value.warning)
  const confirmed = computed(() => !!state.value.revision && !warning.value)

  function observe(page: UsagePage, pageNumber: number) {
    const current = state.value
    // A fresh first-page snapshot can include newly posted usage. Once the
    // user paginates, only an explicit new search may replace the revision.
    if (pageNumber > 1) current.paged = true
    current.warning ||= problem(page, current.paged ? current.revision : '')
    if (!current.warning) current.revision = page.request_match_revision!
  }

  function captureExport(minimum: number) {
    const current = state.value
    const expected = current.revision
    return (page: UsagePage, number: number, size: number) => {
      const end = (number - 1) * size + page.items.length
      current.warning ||= expected ? problem(page, expected) : 'matchUnverified'
      if (expected !== current.revision) current.warning ||= 'matchChanged'
      // A short non-final page is not a completed export, even with a stable revision.
      if ((page.page != null && page.page !== number) || !Number.isSafeInteger(page.total) || page.total < minimum
        || page.items.length > size || end > page.total || (end < page.total && page.items.length < size)
        || (page.total_is_lower_bound && end === page.total)) current.warning ||= 'matchIncomplete'
      if (current.warning) throw new UnconfirmedUsageExport()
      minimum = page.total
    }
  }

  return { warning, confirmed, observe, captureExport, reset: () => { state.value = fresh() } }
}
