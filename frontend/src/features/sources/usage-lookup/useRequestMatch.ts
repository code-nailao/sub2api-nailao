import { computed, ref } from 'vue'
import type { UsagePage } from '@/types'

type Warning = 'matchIncomplete' | 'matchUnverified' | 'matchChanged'
type Coverage = UsagePage['request_match_coverage']
const fresh = () => ({ revision: '', coverage: undefined as Coverage, warning: '' as Warning | '', total: 0, lowerBound: true })

// Lookahead reports a lower bound relative to this page, not a new count.
// Keep the strongest evidence across page sizes, including a known exact total.
function includeTotal(known: { total: number; lowerBound: boolean }, page: UsagePage) {
  const { total, total_is_lower_bound: lower = false } = page
  if (!Number.isSafeInteger(total) || total < 0 || typeof lower !== 'boolean') return false
  if (!known.lowerBound) return lower ? total <= known.total : total === known.total
  if (!lower && total < known.total) return false
  known.total = Math.max(known.total, total)
  known.lowerBound = lower
  return true
}

function problem(page: UsagePage, expected: string, coverage: Coverage): Warning | '' {
  if (page.request_match_incomplete !== undefined && page.request_match_incomplete !== false) return 'matchIncomplete'
  const scope = page.request_match_coverage
  if (scope !== undefined && scope !== 'usage' && scope !== 'usage_and_recent_diagnostics') return 'matchUnverified'
  const revision = page.request_match_revision
  if (typeof revision !== 'string' || !revision.trim() || revision !== revision.trim()) return 'matchUnverified'
  return expected && (revision !== expected || scope !== coverage) ? 'matchChanged' : ''
}

export class UnconfirmedUsageExport extends Error {}

// The revision is opaque and remains in memory. It belongs to an exact lookup,
// never to a prefix, a primary-key link alone or the ordinary usage list.
export function useRequestMatch() {
  const state = ref(fresh())
  const warning = computed(() => state.value.warning)
  const confirmed = computed(() => !!state.value.revision && !warning.value)
  // A stable revision verifies the candidates within the reported search scope.
  const coverage = computed(() => confirmed.value ? state.value.coverage : undefined)

  function observe(page: UsagePage) {
    const current = state.value
    // Refresh and pagination retain this revision. Only a new search,
    // filter or sort starts another ordered set of candidates.
    current.warning ||= problem(page, current.revision, current.coverage)
    if (current.warning) return
    if (!includeTotal(current, page)) current.warning = 'matchIncomplete'
    else {
      current.revision = page.request_match_revision!
      current.coverage = page.request_match_coverage
    }
  }

  function captureExport() {
    const current = state.value
    const expected = current.revision
    const count = { total: current.total, lowerBound: current.lowerBound }
    let received = 0
    return (page: UsagePage, number: number, size: number) => {
      const end = received + page.items.length
      current.warning ||= expected ? problem(page, expected, current.coverage) : 'matchUnverified'
      if (expected !== current.revision) current.warning ||= 'matchChanged'
      // Every page must cover the next contiguous range. Only an exact
      // response can finish the export, with precisely the remaining rows.
      if (received !== (number - 1) * size || (page.page != null && page.page !== number)
        || (page.page_size != null && page.page_size !== size) || !includeTotal(count, page)
        || page.items.length !== Math.min(size, count.total - received)
        || (page.total_is_lower_bound && end >= page.total)) current.warning ||= 'matchIncomplete'
      if (current.warning) throw new UnconfirmedUsageExport()
      received = end
      return count.total
    }
  }

  return { warning, confirmed, coverage, observe, captureExport, reset: () => { state.value = fresh() } }
}
