import type { ConnectionDetail, TimingInterval } from './api'

type Phase = TimingInterval['phase']
type Reading = ConnectionDetail['timeline'][number]
type Stage = Reading['stage']

// Each color identifies the same phase on the overview, row and tooltip.
const colors: Record<Phase, string> = {
  before_forward: '#94a3b8', before_routing: '#94a3b8', routing: '#8b5cf6',
  prior: '#f59e0b', before_dispatch: '#c084fc', connection: '#06b6d4',
  wait_byte: '#0ea5e9', wait_semantic: '#6366f1', wait_visible: '#14b8a6',
  wait_first: '#3b82f6', after_first: '#64748b', after_byte: '#64748b',
  after_semantic: '#64748b', after_visible: '#64748b', after_forward: '#94a3b8'
}

// Attach the independent observations to their most relevant duration. They
// can overlap and must never be summed into the overview or the percentages.
const related: Record<Stage, Phase[]> = {
  read_body: ['before_routing', 'before_forward'],
  auth: ['before_routing', 'before_forward'],
  routing: ['routing', 'before_forward'],
  connect: ['connection', 'wait_byte'],
  first_byte: ['wait_byte'],
  upstream: ['wait_byte', 'after_byte'],
  first_token: ['wait_semantic', 'wait_visible', 'wait_first', 'after_semantic', 'after_visible'],
  first_visible: ['wait_visible', 'after_visible'],
  semantic: ['wait_semantic', 'after_semantic'],
  forward: ['after_visible', 'after_semantic', 'after_byte', 'after_first', 'after_forward'],
  response: ['after_visible', 'after_semantic', 'after_byte', 'after_forward'],
  total: []
}

export interface TimingRow {
  key: string
  phase?: Phase
  stage?: Stage
  source?: Reading['source']
  ms: number
  color: string
  width: number
  share?: string
  related: Reading[]
}

function share(percent: number) {
  if (percent > 99.9 && percent < 100) return '>99.9%'
  if (percent > 0 && percent < 0.1) return '<0.1%'
  return `${Number(percent.toFixed(1))}%`
}

export function timingChart(intervals: TimingInterval[], readings: Reading[], totalMs?: number) {
  const parts = intervals.filter(part => Number.isFinite(part.ms) && part.ms > 0)
  const total = parts.reduce((sum, part) => sum + part.ms, 0)
  const segments: TimingRow[] = parts.map(({ phase, ms }) => {
    const width = ms / total * 100
    return { key: phase, phase, ms, color: colors[phase], width, share: share(width), related: [] }
  })
  const longest = segments.reduce<TimingRow | undefined>(
    (result, part) => !result || part.ms > result.ms ? part : result, undefined
  )
  const rows = [...segments]
  const scale = Math.max(totalMs ?? 0, ...readings.map(reading => reading.ms ?? 0))
  for (const point of readings) {
    const { stage, ms, source } = point
    if (ms == null || !Number.isFinite(ms) || ms < 0) continue
    const match = related[stage]?.map(phase => segments.find(item => item.phase === phase)).find(Boolean)
    if (match) {
      if (ms !== match.ms || !['routing', 'connect'].includes(stage)) match.related.push(point)
    } else {
      const color = colors[related[stage]?.[0]] ?? '#94a3b8'
      rows.push({ key: 'raw-' + stage, stage, source, ms, color, width: scale > 0 ? ms / scale * 100 : 0, related: [] })
    }
  }
  return { rows, segments, longest }
}
