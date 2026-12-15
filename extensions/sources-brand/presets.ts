import type { ThemeColor } from './tokens.mjs'
import type { ThemeNeutral } from './neutrals'

// Presets are shortcuts for two existing form values. Their identity can never
// go stale after a manual edit, a reload or a save by another administrator.
export const presets = [
  { key: 'sources', color: 'tide-blue', neutral: 'auto' },
  { key: 'vercel', color: 'ink', neutral: 'neutral' },
  { key: 'openrouter', color: 'tide-blue', neutral: 'cool' },
  { key: 'graphite', color: 'slate', neutral: 'graphite' },
  { key: 'warm', color: 'warm-natural', neutral: 'warm' },
] as const satisfies readonly { key: string; color: ThemeColor; neutral: ThemeNeutral }[]
