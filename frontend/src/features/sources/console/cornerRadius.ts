export const DEFAULT_CONSOLE_CORNER_RADIUS = 8
export const MAX_CONSOLE_CORNER_RADIUS = 16

export function normalizeConsoleCornerRadius(value?: unknown): number {
  const radius = value ?? DEFAULT_CONSOLE_CORNER_RADIUS
  return typeof radius === 'number' && Number.isInteger(radius) && radius >= 0 && radius <= MAX_CONSOLE_CORNER_RADIUS
    ? radius
    : DEFAULT_CONSOLE_CORNER_RADIUS
}

// At the default setting the standard and compact controls share the same
// corner-to-height ratio (7/42 and 6/36). Keep the preview and layout in sync.
export function consoleCornerSizes(value?: unknown) {
  const card = normalizeConsoleCornerRadius(value)
  return { card, action: Math.round(card * 7 / 8), control: Math.round(card * 0.75), inner: Math.round(card / 2) }
}
