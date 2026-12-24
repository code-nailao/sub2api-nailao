import type { Hold } from './api'
import type { useTeamText } from './text'

export function resolution(item: Hold) {
  if (item.state !== 'held' || item.can_reconcile !== true) return
  if (item.phase === 'reserved' || item.phase === 'rejected') return 'releaseHint'
  if (item.phase === 'recorded' || item.phase === 'failed') return 'settleHint'
}

export function phaseLabel(phase: string, text: ReturnType<typeof useTeamText>['value']) {
  switch (phase) {
    case 'failed': return text.billingFailed
    case 'reserved': case 'sent': case 'rejected': case 'recorded': case 'settled':
    case 'released': case 'unknown': case 'legacy_unknown': return text[phase]
    default: return phase || '—'
  }
}
