import { normalizeConsoleCornerRadius } from '@/features/sources/console/cornerRadius'
import type { AppearanceState } from '../../../extensions/sources-brand/appearance'

// Only the HTTPS entry configured in the current menu may receive visual preferences.
function welfareOrigin(raw: string): string | null {
  try {
    const url = new URL(raw)
    return url.protocol === 'https:' && !url.username && !url.password && url.pathname === '/me/main-entry'
      ? url.origin : null
  } catch { return null }
}

export function isWelfareEntry(raw: string): boolean {
  return welfareOrigin(raw) !== null
}

export function sendWelfareAppearance(frame: HTMLIFrameElement | null, raw: string, state: AppearanceState, cornerRadius?: number) {
  const origin = welfareOrigin(raw)
  if (!frame?.contentWindow || !origin) return
  frame.contentWindow.postMessage({
    type: 'sources:welfare-appearance', color: state.color, mode: state.mode,
    cornerRadius: normalizeConsoleCornerRadius(cornerRadius),
  }, origin)
}
